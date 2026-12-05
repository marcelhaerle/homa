import { App } from "@/App";
import type { WikiPage, WikiPageSummary, WikiPageTreeItem } from "@/lib/api/client";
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
      last_edited_by: mockEditor,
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
        last_edited_by: mockEditor,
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
        };
        const updated: MockPage = {
          ...existing,
          title: patch.title ?? existing.title,
          slug: patch.slug ?? existing.slug,
          body: patch.body ?? existing.body,
          parent_page_id:
            patch.parent_page_id === undefined
              ? existing.parent_page_id
              : patch.parent_page_id || undefined,
          updated_at: "2026-12-03T18:05:00Z",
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

  return { pages, registerHandlers };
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
});
