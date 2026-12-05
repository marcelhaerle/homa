import { App } from "@/App";
import type {
  GlobalSearchResult,
  WikiPage,
  WikiPageTreeItem,
  WikiSearchHit,
} from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const mockTree: WikiPageTreeItem[] = [
  {
    id: "page-storage",
    title: "Storage",
    slug: "storage",
    path: "storage",
    tags: [],
    child_count: 1,
    children: [
      {
        id: "page-truenas",
        title: "TrueNAS Scale Guide",
        slug: "truenas-scale-guide",
        path: "storage/truenas-scale-guide",
        parent_page_id: "page-storage",
        tags: [],
        child_count: 0,
        children: [],
      },
    ],
  },
];

const mockTrueNASPage: WikiPage = {
  id: "page-truenas",
  title: "TrueNAS Scale Guide",
  slug: "truenas-scale-guide",
  path: "storage/truenas-scale-guide",
  body: "Pool layout, scrub schedule, and ZFS replication.",
  parent_page_id: "page-storage",
  breadcrumbs: [
    { id: "page-storage", title: "Storage", slug: "storage", path: "storage" },
    {
      id: "page-truenas",
      title: "TrueNAS Scale Guide",
      slug: "truenas-scale-guide",
      path: "storage/truenas-scale-guide",
    },
  ],
  child_count: 0,
  tags: [],
  mentions: [],
  created_at: "2026-12-05T09:00:00Z",
  updated_at: "2026-12-05T09:30:00Z",
};

describe("Wiki full-text search screen and ⌘K Pages integration", () => {
  it("searches Wiki Pages with highlighted snippets and navigates to the selected Page", async () => {
    const user = userEvent.setup();
    const hits: WikiSearchHit[] = [
      {
        id: "page-truenas",
        title: "TrueNAS Scale Guide",
        path: "storage/truenas-scale-guide",
        snippet: "<mark>TrueNAS</mark> Scale Guide — <script>alert(1)</script> ZFS pool layout",
      },
      {
        id: "page-backups",
        title: "Weekly Backup Checklist",
        path: "weekly-backup-checklist",
        snippet: "…replicate nightly to <mark>TrueNAS</mark> over WireGuard…",
      },
    ];

    server.use(
      http.get("/api/v1/wiki/pages/tree", () => HttpResponse.json({ roots: mockTree })),
      http.get("/api/v1/wiki/pages/recent", () => HttpResponse.json({ pages: [] })),
      http.get("/api/v1/wiki/pages/search", ({ request }) => {
        const url = new URL(request.url);
        const q = (url.searchParams.get("q") ?? "").trim().toLowerCase();
        if (q.startsWith("truen")) {
          return HttpResponse.json({ query: url.searchParams.get("q") ?? "", results: hits });
        }
        return HttpResponse.json({ query: url.searchParams.get("q") ?? "", results: [] });
      }),
      http.get("/api/v1/wiki/pages/by-path", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("path") === "storage/truenas-scale-guide") {
          return HttpResponse.json(mockTrueNASPage);
        }
        return HttpResponse.json({ status: 404, title: "Not Found" }, { status: 404 });
      }),
    );

    render(<App initialPath="/wiki" />);

    const searchLink = await screen.findByRole("link", { name: /search wiki/i });
    await user.click(searchLink);

    const searchInput = await screen.findByRole("searchbox", { name: /search wiki pages/i });
    await user.type(searchInput, "trueN");

    const resultsList = await screen.findByRole("list", { name: /wiki search results/i });
    expect(
      within(resultsList).getByRole("link", { name: /TrueNAS Scale Guide/i }),
    ).toBeInTheDocument();
    expect(within(resultsList).getByText("/storage/truenas-scale-guide")).toBeInTheDocument();
    expect(within(resultsList).getByText("/weekly-backup-checklist")).toBeInTheDocument();

    // Highlighted <mark> elements are rendered and raw HTML is escaped as text (no <script> tag).
    const marks = resultsList.querySelectorAll("mark");
    expect(marks.length).toBeGreaterThanOrEqual(2);
    expect(marks[0]?.textContent).toBe("TrueNAS");
    expect(document.querySelector("script")).toBeNull();
    expect(within(resultsList).getByText(/<script>alert\(1\)<\/script>/)).toBeInTheDocument();

    // Clicking a result navigates to the Page view.
    await user.click(within(resultsList).getByRole("link", { name: /TrueNAS Scale Guide/i }));
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { level: 1, name: "TrueNAS Scale Guide" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByText(/Pool layout, scrub schedule, and ZFS replication\./),
    ).toBeInTheDocument();
  });

  it("shows a Pages group in the ⌘K global search palette and navigates to the chosen Page", async () => {
    const user = userEvent.setup();
    const searchResult: GlobalSearchResult = {
      query: "trueN",
      total: 1,
      nodes: [],
      subnets: [],
      ip_allocations: [],
      services: [],
      dns_zones: [],
      dns_records: [],
      proxy_routes: [],
      tags: [],
      pages: [
        {
          id: "page-truenas",
          title: "TrueNAS Scale Guide",
          path: "storage/truenas-scale-guide",
        },
      ],
    };

    server.use(
      http.get("/api/v1/search", () => HttpResponse.json(searchResult)),
      http.get("/api/v1/wiki/pages/tree", () => HttpResponse.json({ roots: mockTree })),
      http.get("/api/v1/wiki/pages/by-path", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("path") === "storage/truenas-scale-guide") {
          return HttpResponse.json(mockTrueNASPage);
        }
        return HttpResponse.json({ status: 404, title: "Not Found" }, { status: 404 });
      }),
    );

    render(<App initialPath="/" />);

    const trigger = await screen.findByRole("button", { name: /search inventory/i });
    await user.click(trigger);

    const dialog = await screen.findByRole("dialog");
    const input = within(dialog).getByRole("searchbox", { name: /search inventory/i });
    await user.type(input, "trueN");

    await waitFor(() => {
      expect(within(dialog).getByText("Pages")).toBeInTheDocument();
    });

    const pageResult = within(dialog).getByRole("button", { name: /TrueNAS Scale Guide/i });
    expect(within(dialog).getByText("/storage/truenas-scale-guide")).toBeInTheDocument();

    await user.click(pageResult);

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(
        screen.getByRole("heading", { level: 1, name: "TrueNAS Scale Guide" }),
      ).toBeInTheDocument();
    });
  });
});
