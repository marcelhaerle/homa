import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import {
  type GlobalSearchResult,
  type InventoryDNSRecord,
  type InventoryDNSZone,
  type InventoryIPAllocation,
  type InventoryProxyRoute,
  type InventoryService,
  type InventoryTag,
  server,
} from "./msw";

const coreTag: InventoryTag = {
  id: "tag-core",
  name: "core-edge",
  slug: "core-edge",
  color: "#4c8fd6",
  created_at: "2026-11-27T18:00:00Z",
  updated_at: "2026-11-27T18:00:00Z",
};

const sampleAllocations: InventoryIPAllocation[] = [
  {
    id: "ip-v4",
    subnet_id: "sub-mgmt",
    subnet_name: "Management LAN",
    subnet_cidr: "10.0.10.0/24",
    subnet_vlan_id: 10,
    address: "10.0.10.99",
    mac_address: "aa:bb:cc:dd:ee:10",
    allocation_type: "static",
    status: "active",
    node_id: "node-pve",
    node_name: "pve-01",
    in_dhcp_range: false,
    notes: "Primary hypervisor IP",
    dns_record_count: 1,
    impacted_dns_count: 1,
    created_at: "2026-11-27T18:00:00Z",
    updated_at: "2026-11-27T18:00:00Z",
  },
  {
    id: "ip-v6",
    subnet_id: "sub-v6",
    subnet_name: "Servers IPv6",
    subnet_cidr: "fd00:10::/64",
    subnet_vlan_id: 10,
    address: "fd00:10::10",
    allocation_type: "static",
    status: "active",
    node_id: "node-pve",
    node_name: "pve-01",
    in_dhcp_range: false,
    notes: "",
    created_at: "2026-11-27T18:00:00Z",
    updated_at: "2026-11-27T18:00:00Z",
  },
];

const sampleService: InventoryService = {
  id: "svc-grafana",
  name: "Grafana",
  node_id: "node-pve",
  node_name: "pve-01",
  ip_allocation_id: "ip-v4",
  ip_address: "10.0.10.99",
  subnet_id: "sub-mgmt",
  subnet_name: "Management LAN",
  port: 3000,
  protocol: "http",
  url: "https://grafana.homelab.local",
  app_type: "grafana",
  status: "active",
  tags: [coreTag],
  notes: "Metrics dashboard",
  dns_records: [
    {
      id: "rec-1",
      zone_id: "zone-1",
      zone_name: "homelab.local",
      record_type: "A",
      name: "grafana",
      fqdn: "grafana.homelab.local",
      resolved_value: "10.0.10.99",
      last_resolved_value: "10.0.10.10",
      ip_changed: true,
      resolution_warning: 'Service "Grafana" IP changed from 10.0.10.10 to 10.0.10.99',
      link_source: "service",
      managed: true,
    },
  ],
  proxy_routes: [
    {
      id: "route-1",
      hostname: "grafana.homelab.local",
      resolved_upstream: "http://10.0.10.99:3000",
      target_id: "caddy-internal",
      tls_mode: "internal",
      enabled: true,
      service_id: "svc-grafana",
      service_name: "Grafana",
    },
  ],
  created_at: "2026-11-27T18:00:00Z",
  updated_at: "2026-11-27T18:00:00Z",
};

const sampleZone: InventoryDNSZone = {
  id: "zone-1",
  name: "homelab.local",
  default_ttl: 300,
  target_id: "technitium-primary",
  record_count: 1,
  impacted_record_count: 1,
  tags: [coreTag],
  notes: "Internal homelab zone.",
  created_at: "2026-11-27T18:00:00Z",
  updated_at: "2026-11-27T18:00:00Z",
};

const sampleImpactedRecord: InventoryDNSRecord = {
  id: "rec-1",
  zone_id: "zone-1",
  zone_name: "homelab.local",
  record_type: "A",
  name: "grafana",
  fqdn: "grafana.homelab.local",
  resolved_value: "10.0.10.99",
  last_resolved_value: "10.0.10.10",
  ip_changed: true,
  resolution_warning: 'Service "Grafana" IP changed from 10.0.10.10 to 10.0.10.99',
  service_id: "svc-grafana",
  service_name: "Grafana",
  ip_address: "10.0.10.99",
  effective_ttl: 300,
  managed: true,
  notes: "Dashboard DNS",
  created_at: "2026-11-27T18:00:00Z",
  updated_at: "2026-11-27T18:00:00Z",
};

const sampleProxyRoute: InventoryProxyRoute = {
  id: "route-1",
  hostname: "grafana.homelab.local",
  service_id: "svc-grafana",
  service_name: "Grafana",
  service_node_id: "node-pve",
  service_node_name: "pve-01",
  service_ip_address: "10.0.10.99",
  service_port: 3000,
  service_protocol: "http",
  resolved_upstream: "http://10.0.10.99:3000",
  target_id: "caddy-internal",
  tls_mode: "internal",
  custom_directives: "encode zstd gzip",
  enabled: true,
  tags: [coreTag],
  notes: "Internal metrics ingress",
  created_at: "2026-11-27T18:00:00Z",
  updated_at: "2026-11-27T18:00:00Z",
};

describe("Homa DNS Zones/Records & Reverse Proxy Routes UI", () => {
  it("creates an IP-linked DNS record and acknowledges an IP-changed record on Zone detail", async () => {
    const user = userEvent.setup();
    let records: InventoryDNSRecord[] = [sampleImpactedRecord];
    let createdPayload: Record<string, unknown> | null = null;
    let acknowledged = false;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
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
          items: [sampleService],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
          app_types: ["grafana"],
        }),
      ),
      http.get("/api/v1/dns/zones/:id", () =>
        HttpResponse.json({
          ...sampleZone,
          record_count: records.length,
          impacted_record_count: records.filter((r) => r.ip_changed).length,
        }),
      ),
      http.get("/api/v1/dns/records", () =>
        HttpResponse.json({
          items: records,
          total: records.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.post("/api/v1/dns/records", async ({ request }) => {
        createdPayload = (await request.json()) as Record<string, unknown>;
        const next: InventoryDNSRecord = {
          id: "rec-2",
          zone_id: "zone-1",
          zone_name: "homelab.local",
          record_type: String(createdPayload.record_type),
          name: String(createdPayload.name),
          fqdn: `${String(createdPayload.name)}.homelab.local`,
          ip_allocation_id: String(createdPayload.ip_allocation_id),
          ip_address: "10.0.10.99",
          resolved_value: "10.0.10.99",
          last_resolved_value: "10.0.10.99",
          ip_changed: false,
          effective_ttl: 300,
          managed: Boolean(createdPayload.managed ?? true),
          notes: String(createdPayload.notes ?? ""),
          created_at: "2026-11-27T18:10:00Z",
          updated_at: "2026-11-27T18:10:00Z",
        };
        records = [...records, next];
        return HttpResponse.json(next, { status: 201 });
      }),
      http.post("/api/v1/dns/records/:id/acknowledge", ({ params }) => {
        acknowledged = true;
        records = records.map((r) =>
          r.id === params.id
            ? {
                ...r,
                ip_changed: false,
                last_resolved_value: r.resolved_value,
                resolution_warning: undefined,
              }
            : r,
        );
        return HttpResponse.json(records.find((r) => r.id === params.id));
      }),
    );

    render(<App initialPath="/dns/zone-1" />);

    expect(await screen.findByRole("heading", { name: "homelab.local" })).toBeInTheDocument();
    expect(await screen.findByText("10.0.10.10")).toBeInTheDocument();
    expect(screen.getByText("10.0.10.99")).toBeInTheDocument();

    // Acknowledge the IP change on grafana.homelab.local.
    await user.click(screen.getByRole("button", { name: /acknowledge ip change for grafana/i }));
    await waitFor(() => {
      expect(acknowledged).toBe(true);
    });

    // Open Add Record drawer and create a new IP-linked A record (IPv6 should be filtered out).
    await user.click(screen.getByRole("button", { name: /add record/i }));
    const drawer = await screen.findByRole("dialog", { name: /new dns record/i });

    await user.type(within(drawer).getByLabelText(/record name/i), "pve-01");
    await user.click(within(drawer).getByRole("button", { name: /^link ip$/i }));

    const ipSelect = within(drawer).getByLabelText(/linked ip allocation/i);
    await waitFor(() => {
      expect(within(ipSelect).getByRole("option", { name: /10\.0\.10\.99/ })).toBeInTheDocument();
    });
    expect(within(ipSelect).queryByRole("option", { name: /fd00:10::10/ })).not.toBeInTheDocument();

    await user.selectOptions(ipSelect, "ip-v4");
    await user.click(within(drawer).getByRole("button", { name: /create record/i }));

    await waitFor(() => {
      expect(createdPayload).toEqual({
        zone_id: "zone-1",
        record_type: "A",
        name: "pve-01",
        ip_allocation_id: "ip-v4",
        managed: true,
        notes: "",
      });
    });

    expect(await screen.findByText("pve-01")).toBeInTheDocument();
  });

  it("manages Reverse Proxy Routes (create with Caddy snippet, filter, and toggle enabled)", async () => {
    const user = userEvent.setup();
    let routes: InventoryProxyRoute[] = [sampleProxyRoute];
    let createdPayload: Record<string, unknown> | null = null;
    let toggledEnabled: boolean | null = null;

    server.use(
      http.get("/api/v1/tags", () => HttpResponse.json({ tags: [coreTag] })),
      http.get("/api/v1/services", () =>
        HttpResponse.json({
          items: [sampleService],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
          app_types: ["grafana"],
        }),
      ),
      http.get("/api/v1/proxy-routes", ({ request }) => {
        const url = new URL(request.url);
        const tls = url.searchParams.get("tls_mode");
        const filtered = tls ? routes.filter((r) => r.tls_mode === tls) : routes;
        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 25,
          total_pages: filtered.length > 0 ? 1 : 0,
        });
      }),
      http.post("/api/v1/proxy-routes", async ({ request }) => {
        createdPayload = (await request.json()) as Record<string, unknown>;
        const next: InventoryProxyRoute = {
          id: "route-2",
          hostname: String(createdPayload.hostname),
          upstream_url: String(createdPayload.upstream_url ?? ""),
          resolved_upstream: String(createdPayload.upstream_url ?? ""),
          target_id: createdPayload.target_id ? String(createdPayload.target_id) : undefined,
          tls_mode: String(createdPayload.tls_mode ?? "auto"),
          custom_directives: String(createdPayload.custom_directives ?? ""),
          enabled: Boolean(createdPayload.enabled ?? true),
          tags: [coreTag],
          notes: String(createdPayload.notes ?? ""),
          created_at: "2026-11-27T18:15:00Z",
          updated_at: "2026-11-27T18:15:00Z",
        };
        routes = [...routes, next];
        return HttpResponse.json(next, { status: 201 });
      }),
      http.patch("/api/v1/proxy-routes/:id", async ({ params, request }) => {
        const patch = (await request.json()) as { enabled?: boolean };
        toggledEnabled = patch.enabled ?? null;
        routes = routes.map((r) =>
          r.id === params.id ? { ...r, enabled: patch.enabled ?? r.enabled } : r,
        );
        return HttpResponse.json(routes.find((r) => r.id === params.id));
      }),
    );

    render(<App initialPath="/proxy-routes" />);

    expect(await screen.findByText("grafana.homelab.local")).toBeInTheDocument();
    expect(screen.getByText("http://10.0.10.99:3000")).toBeInTheDocument();

    // Toggle enabled switch inline.
    await user.click(screen.getByRole("switch", { name: /toggle grafana\.homelab\.local/i }));
    await waitFor(() => {
      expect(toggledEnabled).toBe(false);
    });

    // Create a new Reverse Proxy Route with explicit upstream URL and custom Caddy directives.
    await user.click(screen.getByRole("button", { name: /new route/i }));
    const drawer = await screen.findByRole("dialog", { name: /new reverse proxy route/i });

    await user.type(within(drawer).getByLabelText(/hostname/i), "status.homelab.local");
    await user.click(within(drawer).getByRole("button", { name: /explicit url/i }));
    await user.type(within(drawer).getByLabelText(/upstream url/i), "http://10.0.10.50:3001");
    await user.type(within(drawer).getByLabelText(/proxy target/i), "caddy-public");
    await user.selectOptions(within(drawer).getByLabelText(/tls mode/i), "custom");
    await user.type(
      within(drawer).getByLabelText(/custom caddy directives/i),
      "tls /certs/lab.crt /certs/lab.key",
    );
    await user.click(within(drawer).getByLabelText(/^core-edge$/i));
    await user.click(within(drawer).getByRole("button", { name: /create route/i }));

    await waitFor(() => {
      expect(createdPayload).toEqual({
        hostname: "status.homelab.local",
        upstream_url: "http://10.0.10.50:3001",
        target_id: "caddy-public",
        tls_mode: "custom",
        custom_directives: "tls /certs/lab.crt /certs/lab.key",
        enabled: true,
        tag_ids: ["tag-core"],
        notes: "",
      });
    });

    expect(await screen.findByText("status.homelab.local")).toBeInTheDocument();

    // Filter by TLS mode = custom.
    await user.selectOptions(screen.getByLabelText(/filter by tls mode/i), "custom");
    await waitFor(() => {
      expect(screen.queryByText("grafana.homelab.local")).not.toBeInTheDocument();
    });
    expect(screen.getByText("status.homelab.local")).toBeInTheDocument();
  });

  it("displays linked DNS records and proxy routes on Service & IP detail pages and Global Search", async () => {
    const user = userEvent.setup();

    const ipDetail: InventoryIPAllocation = {
      ...sampleAllocations[0],
      services: [
        {
          id: "svc-grafana",
          name: "Grafana",
          node_id: "node-pve",
          node_name: "pve-01",
          port: 3000,
          protocol: "http",
          status: "active",
        },
      ],
      dns_records: sampleService.dns_records,
      proxy_routes: sampleService.proxy_routes,
    };

    const searchResult: GlobalSearchResult = {
      query: "grafana",
      total: 3,
      nodes: [],
      subnets: [],
      ip_allocations: [],
      services: [],
      dns_zones: [
        {
          id: "zone-1",
          name: "homelab.local",
          default_ttl: 300,
          target_id: "technitium-primary",
          record_count: 1,
          impacted_record_count: 1,
        },
      ],
      dns_records: [
        {
          id: "rec-1",
          zone_id: "zone-1",
          zone_name: "homelab.local",
          record_type: "A",
          name: "grafana",
          fqdn: "grafana.homelab.local",
          resolved_value: "10.0.10.99",
          ip_changed: true,
          managed: true,
        },
      ],
      proxy_routes: [
        {
          id: "route-1",
          hostname: "grafana.homelab.local",
          resolved_upstream: "http://10.0.10.99:3000",
          service_id: "svc-grafana",
          service_name: "Grafana",
          target_id: "caddy-internal",
          tls_mode: "internal",
          enabled: true,
        },
      ],
      tags: [],
    };

    server.use(
      http.get("/api/v1/services/:id", () => HttpResponse.json(sampleService)),
      http.get("/api/v1/ip-allocations/:id", () => HttpResponse.json(ipDetail)),
      http.get("/api/v1/dns/zones", () =>
        HttpResponse.json({
          items: [sampleZone],
          total: 1,
          page: 1,
          page_size: 100,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/search", () => HttpResponse.json(searchResult)),
      http.get("/api/v1/proxy-routes", () =>
        HttpResponse.json({
          items: [sampleProxyRoute],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
    );

    render(<App initialPath="/services/svc-grafana" />);

    // Service detail visibly links both DNS records (with IP-changed diff) and Reverse Proxy Routes.
    expect(await screen.findByRole("heading", { name: "Grafana" })).toBeInTheDocument();
    expect(screen.getByText(/linked dns records \(1\)/i)).toBeInTheDocument();
    expect(screen.getByText(/reverse proxy routes \(1\)/i)).toBeInTheDocument();
    expect(screen.getAllByText("grafana.homelab.local").length).toBeGreaterThanOrEqual(2);

    // Click the Service endpoint IP link to navigate to the IP Allocation detail page.
    await user.click(screen.getByRole("link", { name: "10.0.10.99:3000" }));
    expect(await screen.findByRole("heading", { name: "10.0.10.99" })).toBeInTheDocument();
    expect(
      screen.getByText(/1 linked dns record impacted by an ip address change/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/bound services \(1\)/i)).toBeInTheDocument();
    expect(screen.getByText(/reverse proxy routes \(1\)/i)).toBeInTheDocument();

    // Global Search surfaces DNS Zones, DNS Records, and Proxy Routes and navigates cleanly.
    await user.click(screen.getByRole("button", { name: /search inventory/i }));
    const palette = await screen.findByRole("dialog", { name: /global search/i });
    await user.type(
      within(palette).getByRole("searchbox", { name: /search inventory/i }),
      "grafana",
    );

    expect(await within(palette).findByText("DNS Zones")).toBeInTheDocument();
    expect(within(palette).getByText("DNS Records")).toBeInTheDocument();
    expect(within(palette).getByText("Proxy Routes")).toBeInTheDocument();

    await user.click(
      within(palette).getByRole("button", { name: /grafana\.homelab\.local.*internal/i }),
    );
    expect(
      await screen.findByRole("heading", { name: "Reverse Proxy Routes" }),
    ).toBeInTheDocument();
  });
});
