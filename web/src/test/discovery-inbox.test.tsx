import { App } from "@/App";
import type {
  InboxCounts,
  InboxItem,
  InventoryNode,
  InventoryService,
  InventorySubnet,
} from "@/lib/api/client";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const labSubnet: InventorySubnet = {
  id: "sub-lab-1",
  name: "Homelab LAN",
  cidr: "10.0.20.0/24",
  ip_version: 4,
  vlan_id: 20,
  gateway: "10.0.20.1",
  count_dhcp_pool: false,
  description: "",
  notes: "",
  utilization: {
    allocated_count: 4,
    occupied_count: "4",
    total_usable: "254",
    available_count: "249",
    utilization_percent: 1.6,
    dhcp_allocated_count: 0,
  },
  tags: [],
  created_at: "2026-11-28T08:00:00Z",
  updated_at: "2026-11-28T08:00:00Z",
};

const existingNode: InventoryNode = {
  id: "node-pve-1",
  name: "pve-01",
  node_type: "bare_metal",
  status: "active",
  child_count: 0,
  tags: [],
  notes: "",
  online: true,
  last_seen_at: "2026-11-29T09:00:00Z",
  created_at: "2026-11-28T08:00:00Z",
  updated_at: "2026-11-29T09:00:00Z",
};

const existingService: InventoryService = {
  id: "svc-grafana-1",
  name: "Monitoring Dashboard",
  node_id: existingNode.id,
  node_name: existingNode.name,
  protocol: "http",
  status: "active",
  tags: [],
  notes: "",
  created_at: "2026-11-28T08:00:00Z",
  updated_at: "2026-11-28T08:00:00Z",
};

function computeCounts(items: InboxItem[]): InboxCounts {
  return {
    pending: items.filter((i) => i.status === "pending").length,
    ignored: items.filter((i) => i.status === "ignored").length,
    promoted: items.filter((i) => i.status === "promoted").length,
    merged: items.filter((i) => i.status === "merged").length,
    total: items.length,
  };
}

describe("Discovery Inbox triage workflows", () => {
  it("supports Promote (pre-filled form), Merge into existing Node, and Ignore / Restore with live badge updates", async () => {
    const items: InboxItem[] = [
      {
        id: "inbox-ha-1",
        dedupe_key: "host:mac:52:54:00:cc:00:03",
        item_type: "host",
        status: "pending",
        provider_type: "pure_go_active",
        subnet_id: labSubnet.id,
        subnet_name: labSubnet.name,
        subnet_cidr: labSubnet.cidr,
        ip_address: "10.0.20.30",
        mac_address: "52:54:00:cc:00:03",
        hostname: "ha-pi.local",
        hostnames: ["ha-pi.local"],
        port: 8123,
        protocol: "http",
        url: "http://10.0.20.30:8123",
        app_type: "home_assistant",
        app_name: "Home Assistant",
        tls_sans: [],
        open_ports: [],
        fingerprint_summary: "Home Assistant (8123)",
        seen_count: 2,
        first_seen_at: "2026-11-29T08:00:00Z",
        last_seen_at: "2026-11-29T09:00:00Z",
        created_at: "2026-11-29T08:00:00Z",
        updated_at: "2026-11-29T09:00:00Z",
      },
      {
        id: "inbox-nic-2",
        dedupe_key: "host:ip:10.0.20.45",
        item_type: "host",
        status: "pending",
        provider_type: "pure_go_active",
        subnet_id: labSubnet.id,
        subnet_name: labSubnet.name,
        subnet_cidr: labSubnet.cidr,
        ip_address: "10.0.20.45",
        mac_address: "52:54:00:aa:00:01",
        hostname: "pve-01-vlan20.local",
        hostnames: ["pve-01-vlan20.local"],
        port: 3000,
        protocol: "http",
        url: "http://10.0.20.45:3000",
        app_type: "grafana",
        app_name: "Grafana",
        tls_sans: [],
        open_ports: [],
        matched_node_id: existingNode.id,
        matched_node_name: existingNode.name,
        seen_count: 1,
        first_seen_at: "2026-11-29T09:00:00Z",
        last_seen_at: "2026-11-29T09:00:00Z",
        created_at: "2026-11-29T09:00:00Z",
        updated_at: "2026-11-29T09:00:00Z",
      },
      {
        id: "inbox-guest-3",
        dedupe_key: "host:mac:aa:bb:cc:dd:ee:99",
        item_type: "host",
        status: "pending",
        provider_type: "pure_go_active",
        ip_address: "10.0.20.99",
        mac_address: "aa:bb:cc:dd:ee:99",
        hostname: "guest-laptop.local",
        hostnames: ["guest-laptop.local"],
        tls_sans: [],
        open_ports: [],
        seen_count: 1,
        first_seen_at: "2026-11-29T09:00:00Z",
        last_seen_at: "2026-11-29T09:00:00Z",
        created_at: "2026-11-29T09:00:00Z",
        updated_at: "2026-11-29T09:00:00Z",
      },
    ];

    let capturedPromoteBody: Record<string, unknown> | null = null;
    let capturedMergeBody: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/nodes", () =>
        HttpResponse.json({
          items: [existingNode],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/subnets", () =>
        HttpResponse.json({
          items: [labSubnet],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/services", () =>
        HttpResponse.json({
          items: [existingService],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
          app_types: [],
        }),
      ),
      http.get("/api/v1/discovery/inbox/summary", () => HttpResponse.json(computeCounts(items))),
      http.get("/api/v1/discovery/inbox", ({ request }) => {
        const url = new URL(request.url);
        const status = url.searchParams.get("status") ?? "pending";
        const filtered = status === "all" ? items : items.filter((item) => item.status === status);
        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 50,
          total_pages: filtered.length > 0 ? 1 : 0,
          counts: computeCounts(items),
        });
      }),
      http.post("/api/v1/discovery/inbox/:id/promote", async ({ params, request }) => {
        capturedPromoteBody = (await request.json()) as Record<string, unknown>;
        const target = items.find((i) => i.id === params.id);
        if (target) {
          target.status = "promoted";
          target.resolved_node_id = "node-ha-new";
          target.resolved_node_name = "ha-pi.local";
          target.resolved_service_id = "svc-ha-new";
          target.resolved_service_name = "Home Assistant";
        }
        return HttpResponse.json({
          item: target,
          node_id: "node-ha-new",
          ip_allocation_id: "ip-ha-new",
          service_id: "svc-ha-new",
        });
      }),
      http.post("/api/v1/discovery/inbox/:id/merge", async ({ params, request }) => {
        capturedMergeBody = (await request.json()) as Record<string, unknown>;
        const target = items.find((i) => i.id === params.id);
        if (target) {
          target.status = "merged";
          target.resolved_node_id = existingNode.id;
          target.resolved_node_name = existingNode.name;
        }
        return HttpResponse.json({
          item: target,
          node_id: existingNode.id,
          ip_allocation_id: "ip-nic-new",
          service_id: "svc-graf-new",
        });
      }),
      http.post("/api/v1/discovery/inbox/:id/ignore", ({ params }) => {
        const target = items.find((i) => i.id === params.id);
        if (target) {
          target.status = "ignored";
        }
        return HttpResponse.json(target);
      }),
      http.post("/api/v1/discovery/inbox/:id/unignore", ({ params }) => {
        const target = items.find((i) => i.id === params.id);
        if (target) {
          target.status = "pending";
        }
        return HttpResponse.json(target);
      }),
    );

    const user = userEvent.setup();
    render(<App initialPath="/inbox" />);

    // Verify all 3 pending items render and the sidebar badge shows 3 pending items.
    expect(await screen.findByText("10.0.20.30")).toBeInTheDocument();
    expect(screen.getByText("10.0.20.45")).toBeInTheDocument();
    expect(screen.getByText("10.0.20.99")).toBeInTheDocument();
    expect(await screen.findByLabelText("3 pending discovery items")).toHaveTextContent("3");

    // 1. PROMOTE 10.0.20.30 (verify pre-filled hostname, IP, MAC, port, URL, app fingerprint).
    const haRow = screen.getByText("10.0.20.30").closest("tr");
    expect(haRow).not.toBeNull();
    await user.click(within(haRow as HTMLElement).getByRole("button", { name: /^promote$/i }));

    const promoteDialog = await screen.findByRole("dialog", {
      name: /promote discovery finding/i,
    });
    expect(within(promoteDialog).getByLabelText(/node name/i)).toHaveValue("ha-pi.local");
    expect(within(promoteDialog).getByLabelText(/ip address/i)).toHaveValue("10.0.20.30");
    expect(within(promoteDialog).getByLabelText(/mac address/i)).toHaveValue("52:54:00:cc:00:03");
    expect(within(promoteDialog).getByLabelText(/service name/i)).toHaveValue("Home Assistant");
    expect(within(promoteDialog).getByLabelText(/^port$/i)).toHaveValue(8123);
    expect(within(promoteDialog).getByLabelText(/^url$/i)).toHaveValue("http://10.0.20.30:8123");
    expect(within(promoteDialog).getByLabelText(/app fingerprint/i)).toHaveValue("home_assistant");

    await user.click(within(promoteDialog).getByRole("button", { name: /promote to inventory/i }));
    expect(capturedPromoteBody).toMatchObject({
      create_node: true,
      node_name: "ha-pi.local",
      create_ip_allocation: true,
      subnet_id: labSubnet.id,
      create_service: true,
      service_name: "Home Assistant",
      port: 8123,
      app_type: "home_assistant",
    });

    // 2. MERGE 10.0.20.45 into matched existing Node (pve-01).
    const nicRow = (await screen.findByText("10.0.20.45")).closest("tr");
    expect(nicRow).not.toBeNull();
    await user.click(within(nicRow as HTMLElement).getByRole("button", { name: /^merge$/i }));

    const mergeDialog = await screen.findByRole("dialog", { name: /merge into existing asset/i });
    expect(within(mergeDialog).getByLabelText(/target node/i)).toHaveValue(existingNode.id);
    await user.click(within(mergeDialog).getByRole("button", { name: /merge finding/i }));
    expect(capturedMergeBody).toMatchObject({
      target_type: "node",
      target_node_id: existingNode.id,
      attach_ip: true,
      create_service: true,
    });

    // 3. IGNORE guest laptop 10.0.20.99, then view Ignored tab and Restore it back to Pending.
    const guestRow = (await screen.findByText("10.0.20.99")).closest("tr");
    expect(guestRow).not.toBeNull();
    await user.click(within(guestRow as HTMLElement).getByRole("button", { name: /^ignore$/i }));

    expect(await screen.findByText(/discovery inbox is clear/i)).toBeInTheDocument();

    // Switch to Ignored tab and restore the ignored item.
    await user.click(screen.getByRole("tab", { name: /ignored/i }));
    expect(await screen.findByText("10.0.20.99")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /restore/i }));

    // Switch back to Pending tab -> restored item is back!
    await user.click(screen.getByRole("tab", { name: /pending/i }));
    expect(await screen.findByText("10.0.20.99")).toBeInTheDocument();

    // 4. MERGE into existing Service via Merge target selector.
    const restoredRow = screen.getByText("10.0.20.99").closest("tr");
    expect(restoredRow).not.toBeNull();
    await user.click(within(restoredRow as HTMLElement).getByRole("button", { name: /^merge$/i }));
    const mergeSvcDialog = await screen.findByRole("dialog", {
      name: /merge into existing asset/i,
    });
    await user.selectOptions(
      within(mergeSvcDialog).getByLabelText(/merge target type/i),
      "service",
    );
    expect(within(mergeSvcDialog).getByLabelText(/target service/i)).toHaveValue(
      existingService.id,
    );
    await user.click(within(mergeSvcDialog).getByRole("button", { name: /merge finding/i }));
    expect(capturedMergeBody).toMatchObject({
      target_type: "service",
      target_service_id: existingService.id,
    });
  });
});
