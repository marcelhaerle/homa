import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import {
  type GlobalSearchResult,
  type InventoryIPAllocation,
  type InventoryNodeDetail,
  type InventoryNodeTreeItem,
  type InventoryService,
  type InventorySubnet,
  type InventoryTag,
  server,
} from "./msw";

const coreTag: InventoryTag = {
  id: "tag-core",
  name: "core",
  slug: "core",
  color: "#4c8fd6",
  created_at: "2026-11-27T17:00:00Z",
  updated_at: "2026-11-27T17:00:00Z",
};

const mediaTag: InventoryTag = {
  id: "tag-media",
  name: "media",
  slug: "media",
  color: "#3ea875",
  created_at: "2026-11-27T17:00:00Z",
  updated_at: "2026-11-27T17:00:00Z",
};

const sampleNodesTree: InventoryNodeTreeItem[] = [
  {
    id: "node-pve",
    name: "pve-01",
    node_type: "bare_metal",
    status: "active",
    tags: [coreTag],
    children: [],
  },
  {
    id: "node-nas",
    name: "truenas-01",
    node_type: "appliance",
    status: "active",
    tags: [],
    children: [],
  },
];

const sampleAllocations: InventoryIPAllocation[] = [
  {
    id: "ip-pve",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    subnet_cidr: "10.0.10.0/24",
    subnet_vlan_id: 10,
    address: "10.0.10.10",
    mac_address: "aa:bb:cc:dd:ee:10",
    allocation_type: "static",
    status: "active",
    node_id: "node-pve",
    node_name: "pve-01",
    in_dhcp_range: false,
    notes: "PVE primary NIC",
    created_at: "2026-11-27T17:00:00Z",
    updated_at: "2026-11-27T17:00:00Z",
  },
  {
    id: "ip-nas",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    subnet_cidr: "10.0.10.0/24",
    subnet_vlan_id: 10,
    address: "10.0.10.20",
    mac_address: "aa:bb:cc:dd:ee:20",
    allocation_type: "static",
    status: "active",
    node_id: "node-nas",
    node_name: "truenas-01",
    in_dhcp_range: false,
    notes: "NAS NIC",
    created_at: "2026-11-27T17:00:00Z",
    updated_at: "2026-11-27T17:00:00Z",
  },
  {
    id: "ip-vip",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    subnet_cidr: "10.0.10.0/24",
    subnet_vlan_id: 10,
    address: "10.0.10.50",
    allocation_type: "vip",
    status: "active",
    in_dhcp_range: false,
    notes: "Floating DNS VIP",
    created_at: "2026-11-27T17:00:00Z",
    updated_at: "2026-11-27T17:00:00Z",
  },
];

const sampleServices: InventoryService[] = [
  {
    id: "svc-pve",
    name: "Proxmox VE UI",
    node_id: "node-pve",
    node_name: "pve-01",
    ip_allocation_id: "ip-pve",
    ip_address: "10.0.10.10",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    port: 8006,
    protocol: "https",
    url: "https://pve-01.homelab.local:8006",
    app_type: "proxmox",
    status: "active",
    tags: [coreTag],
    notes: "Primary hypervisor web interface.",
    created_at: "2026-11-27T17:00:00Z",
    updated_at: "2026-11-27T17:00:00Z",
  },
  {
    id: "svc-dns",
    name: "Technitium DNS",
    node_id: "node-pve",
    node_name: "pve-01",
    ip_allocation_id: "ip-vip",
    ip_address: "10.0.10.50",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    port: 53,
    protocol: "udp",
    app_type: "technitium",
    status: "active",
    tags: [coreTag],
    notes: "",
    created_at: "2026-11-27T17:02:00Z",
    updated_at: "2026-11-27T17:02:00Z",
  },
  {
    id: "svc-jellyfin",
    name: "Jellyfin",
    node_id: "node-nas",
    node_name: "truenas-01",
    ip_allocation_id: "ip-nas",
    ip_address: "10.0.10.20",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    port: 8096,
    protocol: "http",
    url: "http://10.0.10.20:8096",
    app_type: "jellyfin",
    status: "degraded",
    tags: [mediaTag],
    notes: "Media streaming server.",
    created_at: "2026-11-27T17:05:00Z",
    updated_at: "2026-11-27T17:05:00Z",
  },
];

const sampleSubnet: InventorySubnet = {
  id: "sub-mgmt",
  name: "Management LAN",
  vlan_id: 10,
  cidr: "10.0.10.0/24",
  ip_version: 4,
  gateway: "10.0.10.1",
  count_dhcp_pool: false,
  description: "Core management VLAN",
  tags: [coreTag],
  notes: "",
  utilization: {
    allocated_count: 3,
    occupied_count: "3",
    total_usable: "254",
    available_count: "250",
    utilization_percent: 1.2,
    dhcp_allocated_count: 0,
  },
  created_at: "2026-11-27T17:00:00Z",
  updated_at: "2026-11-27T17:00:00Z",
};

describe("Homa Services Directory & Global Search UI", () => {
  it("browses, filters, sorts, and paginates the Services directory TanStack Table", async () => {
    const user = userEvent.setup();
    const seenQueries: string[] = [];

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag, mediaTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/services", ({ request }) => {
        const url = new URL(request.url);
        seenQueries.push(url.searchParams.toString());

        let filtered = [...sampleServices];
        const nodeId = url.searchParams.get("node_id");
        const status = url.searchParams.get("status");
        const protocol = url.searchParams.get("protocol");
        const appType = url.searchParams.get("app_type");
        const tagId = url.searchParams.get("tag_id");
        const search = url.searchParams.get("search")?.toLowerCase();

        if (nodeId) {
          filtered = filtered.filter((s) => s.node_id === nodeId);
        }
        if (status) {
          filtered = filtered.filter((s) => s.status === status);
        }
        if (protocol) {
          filtered = filtered.filter((s) => s.protocol === protocol);
        }
        if (appType) {
          filtered = filtered.filter((s) => s.app_type === appType);
        }
        if (tagId) {
          filtered = filtered.filter((s) => (s.tags ?? []).some((t) => t.id === tagId));
        }
        if (search) {
          filtered = filtered.filter(
            (s) =>
              s.name.toLowerCase().includes(search) ||
              String(s.port ?? "").includes(search) ||
              (s.url ?? "").toLowerCase().includes(search),
          );
        }

        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: Number(url.searchParams.get("page") ?? "1"),
          page_size: Number(url.searchParams.get("page_size") ?? "25"),
          total_pages: filtered.length > 0 ? 2 : 0,
          app_types: ["jellyfin", "proxmox", "technitium"],
        });
      }),
    );

    render(<App initialPath="/services" />);

    expect(await screen.findByRole("link", { name: "Proxmox VE UI" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Technitium DNS" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Jellyfin" })).toBeInTheDocument();

    // Filter by protocol = udp.
    await user.selectOptions(screen.getByLabelText(/filter by protocol/i), "udp");
    await waitFor(() => {
      expect(screen.queryByRole("link", { name: "Jellyfin" })).not.toBeInTheDocument();
    });
    expect(screen.getByRole("link", { name: "Technitium DNS" })).toBeInTheDocument();

    // Clear and filter by app type = jellyfin.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByRole("link", { name: "Proxmox VE UI" });

    await user.selectOptions(screen.getByLabelText(/filter by app type/i), "jellyfin");
    await waitFor(() => {
      expect(screen.queryByRole("link", { name: "Proxmox VE UI" })).not.toBeInTheDocument();
    });
    expect(screen.getByRole("link", { name: "Jellyfin" })).toBeInTheDocument();

    // Clear and sort by port, then paginate.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByRole("link", { name: "Proxmox VE UI" });

    await user.click(screen.getByRole("button", { name: /sort by port/i }));
    await waitFor(() => {
      expect(seenQueries.some((q) => q.includes("sort_by=port"))).toBe(true);
    });

    await user.click(screen.getByRole("button", { name: /^next$/i }));
    await waitFor(() => {
      expect(seenQueries.some((q) => q.includes("page=2"))).toBe(true);
    });
  });

  it("creates a new service via slide-over drawer with node-scoped IP filtering", async () => {
    const user = userEvent.setup();
    let services: InventoryService[] = [sampleServices[0]];
    let createdPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag, mediaTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/ip-allocations", () =>
        HttpResponse.json({
          items: sampleAllocations,
          total: sampleAllocations.length,
          page: 1,
          page_size: 100,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/services", () =>
        HttpResponse.json({
          items: services,
          total: services.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
          app_types: ["proxmox"],
        }),
      ),
      http.post("/api/v1/services", async ({ request }) => {
        createdPayload = (await request.json()) as Record<string, unknown>;
        const next: InventoryService = {
          id: "svc-grafana",
          name: String(createdPayload.name),
          node_id: String(createdPayload.node_id),
          node_name: "pve-01",
          ip_allocation_id: createdPayload.ip_allocation_id
            ? String(createdPayload.ip_allocation_id)
            : undefined,
          ip_address: createdPayload.ip_allocation_id === "ip-pve" ? "10.0.10.10" : undefined,
          port: createdPayload.port ? Number(createdPayload.port) : undefined,
          protocol: String(createdPayload.protocol ?? "https"),
          url: createdPayload.url ? String(createdPayload.url) : undefined,
          app_type: createdPayload.app_type ? String(createdPayload.app_type) : undefined,
          status: String(createdPayload.status ?? "active"),
          tags: [coreTag],
          notes: String(createdPayload.notes ?? ""),
          created_at: "2026-11-27T17:15:00Z",
          updated_at: "2026-11-27T17:15:00Z",
        };
        services = [...services, next];
        return HttpResponse.json(next, { status: 201 });
      }),
    );

    render(<App initialPath="/services" />);

    expect(await screen.findByRole("link", { name: "Proxmox VE UI" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /new service/i }));
    const drawer = await screen.findByRole("dialog", { name: /new service/i });

    await user.type(within(drawer).getByLabelText(/service name/i), "Grafana");
    await user.selectOptions(within(drawer).getByLabelText(/hosting node/i), "node-pve");

    // IP Allocation selector should show pve-01's IP (10.0.10.10) and unassigned VIP (10.0.10.50),
    // but NOT truenas-01's node-bound IP (10.0.10.20).
    const ipSelect = within(drawer).getByLabelText(/ip allocation/i);
    await waitFor(() => {
      expect(within(ipSelect).getByRole("option", { name: /10\.0\.10\.10/ })).toBeInTheDocument();
    });
    expect(within(ipSelect).getByRole("option", { name: /10\.0\.10\.50/ })).toBeInTheDocument();
    expect(
      within(ipSelect).queryByRole("option", { name: /10\.0\.10\.20/ }),
    ).not.toBeInTheDocument();

    await user.selectOptions(ipSelect, "ip-pve");
    await user.type(within(drawer).getByLabelText(/^port$/i), "3000");
    await user.selectOptions(within(drawer).getByLabelText(/^protocol$/i), "https");
    await user.type(within(drawer).getByLabelText(/url \/ path/i), "https://grafana.homelab.local");
    await user.type(within(drawer).getByLabelText(/application type/i), "grafana");
    await user.click(within(drawer).getByLabelText(/^core$/i));
    await user.type(within(drawer).getByLabelText(/markdown notes/i), "Metrics dashboard.");

    await user.click(within(drawer).getByRole("button", { name: /create service/i }));

    await waitFor(() => {
      expect(createdPayload).toEqual({
        name: "Grafana",
        node_id: "node-pve",
        ip_allocation_id: "ip-pve",
        port: 3000,
        protocol: "https",
        url: "https://grafana.homelab.local",
        app_type: "grafana",
        status: "active",
        tag_ids: ["tag-core"],
        notes: "Metrics dashboard.",
      });
    });

    expect(await screen.findByRole("link", { name: "Grafana" })).toBeInTheDocument();
  });

  it("lists Services running on a Node detail page with quick-launch external links", async () => {
    const nodeDetail: InventoryNodeDetail = {
      id: "node-pve",
      name: "pve-01",
      node_type: "bare_metal",
      status: "active",
      child_count: 0,
      tags: [coreTag],
      notes: "",
      created_at: "2026-11-27T17:00:00Z",
      updated_at: "2026-11-27T17:00:00Z",
      ancestors: [],
      children: [],
      ip_allocations: [],
      services: [
        {
          id: "svc-pve",
          name: "Proxmox VE UI",
          ip_allocation_id: "ip-pve",
          ip_address: "10.0.10.10",
          port: 8006,
          protocol: "https",
          url: "https://pve-01.homelab.local:8006",
          app_type: "proxmox",
          status: "active",
          tags: [coreTag],
          notes: "",
        },
        {
          id: "svc-dns",
          name: "Technitium DNS",
          ip_allocation_id: "ip-vip",
          ip_address: "10.0.10.50",
          port: 53,
          protocol: "udp",
          app_type: "technitium",
          status: "active",
          tags: [],
          notes: "",
        },
      ],
    };

    server.use(
      http.get("/api/v1/nodes/:id", () => HttpResponse.json(nodeDetail)),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
    );

    render(<App initialPath="/nodes/node-pve" />);

    expect(await screen.findByRole("heading", { name: "pve-01" })).toBeInTheDocument();
    expect(screen.getByText(/services \(2\)/i)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Proxmox VE UI" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Technitium DNS" })).toBeInTheDocument();

    const launchLink = screen.getByRole("link", { name: /open proxmox ve ui/i });
    expect(launchLink).toHaveAttribute("href", "https://pve-01.homelab.local:8006");
    expect(launchLink).toHaveAttribute("target", "_blank");
  });

  it("opens Global Search via header trigger and navigates directly to grouped cross-entity results", async () => {
    const user = userEvent.setup();

    const searchResult: GlobalSearchResult = {
      query: "pve",
      total: 5,
      nodes: [
        {
          id: "node-pve",
          name: "pve-01",
          node_type: "bare_metal",
          status: "active",
        },
      ],
      subnets: [
        {
          id: "sub-mgmt",
          name: "Management LAN",
          cidr: "10.0.10.0/24",
          vlan_id: 10,
          ip_version: 4,
        },
      ],
      ip_allocations: [
        {
          id: "ip-pve",
          subnet_id: "sub-mgmt",
          subnet_name: "Management LAN",
          address: "10.0.10.10",
          mac_address: "aa:bb:cc:dd:ee:10",
          allocation_type: "static",
          status: "active",
          node_id: "node-pve",
          node_name: "pve-01",
        },
      ],
      services: [
        {
          id: "svc-pve",
          name: "Proxmox VE UI",
          node_id: "node-pve",
          node_name: "pve-01",
          ip_address: "10.0.10.10",
          port: 8006,
          protocol: "https",
          url: "https://pve-01.homelab.local:8006",
          app_type: "proxmox",
          status: "active",
        },
      ],
      tags: [
        {
          id: "tag-media",
          name: "media",
          slug: "media",
          color: "#3ea875",
          node_count: 0,
          subnet_count: 0,
          service_count: 1,
        },
      ],
    };

    const nodeDetailForSearch: InventoryNodeDetail = {
      id: "node-pve",
      name: "pve-01",
      node_type: "bare_metal",
      status: "active",
      child_count: 0,
      tags: [coreTag],
      notes: "",
      created_at: "2026-11-27T17:00:00Z",
      updated_at: "2026-11-27T17:00:00Z",
      ancestors: [],
      children: [],
      ip_allocations: [],
      services: [],
    };

    server.use(
      http.get("/api/v1/search", ({ request }) => {
        const q = new URL(request.url).searchParams.get("q") ?? "";
        if (!q.trim()) {
          return HttpResponse.json({
            query: "",
            total: 0,
            nodes: [],
            subnets: [],
            ip_allocations: [],
            services: [],
            tags: [],
          });
        }
        return HttpResponse.json(searchResult);
      }),
      http.get("/api/v1/services/:id", () => HttpResponse.json(sampleServices[0])),
      http.get("/api/v1/services", ({ request }) => {
        const tagId = new URL(request.url).searchParams.get("tag_id");
        const filtered = tagId
          ? sampleServices.filter((s) => (s.tags ?? []).some((t) => t.id === tagId))
          : sampleServices;
        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
          app_types: ["jellyfin", "proxmox"],
        });
      }),
      http.get("/api/v1/nodes/:id", () => HttpResponse.json(nodeDetailForSearch)),
      http.get("/api/v1/subnets/:id", () => HttpResponse.json(sampleSubnet)),
      http.get("/api/v1/ip-allocations", ({ request }) => {
        const search = new URL(request.url).searchParams.get("search") ?? "";
        const filtered = search
          ? sampleAllocations.filter((a) => a.address.includes(search))
          : sampleAllocations;
        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag, mediaTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
    );

    render(<App initialPath="/" />);

    const searchTrigger = await screen.findByRole("button", { name: /search inventory/i });
    expect(searchTrigger).toBeEnabled();

    await user.click(searchTrigger);
    const palette = await screen.findByRole("dialog", { name: /global search/i });
    const searchBox = within(palette).getByRole("searchbox", { name: /search inventory/i });

    await user.type(searchBox, "pve");

    // Verify grouped results render across Nodes, Services, Subnets, IP Allocations, and Tags.
    expect(await within(palette).findByText("Proxmox VE UI")).toBeInTheDocument();
    expect(within(palette).getByText("pve-01")).toBeInTheDocument();
    expect(within(palette).getByText("Management LAN")).toBeInTheDocument();
    expect(within(palette).getByText("10.0.10.10")).toBeInTheDocument();
    expect(within(palette).getByText("aa:bb:cc:dd:ee:10")).toBeInTheDocument();
    expect(within(palette).getByText("media")).toBeInTheDocument();

    // Select the Service result and verify direct navigation to the Service detail page.
    await user.click(within(palette).getByRole("button", { name: /proxmox ve ui/i }));

    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: /global search/i })).not.toBeInTheDocument();
    });
    expect(await screen.findByRole("heading", { name: "Proxmox VE UI" })).toBeInTheDocument();
    expect(screen.getByText("10.0.10.10:8006")).toBeInTheDocument();

    // Re-open with Ctrl+K shortcut and navigate to a Node result.
    await user.keyboard("{Control>}k{/Control}");
    let reopened = await screen.findByRole("dialog", { name: /global search/i });
    await user.type(within(reopened).getByRole("searchbox", { name: /search inventory/i }), "pve");
    await within(reopened).findByText("Bare Metal");
    await user.click(within(reopened).getByRole("button", { name: /pve-01.*bare metal/i }));
    expect(await screen.findByRole("heading", { name: "pve-01" })).toBeInTheDocument();

    // Re-open with Ctrl+K and navigate to an IP Allocation result (prefilters Subnet IP table).
    await user.keyboard("{Control>}k{/Control}");
    reopened = await screen.findByRole("dialog", { name: /global search/i });
    await user.type(within(reopened).getByRole("searchbox", { name: /search inventory/i }), "pve");
    await within(reopened).findByText("aa:bb:cc:dd:ee:10");
    await user.click(within(reopened).getByRole("button", { name: /aa:bb:cc:dd:ee:10/i }));
    expect(await screen.findByRole("heading", { name: "Management LAN" })).toBeInTheDocument();
    expect(await screen.findByDisplayValue("10.0.10.10")).toBeInTheDocument();

    // Re-open with Ctrl+K and navigate to a service-scoped Tag result (routes to /services?tag_id=...).
    await user.keyboard("{Control>}k{/Control}");
    reopened = await screen.findByRole("dialog", { name: /global search/i });
    await user.type(within(reopened).getByRole("searchbox", { name: /search inventory/i }), "pve");
    await within(reopened).findByText("media");
    await user.click(within(reopened).getByRole("button", { name: /media/i }));
    expect(await screen.findByRole("link", { name: "Jellyfin" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Proxmox VE UI" })).not.toBeInTheDocument();
  });

  it("renders a Health column showing each Service's derived Entity Health", async () => {
    const servicesWithHealth: InventoryService[] = [
      { ...sampleServices[0], health: "healthy" },
      { ...sampleServices[1], health: "unhealthy" },
      { ...sampleServices[2], health: "paused" },
      {
        ...sampleServices[0],
        id: "svc-unmonitored",
        name: "Unmonitored Worker",
        health: "unknown",
      },
    ];

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag, mediaTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/services", () =>
        HttpResponse.json({
          items: servicesWithHealth,
          total: servicesWithHealth.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
          app_types: ["proxmox", "jellyfin", "technitium"],
        }),
      ),
    );

    render(<App initialPath="/services" />);

    expect(await screen.findByRole("columnheader", { name: /^health$/i })).toBeInTheDocument();
    const proxmoxRow = screen.getByRole("link", { name: "Proxmox VE UI" }).closest("tr");
    const jellyfinRow = screen.getByRole("link", { name: "Jellyfin" }).closest("tr");
    const dnsRow = screen.getByRole("link", { name: "Technitium DNS" }).closest("tr");
    const unknownRow = screen.getByRole("link", { name: "Unmonitored Worker" }).closest("tr");

    expect(proxmoxRow).not.toBeNull();
    expect(jellyfinRow).not.toBeNull();
    expect(dnsRow).not.toBeNull();
    expect(unknownRow).not.toBeNull();

    expect(within(proxmoxRow as HTMLElement).getByText("Healthy")).toBeInTheDocument();
    expect(within(dnsRow as HTMLElement).getByText("Unhealthy")).toBeInTheDocument();
    expect(within(jellyfinRow as HTMLElement).getByText("Paused")).toBeInTheDocument();
    expect(within(unknownRow as HTMLElement).getByText("Unknown")).toBeInTheDocument();
  });
});
