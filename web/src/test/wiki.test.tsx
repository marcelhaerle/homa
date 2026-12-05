import { App } from "@/App";
import type {
  WikiMentionSearchResult,
  WikiPage,
  WikiPageSummary,
  WikiPageTreeItem,
  WikiResolvedMention,
} from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

interface MockPage {
  id: string;
  title: string;
  slug: string;
  body: string;
  parent_page_id?: string;
  mentions?: WikiResolvedMention[];
  last_edited_by?: {
    id: string;
    display_name: string;
    email: string;
  };
  created_at: string;
  updated_at: string;
}

const mockEditor = {
  id: "user-admin-1",
  display_name: "Homelab Admin",
  email: "admin@homa.local",
};

function createWikiMockState(initial: MockPage[], initialRedirects: Record<string, string> = {}) {
  const pages = new Map<string, MockPage>(initial.map((p) => [p.id, { ...p }]));
  const redirects = new Map<string, string>(Object.entries(initialRedirects));

  const computeBreadcrumbs = (id: string) => {
    const chain: MockPage[] = [];
    let curr = pages.get(id);
    while (curr) {
      chain.unshift(curr);
      curr = curr.parent_page_id ? pages.get(curr.parent_page_id) : undefined;
    }
    const parts: string[] = [];
    return chain.map((p) => {
      parts.push(p.slug);
      return { id: p.id, title: p.title, slug: p.slug, path: parts.join("/") };
    });
  };

  const computePath = (id: string) => {
    const crumbs = computeBreadcrumbs(id);
    return crumbs[crumbs.length - 1]?.path ?? "";
  };

  const toWikiPage = (p: MockPage): WikiPage => {
    const crumbs = computeBreadcrumbs(p.id);
    const childCount = Array.from(pages.values()).filter((c) => c.parent_page_id === p.id).length;
    return {
      id: p.id,
      title: p.title,
      slug: p.slug,
      path: crumbs[crumbs.length - 1]?.path ?? p.slug,
      body: p.body,
      parent_page_id: p.parent_page_id,
      breadcrumbs: crumbs,
      child_count: childCount,
      tags: [],
      mentions: p.mentions ?? [],
      last_edited_by: p.last_edited_by ?? mockEditor,
      created_at: p.created_at,
      updated_at: p.updated_at,
    };
  };

  const buildTree = (parentId?: string): WikiPageTreeItem[] => {
    return Array.from(pages.values())
      .filter((p) => (p.parent_page_id ?? "") === (parentId ?? ""))
      .sort((a, b) => a.title.localeCompare(b.title))
      .map((p) => {
        const children = buildTree(p.id);
        return {
          id: p.id,
          title: p.title,
          slug: p.slug,
          path: computePath(p.id),
          parent_page_id: p.parent_page_id,
          tags: [],
          child_count: children.length,
          children,
        };
      });
  };

  const listRecent = (): WikiPageSummary[] => {
    return Array.from(pages.values())
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at))
      .map((p) => ({
        id: p.id,
        title: p.title,
        slug: p.slug,
        path: computePath(p.id),
        parent_page_id: p.parent_page_id,
        tags: [],
        last_edited_by: p.last_edited_by ?? mockEditor,
        updated_at: p.updated_at,
      }));
  };

  const findByPath = (targetPath: string): WikiPage | null => {
    for (const p of pages.values()) {
      if (computePath(p.id) === targetPath) {
        return toWikiPage(p);
      }
    }
    const redirectedId = redirects.get(targetPath);
    if (redirectedId) {
      const target = pages.get(redirectedId);
      if (target) {
        return toWikiPage(target);
      }
    }
    return null;
  };

  let seq = 100;
  const patchRequests: Array<{
    title?: string;
    slug?: string;
    body?: string;
    parent_page_id?: string;
    expected_updated_at?: string;
  }> = [];

  const registerHandlers = () => {
    server.use(
      http.get("/api/v1/wiki/pages/tree", () => HttpResponse.json({ roots: buildTree() })),
      http.get("/api/v1/wiki/pages/recent", () => HttpResponse.json({ pages: listRecent() })),
      http.get("/api/v1/wiki/pages/by-path", ({ request }) => {
        const url = new URL(request.url);
        const path = url.searchParams.get("path") ?? "";
        const found = findByPath(path);
        if (!found) {
          return HttpResponse.json(
            { status: 404, title: "Not Found", detail: "wiki page not found" },
            { status: 404 },
          );
        }
        return HttpResponse.json(found);
      }),
      http.post("/api/v1/wiki/pages", async ({ request }) => {
        const body = (await request.json()) as {
          title: string;
          slug?: string;
          body?: string;
          parent_page_id?: string;
        };
        const id = `page-${++seq}`;
        const slug =
          body.slug?.trim() ||
          body.title
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, "-")
            .replace(/^-+|-+$/g, "");
        const now = "2026-12-03T18:00:00Z";
        const created: MockPage = {
          id,
          title: body.title,
          slug,
          body: body.body ?? "",
          parent_page_id: body.parent_page_id || undefined,
          created_at: now,
          updated_at: now,
        };
        pages.set(id, created);
        return HttpResponse.json(toWikiPage(created), { status: 201 });
      }),
      http.patch("/api/v1/wiki/pages/:id", async ({ params, request }) => {
        const id = String(params.id);
        const existing = pages.get(id);
        if (!existing) {
          return HttpResponse.json({ status: 404, detail: "not found" }, { status: 404 });
        }
        const patch = (await request.json()) as {
          title?: string;
          slug?: string;
          body?: string;
          parent_page_id?: string;
          expected_updated_at?: string;
        };
        patchRequests.push(patch);
        if (patch.expected_updated_at && patch.expected_updated_at !== existing.updated_at) {
          return HttpResponse.json(
            {
              title: "Conflict",
              status: 409,
              detail: "wiki page was modified since you loaded it",
              code: "edit_conflict",
              current_page: toWikiPage(existing),
            },
            { status: 409 },
          );
        }
        const updated: MockPage = {
          ...existing,
          title: patch.title ?? existing.title,
          slug: patch.slug ?? existing.slug,
          body: patch.body ?? existing.body,
          parent_page_id:
            patch.parent_page_id === undefined
              ? existing.parent_page_id
              : patch.parent_page_id || undefined,
          updated_at: `2026-12-03T18:05:${String(++seq - 100).padStart(2, "0")}Z`,
        };
        pages.set(id, updated);
        return HttpResponse.json(toWikiPage(updated));
      }),
      http.delete("/api/v1/wiki/pages/:id", ({ params }) => {
        const id = String(params.id);
        const existing = pages.get(id);
        if (!existing) {
          return HttpResponse.json({ status: 404, detail: "not found" }, { status: 404 });
        }
        for (const child of pages.values()) {
          if (child.parent_page_id === id) {
            child.parent_page_id = existing.parent_page_id;
          }
        }
        pages.delete(id);
        return new HttpResponse(null, { status: 204 });
      }),
    );
  };

  return { pages, patchRequests, registerHandlers };
}

describe("Wiki Pages, Tree, and Paths UI", () => {
  it("renders Wiki landing with Page tree and Recently updated list", async () => {
    const state = createWikiMockState([
      {
        id: "page-net",
        title: "Network",
        slug: "network",
        body: "# Network Overview",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-02T12:00:00Z",
      },
      {
        id: "page-vlans",
        title: "VLANs",
        slug: "vlans",
        body: "VLAN layout",
        parent_page_id: "page-net",
        created_at: "2026-12-01T11:00:00Z",
        updated_at: "2026-12-03T14:30:00Z",
      },
      {
        id: "page-storage",
        title: "Storage",
        slug: "storage",
        body: "ZFS pools",
        created_at: "2026-12-01T09:00:00Z",
        updated_at: "2026-12-01T09:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki" />);

    expect(await screen.findByRole("heading", { name: "Recently updated" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Page Tree" })).toBeInTheDocument();

    const treeNav = screen.getByLabelText("Wiki pages tree");
    expect(await within(treeNav).findByRole("link", { name: "Network" })).toBeInTheDocument();
    expect(within(treeNav).getByRole("link", { name: "VLANs" })).toBeInTheDocument();
    expect(within(treeNav).getByRole("link", { name: "Storage" })).toBeInTheDocument();

    // Recently updated lists paths and timestamps.
    expect(screen.getAllByText("/network/vlans").length).toBeGreaterThanOrEqual(1);
  });

  it("creates a root Page and then a child Page under it", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([]);
    state.registerHandlers();

    render(<App initialPath="/wiki/-/new" />);

    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();

    await user.type(screen.getByLabelText("Title"), "Proxmox Cluster");
    expect(screen.getByLabelText("Slug")).toHaveValue("proxmox-cluster");
    const editor = await screen.findByLabelText("Markdown Content");
    await user.click(editor);
    await user.paste("## Nodes\n\nThree-node cluster.");
    await user.click(screen.getByRole("button", { name: "Create Page" }));

    // Navigates to the newly created Page view by Path.
    expect(await screen.findByRole("heading", { name: "Proxmox Cluster" })).toBeInTheDocument();
    expect(screen.getByText("/wiki/proxmox-cluster")).toBeInTheDocument();
    expect(screen.getByText("Three-node cluster.")).toBeInTheDocument();
    expect(screen.getByText(/Last edited by Homelab Admin/)).toBeInTheDocument();

    // Click "Add Child" to create a child Page under Proxmox Cluster.
    await user.click(screen.getByRole("link", { name: /Add Child/i }));
    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();

    await user.type(screen.getByLabelText("Title"), "Backups");
    const childEditor = await screen.findByLabelText("Markdown Content");
    await user.click(childEditor);
    await user.paste("Nightly PBS snapshots.");
    await user.click(screen.getByRole("button", { name: "Create Page" }));

    expect(await screen.findByRole("heading", { name: "Backups" })).toBeInTheDocument();
    expect(screen.getByText("/wiki/proxmox-cluster/backups")).toBeInTheDocument();

    const breadcrumbs = screen.getByLabelText("Breadcrumb");
    expect(within(breadcrumbs).getByRole("link", { name: "Wiki" })).toBeInTheDocument();
    expect(within(breadcrumbs).getByRole("link", { name: "Proxmox Cluster" })).toBeInTheDocument();
    expect(within(breadcrumbs).getByText("Backups")).toBeInTheDocument();
  });

  it("views a nested Page by Path with breadcrumbs and handles unknown Paths with Create this page", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-net",
        title: "Network",
        slug: "network",
        body: "Network root",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-vlans",
        title: "VLANs",
        slug: "vlans",
        body: "VLANs guide",
        parent_page_id: "page-net",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-iot",
        title: "IoT",
        slug: "iot",
        body: "Isolated **VLAN 30** for smart home devices.",
        parent_page_id: "page-vlans",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-02T15:00:00Z",
      },
    ]);
    state.registerHandlers();

    const { unmount } = render(<App initialPath="/wiki/network/vlans/iot" />);

    expect(await screen.findByRole("heading", { name: "IoT" })).toBeInTheDocument();
    expect(screen.getByText("VLAN 30")).toBeInTheDocument();

    const breadcrumbs = screen.getByLabelText("Breadcrumb");
    expect(within(breadcrumbs).getByRole("link", { name: "Network" })).toBeInTheDocument();
    expect(within(breadcrumbs).getByRole("link", { name: "VLANs" })).toBeInTheDocument();
    expect(within(breadcrumbs).getByText("IoT")).toBeInTheDocument();

    unmount();

    // Unknown path shows not-found state with "Create this page" action.
    render(<App initialPath="/wiki/network/vlans/guest" />);
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(screen.getByText("/wiki/network/vlans/guest")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Create this page/i }));
    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();
    expect(screen.getByLabelText("Slug")).toHaveValue("guest");
  });

  it("moves a Page via the searchable parent picker and confirms delete with child count", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-net",
        title: "Network",
        slug: "network",
        body: "Network root",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-storage",
        title: "Storage",
        slug: "storage",
        body: "Storage root",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-vlans",
        title: "VLANs",
        slug: "vlans",
        body: "VLANs guide",
        parent_page_id: "page-net",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-iot",
        title: "IoT",
        slug: "iot",
        body: "IoT VLAN",
        parent_page_id: "page-vlans",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-mgmt",
        title: "Management",
        slug: "mgmt",
        body: "Mgmt VLAN",
        parent_page_id: "page-vlans",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki/network/vlans/-/edit" />);

    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();

    // Search parent picker for "Storage" and select it to move VLANs under Storage.
    const pickerSearch = screen.getByLabelText("Search parent pages");
    await user.type(pickerSearch, "Storage");

    const optionsList = screen.getByLabelText("Parent page options");
    const storageBtn = within(optionsList).getByRole("button", { name: /Storage/i });
    await user.click(storageBtn);

    await user.click(screen.getByRole("button", { name: "Save Changes" }));

    // After saving, URL and displayed Path reflect the moved location.
    expect(await screen.findByText("/wiki/storage/vlans")).toBeInTheDocument();

    // Click Delete -> confirmation dialog must state "2 child pages will move up".
    await user.click(screen.getByRole("button", { name: /Delete/i }));

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/2 child pages will move up/i)).toBeInTheDocument();

    await user.click(within(dialog).getByRole("button", { name: "Delete Page" }));

    // Navigates to parent page (Storage) after delete.
    await waitFor(() => {
      expect(screen.getByRole("heading", { name: "Storage" })).toBeInTheDocument();
    });
  });

  it("redirects an old Path to the canonical URL when viewing or editing a Page", async () => {
    const state = createWikiMockState(
      [
        {
          id: "page-net",
          title: "Network",
          slug: "network",
          body: "Network root",
          created_at: "2026-12-01T10:00:00Z",
          updated_at: "2026-12-01T10:00:00Z",
        },
        {
          id: "page-vlans",
          title: "VLANs",
          slug: "vlans",
          body: "VLANs guide",
          parent_page_id: "page-net",
          created_at: "2026-12-01T10:00:00Z",
          updated_at: "2026-12-01T10:00:00Z",
        },
        {
          id: "page-iot",
          title: "IoT",
          slug: "iot",
          body: "Isolated VLAN 30.",
          parent_page_id: "page-vlans",
          created_at: "2026-12-01T10:00:00Z",
          updated_at: "2026-12-02T15:00:00Z",
        },
      ],
      {
        "net/vlans/iot": "page-iot",
      },
    );
    state.registerHandlers();

    try {
      window.history.replaceState({}, "", "/wiki/net/vlans/iot");
      const { unmount } = render(<App />);

      expect(await screen.findByRole("heading", { name: "IoT" })).toBeInTheDocument();
      expect(screen.getByText("/wiki/network/vlans/iot")).toBeInTheDocument();

      await waitFor(() => {
        expect(window.location.pathname).toBe("/wiki/network/vlans/iot");
      });

      unmount();

      window.history.replaceState({}, "", "/wiki/net/vlans/iot/-/edit");
      render(<App />);

      expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();

      await waitFor(() => {
        expect(window.location.pathname).toBe("/wiki/network/vlans/iot/-/edit");
      });
    } finally {
      window.history.replaceState({}, "", "/");
    }
  });

  it("supports Write and Preview tabs, formatting toolbar, keyboard shortcuts, and saving", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-runbook",
        title: "Power Outage Runbook",
        slug: "power-outage",
        body: "Initial notes",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki/power-outage/-/edit" />);

    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();

    const editor = await screen.findByLabelText("Markdown Content");
    expect(editor).toHaveTextContent("Initial notes");

    // Enter Markdown content into the editor, then use toolbar and keyboard shortcuts.
    await user.click(editor);
    await user.paste("\n\nCheck UPS battery ");

    // Click Bold toolbar action to insert bold markdown at cursor.
    await user.click(screen.getByRole("button", { name: "Bold" }));

    // Exercise standard keyboard shortcuts: Ctrl+I (italic), Ctrl+B (bold), and Ctrl+K (link).
    // Ctrl+K inside the editor must insert a link without opening the global search palette.
    await user.keyboard("{End}{Enter}{Control>}i{/Control}");
    await user.keyboard("{End}{Enter}{Control>}b{/Control}");
    await user.keyboard("{End}{Enter}{Control>}k{/Control}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    // Switch to Preview tab and verify rendered Markdown via MarkdownView.
    await user.click(screen.getByRole("tab", { name: "Preview" }));
    expect(screen.getByRole("tab", { name: "Preview" })).toHaveAttribute("aria-selected", "true");
    const previewPanel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(within(previewPanel).getByText(/Check UPS battery/)).toBeInTheDocument();
    expect(
      within(previewPanel)
        .getAllByText("bold text")
        .every((el) => el.tagName === "STRONG"),
    ).toBe(true);
    expect(within(previewPanel).getByText("italic text").tagName).toBe("EM");
    expect(within(previewPanel).getByRole("link", { name: "link text" })).toHaveAttribute(
      "href",
      "url",
    );

    // Switch back to Write tab and save.
    await user.click(screen.getByRole("tab", { name: "Write" }));
    expect(screen.getByRole("tab", { name: "Write" })).toHaveAttribute("aria-selected", "true");
    await user.click(screen.getByRole("button", { name: "Save Changes" }));

    // Navigates to the Page view with the saved formatted content and no unsaved-changes prompt.
    expect(
      await screen.findByRole("heading", { name: "Power Outage Runbook" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.getByText(/Check UPS battery/)).toBeInTheDocument();
    expect(screen.getAllByText("bold text").every((el) => el.tagName === "STRONG")).toBe(true);
    expect(screen.getByText("italic text").tagName).toBe("EM");
    expect(screen.getByRole("link", { name: "link text" })).toHaveAttribute("href", "url");
  });

  it("prompts for confirmation when leaving the edit screen with unsaved changes", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-net",
        title: "Network",
        slug: "network",
        body: "Network root",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
      {
        id: "page-storage",
        title: "Storage",
        slug: "storage",
        body: "Storage root",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki/network/-/edit" />);

    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();
    await screen.findByLabelText("Markdown Content");

    // Make an unsaved edit via toolbar.
    await user.click(screen.getByRole("button", { name: "Heading" }));

    // Attempt to leave via Cancel -> opens unsaved-changes dialog.
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Unsaved changes")).toBeInTheDocument();

    // Choosing "Stay" keeps us on the edit screen with edits intact.
    await user.click(within(dialog).getByRole("button", { name: "Stay" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    expect(screen.getByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();

    // Attempt to leave via Wiki tree link -> opens unsaved-changes dialog again.
    const treeNav = screen.getByLabelText("Wiki pages tree");
    await user.click(within(treeNav).getByRole("link", { name: "Storage" }));
    const secondDialog = await screen.findByRole("dialog");
    await user.click(within(secondDialog).getByRole("button", { name: "Leave without saving" }));

    // Navigates to Storage page after confirming.
    expect(await screen.findByRole("heading", { name: "Storage" })).toBeInTheDocument();
  });

  it("shows a conflict notice on 409, preserves unsaved text, and reloads the latest version on Reload", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-backup",
        title: "Backup Strategy",
        slug: "backup-strategy",
        body: "Initial backup notes",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki/backup-strategy/-/edit" />);

    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();
    const editorContent = await screen.findByLabelText("Markdown Content");

    // Local user edits the body.
    await user.click(editorContent);
    await user.paste("\n\nLocal unsaved paragraph");

    // Meanwhile, another user updates the page on the server.
    state.pages.set("page-backup", {
      id: "page-backup",
      title: "Backup Strategy (Updated)",
      slug: "backup-strategy",
      body: "Latest remote content from Alice",
      last_edited_by: {
        id: "user-alice",
        display_name: "Alice Operator",
        email: "alice@homa.local",
      },
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-03T15:45:00Z",
    });

    // Attempting to save hits 409 Conflict.
    await user.click(screen.getByRole("button", { name: "Save Changes" }));

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText(/Alice Operator/)).toBeInTheDocument();
    expect(within(alert).getByText(/2026-12-03 15:45 UTC/)).toBeInTheDocument();
    expect(within(alert).getByRole("button", { name: "Reload" })).toBeInTheDocument();
    expect(within(alert).getByRole("button", { name: "Overwrite" })).toBeInTheDocument();

    // The initial save sent expected_updated_at matching the loaded version.
    expect(state.patchRequests).toHaveLength(1);
    expect(state.patchRequests[0]?.expected_updated_at).toBe("2026-12-01T10:00:00Z");

    // Local unsaved text is still preserved in the editor.
    expect(editorContent).toHaveTextContent("Local unsaved paragraph");

    // Clicking Reload replaces the editor content with the latest remote version and clears the notice.
    await user.click(within(alert).getByRole("button", { name: "Reload" }));

    await waitFor(() => {
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    });
    expect(screen.getByLabelText("Title")).toHaveValue("Backup Strategy (Updated)");
    expect(await screen.findByLabelText("Markdown Content")).toHaveTextContent(
      "Latest remote content from Alice",
    );

    // Saving again now sends the reloaded version's updated_at and succeeds.
    await user.click(screen.getByRole("button", { name: "Save Changes" }));
    expect(
      await screen.findByRole("heading", { name: "Backup Strategy (Updated)" }),
    ).toBeInTheDocument();
    expect(state.patchRequests).toHaveLength(2);
    expect(state.patchRequests[1]?.expected_updated_at).toBe("2026-12-03T15:45:00Z");
  });

  it("overwrites the remote version without a precondition when Overwrite is chosen", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-backup",
        title: "Backup Strategy",
        slug: "backup-strategy",
        body: "Initial backup notes",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    render(<App initialPath="/wiki/backup-strategy/-/edit" />);

    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();
    const editorContent = await screen.findByLabelText("Markdown Content");

    await user.click(editorContent);
    await user.paste("\n\nMy local override");

    // Remote concurrent edit.
    state.pages.set("page-backup", {
      id: "page-backup",
      title: "Backup Strategy",
      slug: "backup-strategy",
      body: "Remote edit to be overwritten",
      last_edited_by: {
        id: "user-bob",
        display_name: "Bob Admin",
        email: "bob@homa.local",
      },
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-03T16:20:00Z",
    });

    await user.click(screen.getByRole("button", { name: "Save Changes" }));

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText(/Bob Admin/)).toBeInTheDocument();
    expect(within(alert).getByText(/2026-12-03 16:20 UTC/)).toBeInTheDocument();

    // Clicking Overwrite resubmits local content without expected_updated_at.
    await user.click(within(alert).getByRole("button", { name: "Overwrite" }));

    expect(await screen.findByRole("heading", { name: "Backup Strategy" })).toBeInTheDocument();
    expect(screen.getByText(/My local override/)).toBeInTheDocument();

    expect(state.patchRequests).toHaveLength(2);
    expect(state.patchRequests[0]?.expected_updated_at).toBe("2026-12-01T10:00:00Z");
    expect(state.patchRequests[1]?.expected_updated_at).toBeUndefined();
    expect(state.patchRequests[1]?.body).toContain("My local override");
  });

  it("inserts Mentions via [[ and @ autocomplete and renders live chips in Preview", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-storage",
        title: "Storage Guide",
        slug: "storage-guide",
        body: "ZFS notes",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-01T10:00:00Z",
      },
    ]);
    state.registerHandlers();

    const candidates: WikiMentionSearchResult[] = [
      {
        type: "node",
        id: "node-pve01",
        label: "pve01",
        detail_url: "/nodes/node-pve01",
        context: "bare_metal",
      },
      {
        type: "page",
        id: "page-storage",
        label: "Storage Guide",
        detail_url: "/wiki/storage-guide",
        context: "/storage-guide",
      },
    ];

    server.use(
      http.get("/api/v1/wiki/mentions/autocomplete", ({ request }) => {
        const url = new URL(request.url);
        const q = (url.searchParams.get("q") ?? "").toLowerCase();
        const filtered = candidates.filter(
          (c) =>
            !q || c.label.toLowerCase().includes(q) || (c.context ?? "").toLowerCase().includes(q),
        );
        return HttpResponse.json({ query: q, results: filtered });
      }),
    );

    render(<App initialPath="/wiki/-/new" />);

    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();
    const editorContent = await screen.findByLabelText("Markdown Content");

    // Trigger autocomplete with `[[` and pick Node `pve01`.
    await user.click(editorContent);
    await user.paste("Host [[pve");

    const suggestions = await screen.findByRole("region", { name: "Mention suggestions" });
    const nodeOption = await within(suggestions).findByRole("button", { name: /pve01/ });
    await user.click(nodeOption);

    await waitFor(() => {
      expect(editorContent.textContent).toContain("[[node:node-pve01|pve01]]");
    });

    // Trigger autocomplete with `@` and pick Page `Storage Guide`.
    await user.paste(" see @stor");
    const suggestions2 = await screen.findByRole("region", { name: "Mention suggestions" });
    const pageOption = await within(suggestions2).findByRole("button", { name: /Storage Guide/ });
    await user.click(pageOption);

    await waitFor(() => {
      expect(editorContent.textContent).toContain("[[page:page-storage|Storage Guide]]");
    });

    // Switch to Preview tab and verify both Mentions render as live linked chips.
    await user.click(screen.getByRole("tab", { name: "Preview" }));
    const previewPanel = screen.getByRole("tabpanel", { name: "Preview" });

    const nodeChip = within(previewPanel).getByRole("link", { name: "pve01" });
    expect(nodeChip).toHaveAttribute("href", "/nodes/node-pve01");

    const pageChip = within(previewPanel).getByRole("link", { name: "Storage Guide" });
    expect(pageChip).toHaveAttribute("href", "/wiki/storage-guide");
  });

  it("renders live and deleted Mention chips and the Page Backlinks section", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-runbook",
        title: "Backup Runbook",
        slug: "backup-runbook",
        body: "Primary host [[node:node-1|old-name]], see [[page:page-storage|Storage]] and retired [[node:node-gone|legacy-nas]].",
        mentions: [
          {
            type: "node",
            id: "node-1",
            label: "pve-primary",
            detail_url: "/nodes/node-1",
            deleted: false,
          },
          {
            type: "page",
            id: "page-storage",
            label: "Storage Guide",
            detail_url: "/wiki/storage-guide",
            deleted: false,
          },
          {
            type: "node",
            id: "node-gone",
            label: "legacy-nas",
            deleted: true,
          },
        ],
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-03T12:00:00Z",
      },
      {
        id: "page-storage",
        title: "Storage Guide",
        slug: "storage-guide",
        body: "ZFS pool topology.",
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-02T12:00:00Z",
      },
    ]);
    state.registerHandlers();

    server.use(
      http.get("/api/v1/wiki/pages/:id/backlinks", ({ params }) => {
        if (params.id === "page-storage") {
          return HttpResponse.json({
            pages: [
              {
                id: "page-runbook",
                title: "Backup Runbook",
                slug: "backup-runbook",
                path: "backup-runbook",
                last_edited_by: mockEditor,
                updated_at: "2026-12-03T12:00:00Z",
              },
            ],
          });
        }
        return HttpResponse.json({ pages: [] });
      }),
    );

    render(<App initialPath="/wiki/backup-runbook" />);

    expect(await screen.findByRole("heading", { name: "Backup Runbook" })).toBeInTheDocument();
    const article = screen.getByRole("article");

    // Live chips show current resolved names (even when body has an older label snapshot) and link to detail URLs.
    const liveNodeChip = within(article).getByRole("link", { name: "pve-primary" });
    expect(liveNodeChip).toHaveAttribute("href", "/nodes/node-1");

    const livePageChip = within(article).getByRole("link", { name: "Storage Guide" });
    expect(livePageChip).toHaveAttribute("href", "/wiki/storage-guide");

    // Deleted chip renders struck through with last-known label and no link.
    const deletedChip = within(article)
      .getByText("legacy-nas")
      .closest("[data-mention-chip='deleted']");
    expect(deletedChip).not.toBeNull();
    expect(deletedChip).toHaveClass("line-through");
    expect(within(article).queryByRole("link", { name: /legacy-nas/ })).not.toBeInTheDocument();

    // Follow live Page chip to Storage Guide and verify Backlinks lists Backup Runbook.
    await user.click(livePageChip);

    expect(await screen.findByRole("heading", { name: "Storage Guide" })).toBeInTheDocument();
    const backlinksSection = screen.getByRole("region", { name: /Backlinks/i });
    const backlinkLink = await within(backlinksSection).findByRole("link", {
      name: /Backup Runbook/,
    });
    expect(backlinkLink).toHaveAttribute("href", "/wiki/backup-runbook");
  });

  it("mentions a Proxy Route via autocomplete with disambiguating context and follows its chip to open the drawer", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([]);
    state.registerHandlers();

    const edgeRoute = {
      id: "route-edge",
      hostname: "app.lab.internal",
      upstream_url: "http://10.0.10.20:8080",
      resolved_upstream: "http://10.0.10.20:8080",
      target_id: "caddy-edge",
      tls_mode: "auto",
      custom_directives: "",
      enabled: true,
      notes: "Public edge route",
      tags: [],
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-03T12:00:00Z",
    };

    const candidates: WikiMentionSearchResult[] = [
      {
        type: "proxy_route",
        id: "route-edge",
        label: "app.lab.internal",
        detail_url: "/proxy-routes?route=route-edge",
        context: "http://10.0.10.20:8080 · caddy-edge",
      },
      {
        type: "proxy_route",
        id: "route-lan",
        label: "app.lab.internal",
        detail_url: "/proxy-routes?route=route-lan",
        context: "http://10.0.10.21:8080 · caddy-lan",
      },
    ];

    server.use(
      http.get("/api/v1/wiki/mentions/autocomplete", ({ request }) => {
        const url = new URL(request.url);
        const q = (url.searchParams.get("q") ?? "").toLowerCase();
        const filtered = candidates.filter(
          (c) =>
            !q || c.label.toLowerCase().includes(q) || (c.context ?? "").toLowerCase().includes(q),
        );
        return HttpResponse.json({ query: q, results: filtered });
      }),
      http.post("/api/v1/wiki/pages", async ({ request }) => {
        const payload = (await request.json()) as { title?: string; slug?: string; body?: string };
        const created: WikiPage = {
          id: "page-ingress",
          title: payload.title ?? "Ingress",
          slug: payload.slug ?? "ingress",
          path: payload.slug ?? "ingress",
          body: payload.body ?? "",
          breadcrumbs: [
            {
              id: "page-ingress",
              title: payload.title ?? "Ingress",
              slug: payload.slug ?? "ingress",
              path: payload.slug ?? "ingress",
            },
          ],
          child_count: 0,
          tags: [],
          mentions: [
            {
              type: "proxy_route",
              id: "route-edge",
              label: "app.lab.internal",
              detail_url: "/proxy-routes?route=route-edge",
              deleted: false,
            },
          ],
          last_edited_by: mockEditor,
          created_at: "2026-12-05T10:00:00Z",
          updated_at: "2026-12-05T10:00:00Z",
        };
        server.use(
          http.get("/api/v1/wiki/pages/by-path", ({ request: req }) => {
            const p = new URL(req.url).searchParams.get("path");
            if (p === created.path) {
              return HttpResponse.json(created);
            }
            return HttpResponse.json({ detail: "not found" }, { status: 404 });
          }),
        );
        return HttpResponse.json(created, { status: 201 });
      }),
      http.get("/api/v1/proxy-routes", () =>
        HttpResponse.json({
          items: [edgeRoute],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/proxy-routes/:id", ({ params }) => {
        if (params.id === "route-edge") {
          return HttpResponse.json(edgeRoute);
        }
        return HttpResponse.json({ detail: "not found" }, { status: 404 });
      }),
    );

    render(<App initialPath="/wiki/-/new" />);

    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();
    await user.type(screen.getByLabelText("Title"), "Ingress Routing");

    const editorContent = await screen.findByLabelText("Markdown Content");
    await user.click(editorContent);
    await user.paste("Exposed via [[app.lab");

    const suggestions = await screen.findByRole("region", { name: "Mention suggestions" });
    // Both routes share the hostname label, disambiguated by context and labeled "Proxy Route".
    const edgeOption = await within(suggestions).findByRole("button", { name: /caddy-edge/ });
    expect(within(suggestions).getByRole("button", { name: /caddy-lan/ })).toBeInTheDocument();
    expect(edgeOption).toHaveTextContent(/Proxy Route/i);

    await user.click(edgeOption);
    await waitFor(() => {
      expect(editorContent.textContent).toContain("[[proxy_route:route-edge|app.lab.internal]]");
    });

    await user.click(screen.getByRole("button", { name: "Create Page" }));

    expect(await screen.findByRole("heading", { name: "Ingress Routing" })).toBeInTheDocument();
    const article = screen.getByRole("article");
    const routeChip = within(article).getByRole("link", { name: "app.lab.internal" });
    expect(routeChip).toHaveAttribute("href", "/proxy-routes?route=route-edge");

    // Following the chip opens the Proxy Routes list page with that route's edit drawer open.
    await user.click(routeChip);

    const drawer = await screen.findByRole("dialog", { name: "Edit app.lab.internal" });
    expect(await within(drawer).findByDisplayValue("app.lab.internal")).toBeInTheDocument();
    expect(await within(drawer).findByDisplayValue("http://10.0.10.20:8080")).toBeInTheDocument();
  });

  it("follows a DNS Record chip to the DNS Records list with that record's drawer open", async () => {
    const user = userEvent.setup();
    const state = createWikiMockState([
      {
        id: "page-dns",
        title: "DNS Overview",
        slug: "dns-overview",
        body: "Primary record [[dns_record:rec-1|A pve01.lab.internal]].",
        mentions: [
          {
            type: "dns_record",
            id: "rec-1",
            label: "A pve01.lab.internal",
            detail_url: "/dns?tab=records&record=rec-1",
            deleted: false,
          },
        ],
        created_at: "2026-12-01T10:00:00Z",
        updated_at: "2026-12-03T12:00:00Z",
      },
    ]);
    state.registerHandlers();

    const dnsZone = {
      id: "zone-1",
      name: "lab.internal",
      default_ttl: 300,
      notes: "",
      tags: [],
      record_count: 1,
      impacted_record_count: 0,
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-01T10:00:00Z",
    };

    const dnsRecord = {
      id: "rec-1",
      zone_id: "zone-1",
      zone_name: "lab.internal",
      record_type: "A",
      name: "pve01",
      fqdn: "pve01.lab.internal",
      value: "10.0.10.20",
      resolved_value: "10.0.10.20",
      last_resolved_value: "10.0.10.20",
      ip_changed: false,
      effective_ttl: 300,
      managed: true,
      notes: "",
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-01T10:00:00Z",
    };

    server.use(
      http.get("/api/v1/dns/zones", () =>
        HttpResponse.json({
          items: [dnsZone],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/dns/records", () =>
        HttpResponse.json({
          items: [dnsRecord],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/dns/records/:id", ({ params }) => {
        if (params.id === "rec-1") {
          return HttpResponse.json(dnsRecord);
        }
        return HttpResponse.json({ detail: "not found" }, { status: 404 });
      }),
    );

    render(<App initialPath="/wiki/dns-overview" />);

    expect(await screen.findByRole("heading", { name: "DNS Overview" })).toBeInTheDocument();
    const recordChip = screen.getByRole("link", { name: "A pve01.lab.internal" });
    expect(recordChip).toHaveAttribute("href", "/dns?tab=records&record=rec-1");

    await user.click(recordChip);

    const drawer = await screen.findByRole("dialog", { name: "Edit pve01.lab.internal" });
    expect(await within(drawer).findByDisplayValue("pve01")).toBeInTheDocument();
    expect(await within(drawer).findByDisplayValue("10.0.10.20")).toBeInTheDocument();
  });
});
