import { App } from "@/App";
import type {
  InventoryTag,
  WikiPage,
  WikiPageSummary,
  WikiPageTag,
  WikiPageTreeItem,
} from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const mockTags: InventoryTag[] = [
  {
    id: "tag-network",
    name: "Network",
    slug: "network",
    color: "#4c8fd6",
    created_at: "2026-12-05T08:00:00Z",
    updated_at: "2026-12-05T08:00:00Z",
  },
  {
    id: "tag-runbook",
    name: "Runbook",
    slug: "runbook",
    color: "#2ea043",
    created_at: "2026-12-05T08:00:00Z",
    updated_at: "2026-12-05T08:00:00Z",
  },
  {
    id: "tag-storage",
    name: "Storage",
    slug: "storage",
    color: "#d29922",
    created_at: "2026-12-05T08:00:00Z",
    updated_at: "2026-12-05T08:00:00Z",
  },
];

function toPageTag(tag: InventoryTag): WikiPageTag {
  return { id: tag.id, name: tag.name, slug: tag.slug, color: tag.color };
}

describe("Wiki Page Tags assignment, chips, and tree/recent filtering", () => {
  it("assigns and removes shared Tags on Page edit and displays them as tag chips on Page view", async () => {
    const user = userEvent.setup();
    let currentTags: WikiPageTag[] = [toPageTag(mockTags[2])]; // initially Storage
    let capturedPatchTagIds: string[] | undefined;

    const buildPage = (): WikiPage => ({
      id: "page-truenas",
      title: "TrueNAS Guide",
      slug: "truenas",
      path: "truenas",
      body: "ZFS pool setup.",
      breadcrumbs: [
        { id: "page-truenas", title: "TrueNAS Guide", slug: "truenas", path: "truenas" },
      ],
      child_count: 0,
      tags: currentTags,
      mentions: [],
      created_at: "2026-12-05T09:00:00Z",
      updated_at: "2026-12-05T09:30:00Z",
    });

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: mockTags })),
      http.get("/api/v1/wiki/pages/tree", () =>
        HttpResponse.json({
          roots: [
            {
              id: "page-truenas",
              title: "TrueNAS Guide",
              slug: "truenas",
              path: "truenas",
              tags: currentTags,
              child_count: 0,
              children: [],
            },
          ],
        }),
      ),
      http.get("/api/v1/wiki/pages/by-path", () => HttpResponse.json(buildPage())),
      http.patch("/api/v1/wiki/pages/:id", async ({ request }) => {
        const body = (await request.json()) as { tag_ids?: string[] };
        capturedPatchTagIds = body.tag_ids;
        currentTags = mockTags.filter((t) => (body.tag_ids ?? []).includes(t.id)).map(toPageTag);
        return HttpResponse.json(buildPage());
      }),
    );

    render(<App initialPath="/wiki/truenas/-/edit" />);

    const storageCheckbox = await screen.findByRole("checkbox", { name: "Storage" });
    const runbookCheckbox = screen.getByRole("checkbox", { name: "Runbook" });
    expect(storageCheckbox).toBeChecked();
    expect(runbookCheckbox).not.toBeChecked();

    // Remove Storage and assign Runbook.
    await user.click(storageCheckbox);
    await user.click(runbookCheckbox);
    await user.click(screen.getByRole("button", { name: /save changes/i }));

    await waitFor(() => {
      expect(screen.getByRole("heading", { level: 1, name: "TrueNAS Guide" })).toBeInTheDocument();
    });

    expect(capturedPatchTagIds).toEqual(["tag-runbook"]);
    const article = screen.getByRole("article");
    expect(within(article).getByText("Runbook")).toBeInTheDocument();
    expect(within(article).queryByText("Storage")).not.toBeInTheDocument();
  });

  it("filters the Wiki tree (preserving ancestors) and Recently updated list by one or more Tags", async () => {
    const user = userEvent.setup();

    const networkTag = toPageTag(mockTags[0]);
    const runbookTag = toPageTag(mockTags[1]);
    const storageTag = toPageTag(mockTags[2]);

    const fullTree: WikiPageTreeItem[] = [
      {
        id: "page-infra",
        title: "Infrastructure",
        slug: "infrastructure",
        path: "infrastructure",
        tags: [],
        child_count: 2,
        children: [
          {
            id: "page-vlan",
            title: "VLAN Guide",
            slug: "vlan-guide",
            path: "infrastructure/vlan-guide",
            parent_page_id: "page-infra",
            tags: [networkTag, runbookTag],
            child_count: 0,
            children: [],
          },
          {
            id: "page-cabling",
            title: "Switch Cabling",
            slug: "switch-cabling",
            path: "infrastructure/switch-cabling",
            parent_page_id: "page-infra",
            tags: [networkTag],
            child_count: 0,
            children: [],
          },
        ],
      },
      {
        id: "page-storage",
        title: "Storage Notes",
        slug: "storage-notes",
        path: "storage-notes",
        tags: [storageTag],
        child_count: 0,
        children: [],
      },
    ];

    const allRecent: WikiPageSummary[] = [
      {
        id: "page-vlan",
        title: "VLAN Guide",
        slug: "vlan-guide",
        path: "infrastructure/vlan-guide",
        parent_page_id: "page-infra",
        tags: [networkTag, runbookTag],
        updated_at: "2026-12-05T10:00:00Z",
      },
      {
        id: "page-cabling",
        title: "Switch Cabling",
        slug: "switch-cabling",
        path: "infrastructure/switch-cabling",
        parent_page_id: "page-infra",
        tags: [networkTag],
        updated_at: "2026-12-05T09:30:00Z",
      },
      {
        id: "page-storage",
        title: "Storage Notes",
        slug: "storage-notes",
        path: "storage-notes",
        tags: [storageTag],
        updated_at: "2026-12-05T09:00:00Z",
      },
    ];

    const parseTagFilter = (url: URL): string[] => {
      const raw = url.searchParams.getAll("tag_id");
      return raw.flatMap((v) => v.split(",")).filter(Boolean);
    };

    const filterTree = (items: WikiPageTreeItem[], required: string[]): WikiPageTreeItem[] => {
      if (required.length === 0) return items;
      const out: WikiPageTreeItem[] = [];
      for (const item of items) {
        const children = filterTree(item.children ?? [], required);
        const have = new Set((item.tags ?? []).map((t) => t.id));
        const selfMatches = required.every((id) => have.has(id));
        if (!selfMatches && children.length === 0) {
          continue;
        }
        out.push({ ...item, children, child_count: children.length });
      }
      return out;
    };

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: mockTags })),
      http.get("/api/v1/wiki/pages/tree", ({ request }) => {
        const reqTags = parseTagFilter(new URL(request.url));
        return HttpResponse.json({ roots: filterTree(fullTree, reqTags) });
      }),
      http.get("/api/v1/wiki/pages/recent", ({ request }) => {
        const reqTags = parseTagFilter(new URL(request.url));
        const filtered =
          reqTags.length === 0
            ? allRecent
            : allRecent.filter((p) => {
                const have = new Set((p.tags ?? []).map((t) => t.id));
                return reqTags.every((id) => have.has(id));
              });
        return HttpResponse.json({ pages: filtered });
      }),
    );

    render(<App initialPath="/wiki" />);

    const sidebar = await screen.findByRole("complementary", { name: /wiki pages tree/i });
    await waitFor(() => {
      expect(within(sidebar).getByText("Storage Notes")).toBeInTheDocument();
    });

    const recentHeading = await screen.findByRole("heading", { name: /recently updated/i });
    const recentSection = recentHeading.closest("section") as HTMLElement;

    // Filter by Network tag: keeps untagged ancestor Infrastructure, hides Storage Notes in tree and recent list.
    await user.click(within(sidebar).getByRole("button", { name: /filter by tag network/i }));

    await waitFor(() => {
      expect(within(sidebar).queryByText("Storage Notes")).not.toBeInTheDocument();
      expect(within(recentSection).queryByText("Storage Notes")).not.toBeInTheDocument();
    });
    expect(within(sidebar).getByText("Infrastructure")).toBeInTheDocument();
    expect(within(sidebar).getByText("VLAN Guide")).toBeInTheDocument();
    expect(within(sidebar).getByText("Switch Cabling")).toBeInTheDocument();
    expect(within(recentSection).getByText("VLAN Guide")).toBeInTheDocument();
    expect(within(recentSection).getByText("Switch Cabling")).toBeInTheDocument();

    // Add Runbook tag: narrows to Infrastructure -> VLAN Guide only (and VLAN Guide in recent list).
    await user.click(within(sidebar).getByRole("button", { name: /filter by tag runbook/i }));

    await waitFor(() => {
      expect(within(sidebar).queryByText("Switch Cabling")).not.toBeInTheDocument();
      expect(within(recentSection).queryByText("Switch Cabling")).not.toBeInTheDocument();
    });
    expect(within(sidebar).getByText("Infrastructure")).toBeInTheDocument();
    expect(within(sidebar).getByText("VLAN Guide")).toBeInTheDocument();
    expect(within(recentSection).getByText("VLAN Guide")).toBeInTheDocument();

    // Clear filter restores Storage Notes in both tree and recent list.
    await user.click(within(sidebar).getByRole("button", { name: /clear/i }));
    await waitFor(() => {
      expect(within(sidebar).getByText("Storage Notes")).toBeInTheDocument();
      expect(within(recentSection).getByText("Storage Notes")).toBeInTheDocument();
    });
  });
});
