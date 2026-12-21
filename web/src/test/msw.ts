import type { components } from "@/lib/api/schema";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

export type HealthResponse = components["schemas"]["Health"];
export type AuthStatusResponse = components["schemas"]["Status"];
export type AuthUser = components["schemas"]["User"];
export type APIToken = components["schemas"]["APIToken"];
export type InventoryTag = components["schemas"]["Tag"];
export type InventoryNode = components["schemas"]["Node"];
export type InventoryNodeDetail = components["schemas"]["NodeDetail"];
export type InventoryNodeTreeItem = components["schemas"]["NodeTreeItem"];
export type InventorySubnet = components["schemas"]["Subnet"];
export type InventoryIPAllocation = components["schemas"]["IPAllocation"];
export type NodeIPAllocation = components["schemas"]["NodeIPAllocation"];
export type InventoryService = components["schemas"]["HostedService"];
export type NodeService = components["schemas"]["NodeService"];
export type InventoryDNSZone = components["schemas"]["DNSZone"];
export type InventoryDNSRecord = components["schemas"]["DNSRecord"];
export type LinkedDNSRecord = components["schemas"]["LinkedDNSRecord"];
export type InventoryProxyRoute = components["schemas"]["ReverseProxyRoute"];
export type LinkedProxyRoute = components["schemas"]["LinkedProxyRoute"];
export type GlobalSearchResult = components["schemas"]["GlobalSearchResult"];
export type AutomationProvider = components["schemas"]["ProviderDescriptor"];
export type AutomationProvidersResponse = components["schemas"]["ProvidersResponse"];
export type AutomationTarget = components["schemas"]["Target"];
export type ConnectionTestResult = components["schemas"]["ConnectionTestResult"];
export type AutomationPlan = components["schemas"]["Plan"];
export type PlanResult = components["schemas"]["PlanResult"];
export type ResourceChange = components["schemas"]["ResourceChange"];
export type JobRun = components["schemas"]["JobRun"];
export type JobLogEntry = components["schemas"]["JobLogEntry"];
export type JobRunDetail = components["schemas"]["JobRunDetail"];
export type ActiveJobsSummary = components["schemas"]["ActiveJobsSummary"];
export type Webhook = components["schemas"]["Webhook"];
export type WebhookDelivery = components["schemas"]["WebhookDelivery"];
export type DashboardSummary = components["schemas"]["DashboardSummary"];

export const defaultAutomationProvidersResponse: AutomationProvidersResponse = {
  vault_configured: true,
  providers: [
    {
      type: "caddy",
      display_name: "Caddy Reverse Proxy",
      category: "reverse_proxy",
      description:
        "Render deterministic Caddyfile route snippets and deliver them via Caddy Admin API, local mounted file, or SSH/SFTP.",
      supports_auto_sync: true,
      delivery_modes: [
        { value: "admin_api", label: "Caddy Admin API" },
        { value: "local_file", label: "Local Mounted File" },
        { value: "ssh_sftp", label: "SSH / SFTP" },
      ],
      config_fields: [
        {
          key: "delivery_mode",
          label: "Delivery Adapter",
          type: "select",
          required: true,
          default_value: "admin_api",
          options: [
            { value: "admin_api", label: "Caddy Admin API" },
            { value: "local_file", label: "Local Mounted File" },
            { value: "ssh_sftp", label: "SSH / SFTP" },
          ],
        },
        {
          key: "admin_url",
          label: "Admin API URL",
          type: "url",
          required: true,
          placeholder: "http://10.0.10.3:2019",
          delivery_mode: "admin_api",
        },
        {
          key: "insecure_skip_verify",
          label: "Skip TLS Verification",
          type: "boolean",
          required: false,
          default_value: "false",
          delivery_mode: "admin_api",
        },
        {
          key: "custom_import_path",
          label: "Custom Directives Import Path (optional)",
          type: "string",
          required: false,
          placeholder: "/etc/caddy/custom.caddy",
          delivery_mode: "admin_api",
        },
        {
          key: "file_path",
          label: "Snippet File Path",
          type: "string",
          required: true,
          placeholder: "/etc/caddy/conf.d/homa.caddy",
          delivery_mode: "local_file",
        },
        {
          key: "reload_command",
          label: "Reload Command (optional)",
          type: "string",
          required: false,
          placeholder: "caddy reload --config /etc/caddy/Caddyfile",
          delivery_mode: "local_file",
        },
        {
          key: "reload_url",
          label: "Reload Endpoint URL (optional)",
          type: "url",
          required: false,
          placeholder: "http://127.0.0.1:8081/reload",
          delivery_mode: "local_file",
        },
        {
          key: "ssh_host",
          label: "SSH Host",
          type: "string",
          required: true,
          placeholder: "10.0.10.3",
          delivery_mode: "ssh_sftp",
        },
        {
          key: "ssh_port",
          label: "SSH Port",
          type: "number",
          required: false,
          default_value: "22",
          delivery_mode: "ssh_sftp",
        },
        {
          key: "ssh_user",
          label: "SSH Username",
          type: "string",
          required: true,
          placeholder: "caddy",
          delivery_mode: "ssh_sftp",
        },
        {
          key: "remote_file_path",
          label: "Remote Snippet Path",
          type: "string",
          required: true,
          placeholder: "/etc/caddy/conf.d/homa.caddy",
          delivery_mode: "ssh_sftp",
        },
        {
          key: "timeout_seconds",
          label: "Connection Timeout (seconds)",
          type: "number",
          required: false,
          default_value: "10",
        },
      ],
      secret_fields: [
        {
          key: "admin_api_token",
          label: "Admin API Token (optional)",
          multiline: false,
          required: false,
          delivery_mode: "admin_api",
        },
        {
          key: "ssh_private_key",
          label: "SSH Private Key",
          multiline: true,
          required: true,
          delivery_mode: "ssh_sftp",
        },
        {
          key: "ssh_passphrase",
          label: "SSH Key Passphrase (optional)",
          multiline: false,
          required: false,
          delivery_mode: "ssh_sftp",
        },
      ],
    },
    {
      type: "miniprox",
      display_name: "miniprox Reverse Proxy",
      category: "reverse_proxy",
      description:
        "Manage reverse-proxy routes via miniprox's Control-Plane HTTP API while preserving unmanaged routes.",
      supports_auto_sync: true,
      config_fields: [
        {
          key: "base_url",
          label: "Control-Plane Base URL",
          type: "url",
          required: true,
          placeholder: "http://10.0.10.4:8080",
        },
        {
          key: "insecure_skip_verify",
          label: "Skip TLS Verification",
          type: "boolean",
          required: false,
          default_value: "false",
        },
        {
          key: "timeout_seconds",
          label: "Request Timeout (seconds)",
          type: "number",
          required: false,
          default_value: "10",
        },
      ],
      secret_fields: [
        {
          key: "api_token",
          label: "API Token",
          multiline: false,
          required: true,
          placeholder: "Enter miniprox Bearer API token",
        },
      ],
    },
    {
      type: "technitium_dns",
      display_name: "Technitium DNS",
      category: "dns",
      description:
        "Manage authoritative DNS records via Technitium DNS Server's HTTP REST API while preserving unmanaged entries.",
      supports_auto_sync: true,
      config_fields: [
        {
          key: "base_url",
          label: "Server Base URL",
          type: "url",
          required: true,
          placeholder: "http://10.0.10.2:5380",
        },
        {
          key: "insecure_skip_verify",
          label: "Skip TLS Verification",
          type: "boolean",
          required: false,
          default_value: "false",
        },
        {
          key: "timeout_seconds",
          label: "Request Timeout (seconds)",
          type: "number",
          required: false,
          default_value: "10",
        },
      ],
      secret_fields: [
        {
          key: "api_token",
          label: "API Token",
          multiline: false,
          required: true,
          placeholder: "Enter Technitium API token",
        },
      ],
    },
  ],
};

export const defaultUser: AuthUser = {
  id: "user-1",
  email: "admin@homelab.local",
  display_name: "Lab Operator",
  role: "admin",
  auth_source: "local",
  created_at: "2026-11-26T17:00:00Z",
};

export const defaultAuthStatusResponse: AuthStatusResponse = {
  initialized: true,
  authenticated: true,
  auth_method: "session",
  user: defaultUser,
  oidc: {
    enabled: false,
    display_name: "SSO",
  },
};

export const defaultAuthSettingsResponse: components["schemas"]["Settings"] = {
  vault_configured: true,
  oidc: {
    enabled: false,
    display_name: "SSO",
    issuer_url: "",
    client_id: "",
    client_secret_configured: false,
    scopes: "openid profile email",
    auto_provision: true,
    default_role: "user",
  },
  forward_auth: {
    enabled: false,
    user_header: "Remote-User",
    email_header: "Remote-Email",
    name_header: "Remote-Name",
    trusted_proxy_cidrs: [],
    auto_provision: true,
    default_role: "user",
  },
};

export const defaultHealthResponse: HealthResponse = {
  status: "ok",
  version: "0.1.0-test",
  timestamp: "2026-11-26T17:00:00Z",
  database: {
    status: "ok",
    driver: "sqlite",
    journal_mode: "wal",
    schema_version: 1,
  },
};

export const handlers = [
  http.get("/api/v1/auth/status", () => {
    return HttpResponse.json(defaultAuthStatusResponse);
  }),
  http.get("/api/v1/system/health", () => {
    return HttpResponse.json(defaultHealthResponse);
  }),
  http.get("/api/v1/auth/tokens", () => {
    return HttpResponse.json({ tokens: [] });
  }),
  http.get("/api/v1/auth/settings", () => {
    return HttpResponse.json(defaultAuthSettingsResponse);
  }),
  http.get("/api/v1/tags", () => {
    return HttpResponse.json({ tags: [] });
  }),
  http.get("/api/v1/nodes", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/nodes/tree", () => {
    return HttpResponse.json({ roots: [] });
  }),
  http.get("/api/v1/subnets", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/ip-allocations", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/services", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
      app_types: [],
    });
  }),
  http.get("/api/v1/dns/zones", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/dns/records", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/proxy-routes", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/automation/providers", () => {
    return HttpResponse.json(defaultAutomationProvidersResponse);
  }),
  http.get("/api/v1/automation/targets", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/automation/targets/:id/plans", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/jobs", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
      job_types: [],
    });
  }),
  http.get("/api/v1/jobs/active", () => {
    return HttpResponse.json({
      running: 0,
      queued: 0,
      active_runs: [],
    });
  }),
  http.get("/api/v1/jobs/schedules", () => {
    return HttpResponse.json({ schedules: [] });
  }),
  http.get("/api/v1/discovery/providers", () => {
    return HttpResponse.json({
      providers: [
        {
          type: "pure_go_active",
          display_name: "Pure-Go Active Scanner",
          description:
            "Zero-binary active network scanner with ARP/ICMP host discovery and automatic TCP connect fallback.",
          capabilities: [
            "host_discovery",
            "arp_icmp_with_tcp_fallback",
            "port_scan",
            "reverse_dns",
            "mdns",
            "tls_san_inspection",
            "http_app_fingerprinting",
          ],
          default_ports: [22, 80, 443, 2019, 3000, 5380, 8006, 8096, 8123, 9000],
          default_concurrency: 64,
          default_timeout_ms: 1500,
          port_presets: [
            {
              id: "homelab_default",
              label: "Homelab Default",
              description: "Common homelab infrastructure and web application ports.",
              ports: [22, 80, 443, 2019, 3000, 5380, 8006, 8096, 8123, 9000],
            },
            {
              id: "web_apps",
              label: "Web & Reverse Proxies",
              description: "HTTP/HTTPS and homelab web UIs.",
              ports: [80, 443, 3000, 8006, 8096, 8123],
            },
          ],
        },
      ],
    });
  }),
  http.get("/api/v1/discovery/profiles", () => {
    return HttpResponse.json({ profiles: [] });
  }),
  http.get("/api/v1/discovery/runs", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/discovery/inbox/summary", () => {
    return HttpResponse.json({
      pending: 0,
      ignored: 0,
      promoted: 0,
      merged: 0,
      total: 0,
    });
  }),
  http.get("/api/v1/discovery/inbox", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
      counts: {
        pending: 0,
        ignored: 0,
        promoted: 0,
        merged: 0,
        total: 0,
      },
    });
  }),
  http.get("/api/v1/webhooks", () => {
    return HttpResponse.json({
      vault_configured: true,
      webhooks: [],
    });
  }),
  http.get("/api/v1/dashboard/summary", () => {
    return HttpResponse.json({
      generated_at: "2026-11-29T10:00:00Z",
      nodes: { total: 0, online: 0, offline: 0, unknown: 0 },
      services: { total: 0, online: 0, offline: 0, unknown: 0 },
      checks: {
        total: 0,
        healthy: 0,
        unhealthy: 0,
        paused: 0,
        unknown: 0,
        unhealthy_checks: [],
      },
      subnets: [],
      discovery: { pending_count: 0, ignored_count: 0, promoted_count: 0, merged_count: 0 },
      automation: {
        total_targets: 0,
        in_sync_count: 0,
        drift_count: 0,
        error_count: 0,
        never_synced_count: 0,
        targets: [],
      },
      recent_jobs: [],
      active_jobs: { running: 0, queued: 0, active_runs: [] },
    });
  }),
  http.get("/api/v1/search", ({ request }) => {
    const url = new URL(request.url);
    return HttpResponse.json({
      query: url.searchParams.get("q") ?? "",
      total: 0,
      nodes: [],
      subnets: [],
      ip_allocations: [],
      services: [],
      dns_zones: [],
      dns_records: [],
      proxy_routes: [],
      tags: [],
      pages: [],
    });
  }),
  http.get("/api/v1/wiki/pages/tree", () => {
    return HttpResponse.json({ roots: [] });
  }),
  http.get("/api/v1/wiki/pages/recent", () => {
    return HttpResponse.json({ pages: [] });
  }),
  http.get("/api/v1/wiki/pages/by-path", () => {
    return HttpResponse.json(
      { status: 404, title: "Not Found", detail: "wiki page not found" },
      { status: 404 },
    );
  }),
  http.get("/api/v1/wiki/pages/search", ({ request }) => {
    const url = new URL(request.url);
    return HttpResponse.json({
      query: url.searchParams.get("q") ?? "",
      results: [],
    });
  }),
  http.get("/api/v1/wiki/pages/:id/backlinks", () => {
    return HttpResponse.json({ pages: [] });
  }),
  http.get("/api/v1/wiki/backlinks/:targetType/:targetId", () => {
    return HttpResponse.json({ pages: [] });
  }),
  http.get("/api/v1/wiki/mentions/autocomplete", ({ request }) => {
    const url = new URL(request.url);
    return HttpResponse.json({
      query: url.searchParams.get("q") ?? "",
      results: [],
    });
  }),
  http.get("/api/v1/checks", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      vault_configured: true,
    });
  }),
  http.get("/api/v1/checks/suggestions", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
    });
  }),
  http.post("/api/v1/checks/suggestions/ignore", () => {
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete("/api/v1/checks/suggestions/ignore", () => {
    return new HttpResponse(null, { status: 204 });
  }),
  http.get("/api/v1/checks/retention", () => {
    return HttpResponse.json({
      raw_retention_hours: 48,
      rollup_retention_days: 90,
      rollups_enabled: true,
    });
  }),
  http.get("/api/v1/checks/:id/metrics", ({ params, request }) => {
    const url = new URL(request.url);
    const win = url.searchParams.get("window") ?? "24h";
    return HttpResponse.json({
      check_id: String(params.id),
      window: win,
      uptime_24h: {
        window: "24h",
        total_count: 0,
        passed_count: 0,
        failed_count: 0,
        gap_seconds: 0,
      },
      uptime_7d: { window: "7d", total_count: 0, passed_count: 0, failed_count: 0, gap_seconds: 0 },
      uptime_30d: {
        window: "30d",
        total_count: 0,
        passed_count: 0,
        failed_count: 0,
        gap_seconds: 0,
      },
      latency_points: [],
    });
  }),
  http.get("/api/v1/entities/:entityType/:entityId/health", ({ params }) => {
    return HttpResponse.json({
      entity_type: String(params.entityType),
      entity_id: String(params.entityId),
      health: "unknown",
      total_checks: 0,
      enabled_checks: 0,
      healthy_checks: 0,
      unhealthy_checks: 0,
      unknown_checks: 0,
      paused_checks: 0,
      checks: [],
      suggestions: [],
    });
  }),
];

export const server = setupServer(...handlers);
