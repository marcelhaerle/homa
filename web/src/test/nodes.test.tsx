import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import {
  type InventoryNode,
  type InventoryNodeDetail,
  type InventoryNodeTreeItem,
  type InventoryTag,
  server,
} from "./msw";

const prodTag: InventoryTag = {
  id: "tag-prod",
  name: "prod",
  slug: "prod",
  color: "#3ea875",
  created_at: "2026-11-26T17:00:00Z",
  updated_at: "2026-11-26T17:00:00Z",
};

const edgeTag: InventoryTag = {
  id: "tag-edge",
  name: "edge",
  slug: "edge",
  color: "#4c8fd6",
  created_at: "2026-11-26T17:00:00Z",
  updated_at: "2026-11-26T17:00:00Z",
};

const sampleNodes: InventoryNode[] = [
  {
    id: "node-pve",
    name: "pve-01",
    node_type: "bare_metal",
    status: "active",
    child_count: 1,
    tags: [prodTag],
    notes: "Primary hypervisor",
    created_at: "2026-11-26T17:00:00Z",
    updated_at: "2026-11-26T17:00:00Z",
  },
  {
    id: "node-vm",
    name: "k3s-worker-1",
    node_type: "vm",
    status: "active",
    parent_node_id: "node-pve",
    parent_name: "pve-01",
    child_count: 1,
    tags: [prodTag, edgeTag],
    notes: "Kubernetes worker node",
    created_at: "2026-11-26T17:05:00Z",
    updated_at: "2026-11-26T17:05:00Z",
  },
  {
    id: "node-sw",
    name: "core-switch",
    node_type: "network_device",
    status: "maintenance",
    child_count: 0,
    tags: [],
    notes: "24-port managed switch",
    created_at: "2026-11-26T17:10:00Z",
    updated_at: "2026-11-26T17:10:00Z",
  },
];

const sampleTree: InventoryNodeTreeItem[] = [
  {
    id: "node-pve",
    name: "pve-01",
    node_type: "bare_metal",
    status: "active",
    tags: [prodTag],
    children: [
      {
        id: "node-vm",
        name: "k3s-worker-1",
        node_type: "vm",
        status: "active",
        parent_node_id: "node-pve",
        tags: [prodTag, edgeTag],
        children: [],
      },
    ],
  },
  {
    id: "node-sw",
    name: "core-switch",
    node_type: "network_device",
    status: "maintenance",
    tags: [],
    children: [],
  },
];

describe("Homa hierarchical Nodes, Tags, and Markdown Notes UI", () => {
  it("renders Nodes TanStack Table with multi-column filtering, sorting, pagination, and hierarchy tree", async () => {
    const user = userEvent.setup();
    const seenQueries: string[] = [];

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [prodTag, edgeTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleTree })),
      http.get("/api/v1/nodes", ({ request }) => {
        const url = new URL(request.url);
        seenQueries.push(url.searchParams.toString());

        let filtered = [...sampleNodes];
        const nodeType = url.searchParams.get("node_type");
        const status = url.searchParams.get("status");
        const tagId = url.searchParams.get("tag_id");
        const search = url.searchParams.get("search");
        const sortDir = url.searchParams.get("sort_dir") ?? "asc";

        if (nodeType) {
          filtered = filtered.filter((n) => n.node_type === nodeType);
        }
        if (status) {
          filtered = filtered.filter((n) => n.status === status);
        }
        if (tagId) {
          filtered = filtered.filter((n) => (n.tags ?? []).some((t) => t.id === tagId));
        }
        if (search) {
          filtered = filtered.filter((n) => n.name.toLowerCase().includes(search.toLowerCase()));
        }
        filtered.sort((a, b) =>
          sortDir === "desc" ? b.name.localeCompare(a.name) : a.name.localeCompare(b.name),
        );

        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: Number(url.searchParams.get("page") ?? "1"),
          page_size: Number(url.searchParams.get("page_size") ?? "25"),
          total_pages: filtered.length > 0 ? 2 : 0,
        });
      }),
    );

    render(<App initialPath="/nodes" />);

    expect((await screen.findAllByRole("link", { name: "pve-01" })).length).toBeGreaterThanOrEqual(
      1,
    );
    expect(screen.getByRole("link", { name: "k3s-worker-1" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "core-switch" })).toBeInTheDocument();

    // Filter by node type = vm.
    await user.selectOptions(screen.getByLabelText(/filter by type/i), "vm");
    await waitFor(() => {
      expect(screen.queryByRole("link", { name: "core-switch" })).not.toBeInTheDocument();
    });
    expect(screen.getByRole("link", { name: "k3s-worker-1" })).toBeInTheDocument();

    // Reset filters, filter by tag, and sort by Name descending.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByRole("link", { name: "core-switch" });

    await user.selectOptions(screen.getByLabelText(/filter by tag/i), "tag-edge");
    await waitFor(() => {
      expect(screen.queryByRole("link", { name: "core-switch" })).not.toBeInTheDocument();
    });
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByRole("link", { name: "core-switch" });

    await user.click(screen.getByRole("button", { name: /sort by name/i }));
    await waitFor(() => {
      expect(
        seenQueries.some((q) => q.includes("sort_by=name") && q.includes("sort_dir=desc")),
      ).toBe(true);
    });

    // Advance pagination via Next button.
    await user.click(screen.getByRole("button", { name: /^next$/i }));
    await waitFor(() => {
      expect(seenQueries.some((q) => q.includes("page=2"))).toBe(true);
    });

    // Switch to Hierarchy view and collapse/expand child branch.
    await user.click(screen.getByRole("button", { name: /hierarchy/i }));
    expect(await screen.findByRole("tree", { name: /node hierarchy/i })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "k3s-worker-1" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /collapse pve-01/i }));
    expect(screen.queryByRole("link", { name: "k3s-worker-1" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /expand pve-01/i }));
    expect(screen.getByRole("link", { name: "k3s-worker-1" })).toBeInTheDocument();
  });

  it("manages shared tags and creates a child node via slide-over drawers", async () => {
    const user = userEvent.setup();
    let tags: InventoryTag[] = [prodTag];
    let nodes: InventoryNode[] = [sampleNodes[0]];
    let createdTagPayload: Record<string, unknown> | null = null;
    let deletedTagId: string | null = null;
    let createdNodePayload: Record<string, unknown> | null = null;
    let updatedNodePayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags })),
      http.post("/api/v1/tags", async ({ request }) => {
        createdTagPayload = (await request.json()) as Record<string, unknown>;
        const next: InventoryTag = {
          id: "tag-storage",
          name: String(createdTagPayload.name),
          slug: String(createdTagPayload.name).toLowerCase(),
          color: String(createdTagPayload.color ?? "#4c8fd6"),
          created_at: "2026-11-26T17:20:00Z",
          updated_at: "2026-11-26T17:20:00Z",
        };
        tags = [...tags, next];
        return HttpResponse.json(next, { status: 201 });
      }),
      http.delete("/api/v1/tags/:id", ({ params }) => {
        deletedTagId = String(params.id);
        tags = tags.filter((t) => t.id !== deletedTagId);
        return new HttpResponse(null, { status: 204 });
      }),
      http.get("/api/v1/nodes/tree", () =>
        HttpResponse.json({
          roots: [
            {
              id: "node-pve",
              name: "pve-01",
              node_type: "bare_metal",
              status: "active",
              tags: [prodTag],
              children: [],
            },
          ],
        }),
      ),
      http.get("/api/v1/nodes", () =>
        HttpResponse.json({
          items: nodes,
          total: nodes.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.post("/api/v1/nodes", async ({ request }) => {
        createdNodePayload = (await request.json()) as Record<string, unknown>;
        const assigned = tags.filter((t) =>
          ((createdNodePayload?.tag_ids as string[] | undefined) ?? []).includes(t.id),
        );
        const created: InventoryNode = {
          id: "node-truenas",
          name: String(createdNodePayload.name),
          node_type: String(createdNodePayload.node_type),
          status: String(createdNodePayload.status ?? "active"),
          parent_node_id: createdNodePayload.parent_node_id
            ? String(createdNodePayload.parent_node_id)
            : undefined,
          parent_name: createdNodePayload.parent_node_id ? "pve-01" : undefined,
          child_count: 0,
          tags: assigned,
          notes: String(createdNodePayload.notes ?? ""),
          created_at: "2026-11-26T17:25:00Z",
          updated_at: "2026-11-26T17:25:00Z",
        };
        nodes = [...nodes, created];
        return HttpResponse.json({ ...created, ancestors: [], children: [] }, { status: 201 });
      }),
      http.patch("/api/v1/nodes/:id", async ({ params, request }) => {
        updatedNodePayload = (await request.json()) as Record<string, unknown>;
        const targetId = String(params.id);
        nodes = nodes.map((n) =>
          n.id === targetId
            ? {
                ...n,
                name: String(updatedNodePayload?.name ?? n.name),
                status: String(updatedNodePayload?.status ?? n.status),
              }
            : n,
        );
        const updated = nodes.find((n) => n.id === targetId) ?? nodes[0];
        return HttpResponse.json({ ...updated, ancestors: [], children: [] });
      }),
    );

    render(<App initialPath="/nodes" />);

    expect(await screen.findByRole("link", { name: "pve-01" })).toBeInTheDocument();

    // Open Manage Tags drawer, create a new tag, and delete the old tag.
    await user.click(screen.getByRole("button", { name: /manage tags/i }));
    const tagsDrawer = await screen.findByRole("dialog", { name: /shared tags/i });
    await user.type(within(tagsDrawer).getByLabelText(/tag name/i), "storage");
    const colorInput = within(tagsDrawer).getByLabelText(/hex color/i);
    await user.clear(colorInput);
    await user.type(colorInput, "#d49a3a");
    await user.click(within(tagsDrawer).getByRole("button", { name: /create tag/i }));

    await waitFor(() => {
      expect(createdTagPayload).toEqual({ name: "storage", color: "#d49a3a" });
    });
    expect(await within(tagsDrawer).findByText("storage")).toBeInTheDocument();

    await user.click(within(tagsDrawer).getByRole("button", { name: /delete tag prod/i }));
    await waitFor(() => {
      expect(deletedTagId).toBe("tag-prod");
    });
    await user.click(within(tagsDrawer).getByRole("button", { name: /close drawer/i }));

    // Open New Node drawer and create a child VM under pve-01 with the new tag and Markdown notes.
    await user.click(screen.getByRole("button", { name: /new node/i }));
    const nodeDrawer = await screen.findByRole("dialog", { name: /new node/i });
    await user.type(within(nodeDrawer).getByLabelText(/node name/i), "truenas-vm");
    await user.selectOptions(within(nodeDrawer).getByLabelText(/^type$/i), "vm");
    await user.selectOptions(within(nodeDrawer).getByLabelText(/parent node/i), "node-pve");
    await user.click(within(nodeDrawer).getByLabelText(/^storage$/i));
    await user.type(within(nodeDrawer).getByLabelText(/markdown notes/i), "# TrueNAS VM");
    await user.click(within(nodeDrawer).getByRole("button", { name: /create node/i }));

    await waitFor(() => {
      expect(createdNodePayload).toEqual({
        name: "truenas-vm",
        node_type: "vm",
        status: "active",
        parent_node_id: "node-pve",
        tag_ids: ["tag-storage"],
        notes: "# TrueNAS VM",
      });
    });

    expect(await screen.findByRole("link", { name: "truenas-vm" })).toBeInTheDocument();

    // Edit the created node via the slide-over edit drawer.
    await user.click(screen.getByRole("button", { name: /edit truenas-vm/i }));
    const editDrawer = await screen.findByRole("dialog", { name: /edit truenas-vm/i });
    const editName = within(editDrawer).getByLabelText(/node name/i);
    await user.clear(editName);
    await user.type(editName, "truenas-scale");
    await user.selectOptions(within(editDrawer).getByLabelText(/^status$/i), "maintenance");
    await user.click(within(editDrawer).getByRole("button", { name: /save changes/i }));

    await waitFor(() => {
      expect(updatedNodePayload).toMatchObject({
        name: "truenas-scale",
        status: "maintenance",
      });
    });
    expect(await screen.findByRole("link", { name: "truenas-scale" })).toBeInTheDocument();
  });

  it("displays node parent lineage, child nodes, tags, and safely renders/persists Markdown notes", async () => {
    const user = userEvent.setup();
    let detail: InventoryNodeDetail = {
      ...sampleNodes[1],
      notes: "## Runbook\n\nThis node is **critical**.\n\n<script>window.__xss = 1</script>",
      ancestors: [
        {
          id: "node-pve",
          name: "pve-01",
          node_type: "bare_metal",
          status: "active",
        },
      ],
      children: [
        {
          id: "node-lxc",
          name: "caddy-lxc",
          node_type: "lxc",
          status: "maintenance",
        },
      ],
      ip_allocations: [
        {
          id: "ip-1",
          subnet_id: "sub-mgmt",
          subnet_name: "Management LAN",
          subnet_cidr: "10.0.10.0/24",
          subnet_vlan_id: 10,
          address: "10.0.10.21",
          mac_address: "aa:bb:cc:dd:ee:21",
          allocation_type: "static",
          status: "active",
          in_dhcp_range: false,
          notes: "Primary NIC",
        },
      ],
      services: [],
    };
    let patchedNotes: string | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [prodTag, edgeTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleTree })),
      http.get("/api/v1/nodes/:id", () => HttpResponse.json(detail)),
      http.patch("/api/v1/nodes/:id", async ({ request }) => {
        const body = (await request.json()) as { notes?: string };
        patchedNotes = body.notes ?? null;
        detail = { ...detail, notes: body.notes ?? detail.notes };
        return HttpResponse.json(detail);
      }),
    );

    render(<App initialPath="/nodes/node-vm" />);

    expect(await screen.findByRole("heading", { name: "k3s-worker-1" })).toBeInTheDocument();
    expect(screen.getByRole("navigation", { name: /node lineage/i })).toHaveTextContent("pve-01");
    expect(screen.getByRole("link", { name: "caddy-lxc" })).toBeInTheDocument();
    expect(screen.getByText("10.0.10.21")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Management LAN/i })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Runbook" })).toBeInTheDocument();
    expect(screen.getByText("critical").tagName).toBe("STRONG");
    expect(document.querySelector("script")).toBeNull();

    // Edit Markdown notes and persist.
    await user.click(screen.getByRole("button", { name: /edit notes/i }));
    const editor = screen.getByLabelText(/markdown notes editor/i);
    await user.clear(editor);
    await user.type(editor, "## Maintenance Window\n\nReboot Sundays at 03:00 UTC.");
    await user.click(screen.getByRole("button", { name: /save notes/i }));

    await waitFor(() => {
      expect(patchedNotes).toBe("## Maintenance Window\n\nReboot Sundays at 03:00 UTC.");
    });
    expect(await screen.findByRole("heading", { name: "Maintenance Window" })).toBeInTheDocument();
  });

  it("renders a Health column showing each Node's derived Entity Health", async () => {
    const nodesWithHealth: InventoryNode[] = [
      { ...sampleNodes[0], health: "healthy" },
      { ...sampleNodes[1], health: "unhealthy" },
      { ...sampleNodes[2], health: "paused" },
      {
        ...sampleNodes[0],
        id: "node-unmonitored",
        name: "unmonitored-box",
        health: "unknown",
      },
    ];

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [prodTag, edgeTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleTree })),
      http.get("/api/v1/nodes", () =>
        HttpResponse.json({
          items: nodesWithHealth,
          total: nodesWithHealth.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
    );

    render(<App initialPath="/nodes" />);

    expect(await screen.findByRole("columnheader", { name: /^health$/i })).toBeInTheDocument();
    const pveRow = screen.getAllByRole("link", { name: "pve-01" })[0]?.closest("tr") ?? null;
    const workerRow = screen.getByRole("link", { name: "k3s-worker-1" }).closest("tr");
    const swRow = screen.getByRole("link", { name: "core-switch" }).closest("tr");
    const unknownRow = screen.getByRole("link", { name: "unmonitored-box" }).closest("tr");

    expect(pveRow).not.toBeNull();
    expect(workerRow).not.toBeNull();
    expect(swRow).not.toBeNull();
    expect(unknownRow).not.toBeNull();

    expect(within(pveRow as HTMLElement).getByText("Healthy")).toBeInTheDocument();
    expect(within(workerRow as HTMLElement).getByText("Unhealthy")).toBeInTheDocument();
    expect(within(swRow as HTMLElement).getByText("Paused")).toBeInTheDocument();
    expect(within(unknownRow as HTMLElement).getByText("Unknown")).toBeInTheDocument();
  });
});
