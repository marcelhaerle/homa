import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import {
  type InventoryIPAllocation,
  type InventoryNodeTreeItem,
  type InventorySubnet,
  type InventoryTag,
  server,
} from "./msw";

const coreTag: InventoryTag = {
  id: "tag-core",
  name: "core-net",
  slug: "core-net",
  color: "#4c8fd6",
  created_at: "2026-11-27T17:00:00Z",
  updated_at: "2026-11-27T17:00:00Z",
};

const sampleNodesTree: InventoryNodeTreeItem[] = [
  {
    id: "node-pve",
    name: "pve-01",
    node_type: "bare_metal",
    status: "active",
    tags: [],
    children: [],
  },
];

const mgmtSubnet: InventorySubnet = {
  id: "sub-mgmt",
  name: "Management LAN",
  vlan_id: 10,
  cidr: "10.0.10.0/24",
  ip_version: 4,
  gateway: "10.0.10.1",
  dhcp_start: "10.0.10.100",
  dhcp_end: "10.0.10.199",
  count_dhcp_pool: false,
  description: "Hypervisor & switch management",
  tags: [coreTag],
  notes: "## VLAN 10\n\nPrimary management network.",
  utilization: {
    allocated_count: 2,
    occupied_count: "2",
    total_usable: "254",
    available_count: "252",
    utilization_percent: 0.8,
    dhcp_pool_size: "100",
    dhcp_allocated_count: 1,
  },
  created_at: "2026-11-27T17:00:00Z",
  updated_at: "2026-11-27T17:00:00Z",
};

const ipv6Subnet: InventorySubnet = {
  id: "sub-v6",
  name: "Servers IPv6",
  vlan_id: 20,
  cidr: "fd00:20::/64",
  ip_version: 6,
  gateway: "fd00:20::1",
  count_dhcp_pool: false,
  description: "ULA IPv6 servers subnet",
  tags: [],
  notes: "",
  utilization: {
    allocated_count: 1,
    occupied_count: "1",
    total_usable: "18446744073709551615",
    available_count: "18446744073709551614",
    utilization_percent: 0,
    dhcp_allocated_count: 0,
  },
  created_at: "2026-11-27T17:05:00Z",
  updated_at: "2026-11-27T17:05:00Z",
};

const sampleAllocations: InventoryIPAllocation[] = [
  {
    id: "ip-1",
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
    notes: "Proxmox management interface",
    created_at: "2026-11-27T17:00:00Z",
    updated_at: "2026-11-27T17:00:00Z",
  },
  {
    id: "ip-2",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    subnet_cidr: "10.0.10.0/24",
    subnet_vlan_id: 10,
    address: "10.0.10.105",
    mac_address: "aa:bb:cc:dd:ee:99",
    allocation_type: "dhcp",
    status: "reserved",
    in_dhcp_range: true,
    notes: "DHCP lease reservation",
    created_at: "2026-11-27T17:02:00Z",
    updated_at: "2026-11-27T17:02:00Z",
  },
  {
    id: "ip-3",
    subnet_id: "sub-v6",
    subnet_name: "Servers IPv6",
    subnet_cidr: "fd00:20::/64",
    subnet_vlan_id: 20,
    address: "fd00:20::10",
    mac_address: "de:ad:be:ef:00:10",
    allocation_type: "vip",
    status: "active",
    in_dhcp_range: false,
    notes: "Ingress VIP",
    created_at: "2026-11-27T17:06:00Z",
    updated_at: "2026-11-27T17:06:00Z",
  },
];

describe("Homa Networks, Subnets & IPAM UI", () => {
  it("creates a new subnet via slide-over drawer and renders utilization summaries", async () => {
    const user = userEvent.setup();
    let subnets: InventorySubnet[] = [mgmtSubnet];
    let createdPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/subnets", () =>
        HttpResponse.json({
          items: subnets,
          total: subnets.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.post("/api/v1/subnets", async ({ request }) => {
        createdPayload = (await request.json()) as Record<string, unknown>;
        const next: InventorySubnet = {
          id: "sub-iot",
          name: String(createdPayload.name),
          vlan_id: createdPayload.vlan_id ? Number(createdPayload.vlan_id) : undefined,
          cidr: String(createdPayload.cidr),
          ip_version: String(createdPayload.cidr).includes(":") ? 6 : 4,
          gateway: createdPayload.gateway ? String(createdPayload.gateway) : undefined,
          dhcp_start: createdPayload.dhcp_start ? String(createdPayload.dhcp_start) : undefined,
          dhcp_end: createdPayload.dhcp_end ? String(createdPayload.dhcp_end) : undefined,
          count_dhcp_pool: Boolean(createdPayload.count_dhcp_pool),
          description: String(createdPayload.description ?? ""),
          tags: [coreTag],
          notes: String(createdPayload.notes ?? ""),
          utilization: {
            allocated_count: 0,
            occupied_count: createdPayload.count_dhcp_pool ? "100" : "0",
            total_usable: "254",
            available_count: "254",
            utilization_percent: 0,
            dhcp_pool_size: "100",
            dhcp_allocated_count: 0,
          },
          created_at: "2026-11-27T17:10:00Z",
          updated_at: "2026-11-27T17:10:00Z",
        };
        subnets = [...subnets, next];
        return HttpResponse.json(next, { status: 201 });
      }),
    );

    render(<App initialPath="/networks" />);

    expect(await screen.findByRole("link", { name: "Management LAN" })).toBeInTheDocument();
    expect(screen.getByText("10.0.10.0/24")).toBeInTheDocument();
    expect(screen.getByText(/2 \/ 254 · 0.8%/)).toBeInTheDocument();

    // Open New Subnet drawer and submit a new VLAN subnet.
    await user.click(screen.getByRole("button", { name: /new subnet/i }));
    const drawer = await screen.findByRole("dialog", { name: /new subnet/i });

    await user.type(within(drawer).getByLabelText(/subnet name/i), "IoT VLAN");
    await user.type(within(drawer).getByLabelText(/vlan id/i), "30");
    await user.type(within(drawer).getByLabelText(/cidr prefix/i), "10.0.30.0/24");
    await user.type(within(drawer).getByLabelText(/gateway/i), "10.0.30.1");
    await user.type(within(drawer).getByLabelText(/dhcp pool start/i), "10.0.30.100");
    await user.type(within(drawer).getByLabelText(/dhcp pool end/i), "10.0.30.199");
    await user.type(within(drawer).getByLabelText(/description/i), "Smart home sensors");
    await user.click(within(drawer).getByLabelText(/^core-net$/i));
    await user.click(within(drawer).getByRole("button", { name: /create subnet/i }));

    await waitFor(() => {
      expect(createdPayload).toEqual({
        name: "IoT VLAN",
        vlan_id: 30,
        cidr: "10.0.30.0/24",
        gateway: "10.0.30.1",
        dhcp_start: "10.0.30.100",
        dhcp_end: "10.0.30.199",
        description: "Smart home sensors",
        tag_ids: ["tag-core"],
        notes: "",
      });
    });

    expect(await screen.findByRole("link", { name: "IoT VLAN" })).toBeInTheDocument();
    expect(screen.getByText("10.0.30.0/24")).toBeInTheDocument();
  });

  it("allocates an IP on Subnet detail with one-click Next Available IP prefill", async () => {
    const user = userEvent.setup();
    let allocs: InventoryIPAllocation[] = [sampleAllocations[0], sampleAllocations[1]];
    let createdAllocPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/subnets/:id", () =>
        HttpResponse.json({
          ...mgmtSubnet,
          utilization: {
            ...mgmtSubnet.utilization,
            allocated_count: allocs.length,
            occupied_count: String(allocs.length),
            available_count: String(254 - allocs.length),
          },
        }),
      ),
      http.get("/api/v1/subnets/:id/next-ip", () =>
        HttpResponse.json({
          subnet_id: "sub-mgmt",
          address: "10.0.10.2",
          in_dhcp_range: false,
        }),
      ),
      http.get("/api/v1/ip-allocations", () =>
        HttpResponse.json({
          items: allocs,
          total: allocs.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.post("/api/v1/ip-allocations", async ({ request }) => {
        createdAllocPayload = (await request.json()) as Record<string, unknown>;
        const next: InventoryIPAllocation = {
          id: "ip-new",
          subnet_id: "sub-mgmt",
          subnet_name: "Management LAN",
          subnet_cidr: "10.0.10.0/24",
          subnet_vlan_id: 10,
          address: String(createdAllocPayload.address),
          mac_address: String(createdAllocPayload.mac_address ?? ""),
          allocation_type: String(createdAllocPayload.allocation_type ?? "static"),
          status: String(createdAllocPayload.status ?? "active"),
          node_id: createdAllocPayload.node_id ? String(createdAllocPayload.node_id) : undefined,
          node_name: createdAllocPayload.node_id ? "pve-01" : undefined,
          in_dhcp_range: false,
          notes: String(createdAllocPayload.notes ?? ""),
          created_at: "2026-11-27T17:15:00Z",
          updated_at: "2026-11-27T17:15:00Z",
        };
        allocs = [...allocs, next];
        return HttpResponse.json(next, { status: 201 });
      }),
    );

    render(<App initialPath="/networks/sub-mgmt" />);

    expect(await screen.findByRole("heading", { name: "Management LAN" })).toBeInTheDocument();
    expect(await screen.findByText("10.0.10.105")).toBeInTheDocument();
    expect(screen.getAllByText("DHCP Pool").length).toBeGreaterThanOrEqual(2);
    expect(screen.queryByText("Counted in utilization")).not.toBeInTheDocument();

    // Click one-click Next Available IP button to open drawer prefilled with 10.0.10.2.
    await user.click(screen.getByRole("button", { name: /next available ip/i }));
    const drawer = await screen.findByRole("dialog", { name: /allocate ip/i });

    await waitFor(() => {
      expect(within(drawer).getByLabelText(/ip address/i)).toHaveValue("10.0.10.2");
    });

    await user.type(within(drawer).getByLabelText(/mac address/i), "aa:bb:cc:dd:ee:02");
    await user.selectOptions(within(drawer).getByLabelText(/linked node/i), "node-pve");
    await user.type(within(drawer).getByLabelText(/notes/i), "Backup NIC");
    await user.click(within(drawer).getByRole("button", { name: /save allocation/i }));

    await waitFor(() => {
      expect(createdAllocPayload).toEqual({
        subnet_id: "sub-mgmt",
        address: "10.0.10.2",
        mac_address: "aa:bb:cc:dd:ee:02",
        allocation_type: "static",
        status: "active",
        node_id: "node-pve",
        notes: "Backup NIC",
      });
    });

    expect(await screen.findByText("10.0.10.2")).toBeInTheDocument();
  });

  it("filters the global IPAM allocations grid by subnet, status, allocation type, and IP/MAC search", async () => {
    const user = userEvent.setup();

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/subnets", () =>
        HttpResponse.json({
          items: [mgmtSubnet, ipv6Subnet],
          total: 2,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/ip-allocations", ({ request }) => {
        const url = new URL(request.url);
        let filtered = [...sampleAllocations];
        const subnetId = url.searchParams.get("subnet_id");
        const status = url.searchParams.get("status");
        const allocType = url.searchParams.get("allocation_type");
        const search = url.searchParams.get("search")?.toLowerCase();

        if (subnetId) {
          filtered = filtered.filter((a) => a.subnet_id === subnetId);
        }
        if (status) {
          filtered = filtered.filter((a) => a.status === status);
        }
        if (allocType) {
          filtered = filtered.filter((a) => a.allocation_type === allocType);
        }
        if (search) {
          filtered = filtered.filter(
            (a) =>
              a.address.toLowerCase().includes(search) ||
              (a.mac_address ?? "").toLowerCase().includes(search),
          );
        }

        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 25,
          total_pages: filtered.length > 0 ? 1 : 0,
        });
      }),
    );

    render(<App initialPath="/networks" />);

    expect(await screen.findByRole("link", { name: "Management LAN" })).toBeInTheDocument();

    // Switch to All IP Allocations tab.
    await user.click(screen.getByRole("button", { name: /ip allocations/i }));
    expect(await screen.findByText("10.0.10.10")).toBeInTheDocument();
    expect(screen.getByText("10.0.10.105")).toBeInTheDocument();
    expect(screen.getByText("fd00:20::10")).toBeInTheDocument();

    // Filter by subnet.
    await user.selectOptions(screen.getByLabelText(/filter by subnet/i), "sub-v6");
    await waitFor(() => {
      expect(screen.queryByText("10.0.10.10")).not.toBeInTheDocument();
    });
    expect(screen.getByText("fd00:20::10")).toBeInTheDocument();

    // Clear and filter by allocation type = dhcp.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByText("10.0.10.10");

    await user.selectOptions(screen.getByLabelText(/filter by allocation type/i), "dhcp");
    await waitFor(() => {
      expect(screen.queryByText("10.0.10.10")).not.toBeInTheDocument();
    });
    expect(screen.getByText("10.0.10.105")).toBeInTheDocument();

    // Clear and filter by status = reserved.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByText("10.0.10.10");

    await user.selectOptions(screen.getByLabelText(/filter by status/i), "reserved");
    await waitFor(() => {
      expect(screen.queryByText("fd00:20::10")).not.toBeInTheDocument();
    });
    expect(screen.getByText("10.0.10.105")).toBeInTheDocument();

    // Clear and search by MAC fragment, then by IP address fragment.
    await user.click(screen.getByRole("button", { name: /clear filters/i }));
    await screen.findByText("10.0.10.10");

    const searchInput = screen.getByLabelText(/search ip or mac/i);
    await user.type(searchInput, "de:ad:be");
    await waitFor(() => {
      expect(screen.queryByText("10.0.10.10")).not.toBeInTheDocument();
    });
    expect(screen.getByText("fd00:20::10")).toBeInTheDocument();

    await user.clear(searchInput);
    await user.type(searchInput, "10.0.10.105");
    await waitFor(() => {
      expect(screen.queryByText("fd00:20::10")).not.toBeInTheDocument();
    });
    expect(screen.getByText("10.0.10.105")).toBeInTheDocument();
  });

  it("disables and unchecks Count DHCP pool as occupied when no pool is entered and submits it when enabled", async () => {
    const user = userEvent.setup();
    let createdPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/subnets", () =>
        HttpResponse.json({
          items: [mgmtSubnet],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.post("/api/v1/subnets", async ({ request }) => {
        createdPayload = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          {
            ...mgmtSubnet,
            id: "sub-guest",
            name: String(createdPayload.name),
            cidr: String(createdPayload.cidr),
            dhcp_start: String(createdPayload.dhcp_start ?? ""),
            dhcp_end: String(createdPayload.dhcp_end ?? ""),
            count_dhcp_pool: Boolean(createdPayload.count_dhcp_pool),
          },
          { status: 201 },
        );
      }),
    );

    render(<App initialPath="/networks" />);
    expect(await screen.findByRole("link", { name: "Management LAN" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /new subnet/i }));
    const drawer = await screen.findByRole("dialog", { name: /new subnet/i });

    const countToggle = within(drawer).getByLabelText(/count dhcp pool as occupied/i);
    expect(countToggle).toBeDisabled();
    expect(countToggle).not.toBeChecked();

    await user.type(within(drawer).getByLabelText(/subnet name/i), "Guest VLAN");
    await user.type(within(drawer).getByLabelText(/cidr prefix/i), "10.0.40.0/24");
    await user.type(within(drawer).getByLabelText(/dhcp pool start/i), "10.0.40.100");
    // Still disabled until both start and end are entered.
    expect(countToggle).toBeDisabled();

    await user.type(within(drawer).getByLabelText(/dhcp pool end/i), "10.0.40.199");
    expect(countToggle).toBeEnabled();

    await user.click(countToggle);
    expect(countToggle).toBeChecked();

    // Clearing DHCP pool end disables and unchecks the toggle.
    await user.clear(within(drawer).getByLabelText(/dhcp pool end/i));
    expect(countToggle).toBeDisabled();
    expect(countToggle).not.toBeChecked();

    // Re-enter end, re-check, and submit.
    await user.type(within(drawer).getByLabelText(/dhcp pool end/i), "10.0.40.199");
    await user.click(countToggle);
    await user.click(within(drawer).getByRole("button", { name: /create subnet/i }));

    await waitFor(() => {
      expect(createdPayload).toMatchObject({
        name: "Guest VLAN",
        cidr: "10.0.40.0/24",
        dhcp_start: "10.0.40.100",
        dhcp_end: "10.0.40.199",
        count_dhcp_pool: true,
      });
    });
  });

  it("renders occupied_count in UtilizationBar, keeps IP Allocations count, and shows Counted in utilization on DHCP Pool card", async () => {
    const user = userEvent.setup();
    let updatedPayload: Record<string, unknown> | null = null;
    let currentSubnet: InventorySubnet = {
      ...mgmtSubnet,
      id: "sub-counted",
      name: "Guest WiFi",
      count_dhcp_pool: true,
      utilization: {
        allocated_count: 2,
        occupied_count: "101",
        total_usable: "254",
        available_count: "152",
        utilization_percent: 39.8,
        dhcp_pool_size: "100",
        dhcp_allocated_count: 1,
      },
    };

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/nodes/tree", () => HttpResponse.json({ roots: sampleNodesTree })),
      http.get("/api/v1/subnets/:id", () => HttpResponse.json(currentSubnet)),
      http.patch("/api/v1/subnets/:id", async ({ request }) => {
        updatedPayload = (await request.json()) as Record<string, unknown>;
        currentSubnet = {
          ...currentSubnet,
          count_dhcp_pool: Boolean(updatedPayload.count_dhcp_pool),
        };
        return HttpResponse.json(currentSubnet);
      }),
      http.get("/api/v1/ip-allocations", () =>
        HttpResponse.json({
          items: [sampleAllocations[0], sampleAllocations[1]],
          total: 2,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
    );

    render(<App initialPath="/networks/sub-counted" />);

    expect(await screen.findByRole("heading", { name: "Guest WiFi" })).toBeInTheDocument();
    expect(screen.getByText(/101 \/ 254 · 39.8%/)).toBeInTheDocument();
    expect(screen.getByText("152 available")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /IP Allocations \(2\)/i })).toBeInTheDocument();
    expect(screen.getByText("Counted in utilization")).toBeInTheDocument();
    expect(screen.queryByText("DHCP Range")).not.toBeInTheDocument();

    // Open Edit Subnet drawer: toggle should be pre-checked, and unchecking submits count_dhcp_pool: false.
    await user.click(screen.getByRole("button", { name: /edit subnet/i }));
    const editDrawer = await screen.findByRole("dialog", { name: /edit guest wifi/i });
    const countToggle = within(editDrawer).getByLabelText(/count dhcp pool as occupied/i);
    expect(countToggle).toBeEnabled();
    expect(countToggle).toBeChecked();

    await user.click(countToggle);
    await user.click(within(editDrawer).getByRole("button", { name: /save changes/i }));

    await waitFor(() => {
      expect(updatedPayload).toMatchObject({ count_dhcp_pool: false });
    });
  });
});
