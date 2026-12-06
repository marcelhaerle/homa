import { App } from "@/App";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";
import { type DashboardSummary, type Webhook, type WebhookDelivery, server } from "./msw";

class MockEventSource {
  static instances: MockEventSource[] = [];
  readonly url: string;
  closed = false;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  private listeners = new Map<string, Set<(ev: MessageEvent) => void>>();

  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: (ev: MessageEvent) => void) {
    const existing = this.listeners.get(type) ?? new Set();
    existing.add(listener);
    this.listeners.set(type, existing);
  }

  removeEventListener(type: string, listener: (ev: MessageEvent) => void) {
    this.listeners.get(type)?.delete(listener);
  }

  emit(type: string, payload: unknown) {
    const ev = new MessageEvent(type, { data: JSON.stringify(payload) });
    for (const listener of this.listeners.get(type) ?? []) {
      listener(ev);
    }
  }

  close() {
    this.closed = true;
  }
}

const originalEventSource = globalThis.EventSource;

afterEach(() => {
  MockEventSource.instances = [];
  if (originalEventSource) {
    globalThis.EventSource = originalEventSource;
  } else {
    // @ts-expect-error restore test global
    globalThis.EventSource = undefined;
  }
});

describe("Outgoing Webhooks Settings UI", () => {
  it("creates, edits, toggles enabled, test-fires, inspects delivery history, and deletes a webhook", async () => {
    const user = userEvent.setup();
    let webhooksList: Webhook[] = [];
    let deliveries: WebhookDelivery[] = [];
    let lastCreatePayload: Record<string, unknown> | null = null;
    let lastPatchPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/webhooks", () => {
        return HttpResponse.json({
          vault_configured: true,
          webhooks: webhooksList,
        });
      }),
      http.post("/api/v1/webhooks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastCreatePayload = body;
        const created: Webhook = {
          id: "wh-1",
          name: String(body.name),
          url: String(body.url),
          payload_format: String(body.payload_format ?? "generic_json"),
          events: (body.events as string[]) ?? [],
          auth_header_name: body.auth_header_name ? String(body.auth_header_name) : "",
          secret_configured: Boolean(body.secret),
          secret_masked: body.secret ? "••••••••" : "",
          enabled: body.enabled !== false,
          timeout_seconds: Number(body.timeout_seconds ?? 10),
          max_retries: Number(body.max_retries ?? 3),
          last_delivery_status: "never",
          created_at: "2026-11-29T10:00:00Z",
          updated_at: "2026-11-29T10:00:00Z",
        };
        webhooksList = [...webhooksList, created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch("/api/v1/webhooks/:id", async ({ params, request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastPatchPayload = body;
        webhooksList = webhooksList.map((item) =>
          item.id === String(params.id)
            ? {
                ...item,
                name: body.name !== undefined ? String(body.name) : item.name,
                enabled: body.enabled !== undefined ? Boolean(body.enabled) : item.enabled,
                payload_format:
                  body.payload_format !== undefined
                    ? String(body.payload_format)
                    : item.payload_format,
              }
            : item,
        );
        const updated = webhooksList.find((item) => item.id === String(params.id));
        return HttpResponse.json(updated);
      }),
      http.post("/api/v1/webhooks/:id/test", ({ params }) => {
        const delivery: WebhookDelivery = {
          id: "del-1",
          webhook_id: String(params.id),
          webhook_name: "Homelab ntfy",
          event_type: "webhook.test",
          payload_format: "ntfy",
          status: "succeeded",
          attempts: 1,
          http_status: 200,
          response_body: '{"id":"msg-1"}',
          duration_ms: 42,
          is_test: true,
          triggered_at: "2026-11-29T10:05:00Z",
          completed_at: "2026-11-29T10:05:00Z",
          created_at: "2026-11-29T10:05:00Z",
        };
        deliveries = [delivery, ...deliveries];
        webhooksList = webhooksList.map((item) =>
          item.id === String(params.id)
            ? {
                ...item,
                last_delivery_status: "succeeded",
                last_delivery_at: delivery.completed_at,
              }
            : item,
        );
        return HttpResponse.json(delivery);
      }),
      http.get("/api/v1/webhooks/:id/deliveries", () => {
        return HttpResponse.json({
          items: deliveries,
          total: deliveries.length,
          page: 1,
          page_size: 25,
          total_pages: deliveries.length > 0 ? 1 : 0,
        });
      }),
      http.delete("/api/v1/webhooks/:id", ({ params }) => {
        webhooksList = webhooksList.filter((item) => item.id !== String(params.id));
        return new HttpResponse(null, { status: 204 });
      }),
    );

    render(<App initialPath="/settings" />);

    // Switch to Outgoing Webhooks tab.
    await user.click(await screen.findByRole("tab", { name: /outgoing webhooks/i }));
    expect(await screen.findByText(/no outgoing webhooks configured yet/i)).toBeInTheDocument();

    // Open Add Webhook drawer and submit an ntfy webhook with encrypted secret.
    const addButtons = screen.getAllByRole("button", { name: /add webhook/i });
    await user.click(addButtons[0]);

    const drawer = await screen.findByRole("dialog", { name: /add outgoing webhook/i });
    await user.type(within(drawer).getByLabelText(/webhook name/i), "Homelab ntfy");
    await user.type(
      within(drawer).getByLabelText(/endpoint url/i),
      "https://ntfy.homelab.local/alerts",
    );
    await user.selectOptions(within(drawer).getByLabelText(/payload format/i), "ntfy");
    await user.click(within(drawer).getByLabelText(/automation: apply succeeded/i));
    await user.click(within(drawer).getByLabelText(/check: unhealthy/i));
    await user.click(within(drawer).getByLabelText(/check: recovered/i));
    await user.type(within(drawer).getByLabelText(/secret \/ token/i), "tk_super_secret");
    await user.click(within(drawer).getByRole("button", { name: /create webhook/i }));

    await waitFor(() => {
      expect(lastCreatePayload).toMatchObject({
        name: "Homelab ntfy",
        url: "https://ntfy.homelab.local/alerts",
        payload_format: "ntfy",
        secret: "tk_super_secret",
        enabled: true,
        events: expect.arrayContaining([
          "discovery.new_items",
          "automation.drift_detected",
          "automation.apply_succeeded",
          "automation.apply_failed",
          "check.unhealthy",
          "check.recovered",
        ]),
      });
    });

    // Verify webhook row rendered with masked/signed indicator and never leaks secret.
    expect(await screen.findByText("Homelab ntfy")).toBeInTheDocument();
    expect(screen.getByText("ntfy")).toBeInTheDocument();
    expect(screen.queryByText("tk_super_secret")).not.toBeInTheDocument();

    // Test-fire the webhook and see inline confirmation.
    await user.click(screen.getByRole("button", { name: /test homelab ntfy/i }));
    expect(
      await screen.findByText(/test delivery succeeded for homelab ntfy/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/http 200 · 42ms/i)).toBeInTheDocument();

    // Open delivery history drawer and verify recorded test delivery.
    await user.click(screen.getByRole("button", { name: /delivery history for homelab ntfy/i }));
    const historyDialog = await screen.findByRole("dialog", {
      name: /delivery history · homelab ntfy/i,
    });
    expect(within(historyDialog).getByText("Test Fire")).toBeInTheDocument();
    expect(within(historyDialog).getByText("200")).toBeInTheDocument();
    await user.click(within(historyDialog).getByRole("button", { name: /close drawer/i }));

    // Toggle webhook disabled inline.
    await user.click(screen.getByRole("switch", { name: /toggle homelab ntfy/i }));
    await waitFor(() => {
      expect(lastPatchPayload).toEqual({ enabled: false });
    });

    // Edit webhook name and format via slide-over drawer.
    await user.click(screen.getByRole("button", { name: /edit homelab ntfy/i }));
    const editDrawer = await screen.findByRole("dialog", { name: /edit webhook · homelab ntfy/i });
    const nameInput = within(editDrawer).getByLabelText(/webhook name/i);
    await user.clear(nameInput);
    await user.type(nameInput, "Homelab Discord");
    await user.selectOptions(within(editDrawer).getByLabelText(/payload format/i), "discord");
    await user.click(within(editDrawer).getByRole("button", { name: /save webhook/i }));

    expect(await screen.findByText("Homelab Discord")).toBeInTheDocument();
    expect(screen.getByText("Discord")).toBeInTheDocument();

    // Delete webhook via confirmation modal.
    await user.click(screen.getByRole("button", { name: /delete homelab discord/i }));
    const confirmModal = await screen.findByRole("dialog", { name: /delete outgoing webhook/i });
    await user.click(within(confirmModal).getByRole("button", { name: /delete webhook/i }));

    expect(await screen.findByText(/no outgoing webhooks configured yet/i)).toBeInTheDocument();
  });
});

describe("Operational Home Dashboard UI & Live SSE Updates", () => {
  it("renders operational summary cards and updates smoothly when an SSE job completes", async () => {
    // @ts-expect-error mock browser EventSource
    globalThis.EventSource = MockEventSource;

    const initialSummary: DashboardSummary = {
      generated_at: "2026-11-29T10:00:00Z",
      nodes: { total: 6, online: 5, offline: 1, unknown: 0 },
      services: { total: 12, online: 11, offline: 1, unknown: 0 },
      checks: {
        total: 4,
        healthy: 2,
        unhealthy: 1,
        paused: 1,
        unknown: 0,
        unhealthy_checks: [
          {
            id: "chk-unhealthy-1",
            name: "Edge Ingress HTTPS",
            type: "http",
            target: "https://edge.homelab.local/healthz",
            entity_type: "service",
            entity_id: "svc-edge",
            entity_label: "Edge Ingress",
            last_error: "status 503 does not match 2xx",
          },
        ],
      },
      subnets: [
        {
          id: "sub-lan",
          name: "Homelab LAN",
          cidr: "10.0.10.0/24",
          vlan_id: 10,
          ip_version: 4,
          utilization: {
            allocated_count: 42,
            occupied_count: "42",
            total_usable: "254",
            available_count: "212",
            utilization_percent: 16.5,
            dhcp_allocated_count: 8,
          },
        },
      ],
      discovery: {
        pending_count: 3,
        ignored_count: 2,
        promoted_count: 4,
        merged_count: 1,
        last_scan: {
          id: "scan-1",
          profile_name: "LAN Nightly",
          status: "succeeded",
          live_hosts: 8,
          findings_count: 8,
          created_at: "2026-11-29T09:30:00Z",
          finished_at: "2026-11-29T09:30:14Z",
        },
      },
      automation: {
        total_targets: 2,
        in_sync_count: 1,
        drift_count: 1,
        error_count: 0,
        never_synced_count: 0,
        targets: [
          {
            id: "tgt-dns",
            name: "technitium-primary",
            provider_type: "technitium_dns",
            provider_display_name: "Technitium DNS",
            category: "dns",
            enabled: true,
            auto_sync: true,
            last_sync_status: "ok",
            last_synced_at: "2026-11-29T09:45:00Z",
            last_test_status: "ok",
          },
          {
            id: "tgt-caddy",
            name: "caddy-edge",
            provider_type: "caddy",
            provider_display_name: "Caddy Reverse Proxy",
            category: "reverse_proxy",
            enabled: true,
            auto_sync: false,
            last_sync_status: "drift",
            last_test_status: "ok",
          },
        ],
      },
      recent_jobs: [
        {
          id: "job-1",
          job_type: "automation_plan",
          status: "succeeded",
          target_type: "automation_target",
          target_name: "caddy-edge",
          trigger_source: "manual",
          triggered_by_name: "Lab Operator",
          progress_completed: 3,
          progress_total: 3,
          queued_at: "2026-11-29T09:50:00Z",
          started_at: "2026-11-29T09:50:01Z",
          finished_at: "2026-11-29T09:50:03Z",
          created_at: "2026-11-29T09:50:00Z",
          updated_at: "2026-11-29T09:50:03Z",
        },
      ],
      active_jobs: { running: 0, queued: 0, active_runs: [] },
    };

    let currentSummary = initialSummary;
    server.use(
      http.get("/api/v1/dashboard/summary", () => HttpResponse.json(currentSummary)),
      http.get("/api/v1/discovery/inbox/summary", () =>
        HttpResponse.json({
          pending: currentSummary.discovery.pending_count,
          ignored: 2,
          promoted: 4,
          merged: 1,
          total: currentSummary.discovery.pending_count + 7,
        }),
      ),
    );

    render(<App initialPath="/" />);

    // Verify Node Health, Subnet IPAM Utilization, Pending Discovery Inbox, Automation Target cards, and Recent Jobs.
    expect(await screen.findByRole("heading", { name: /home dashboard/i })).toBeInTheDocument();
    expect(await screen.findByText("5 online")).toBeInTheDocument();
    expect(screen.getByText("1 offline")).toBeInTheDocument();
    expect(screen.getByText("Homelab LAN")).toBeInTheDocument();
    expect(screen.getByText("10.0.10.0/24")).toBeInTheDocument();
    expect(screen.getByText(/42 \/ 254/)).toBeInTheDocument();
    expect(screen.getByText("3 pending")).toBeInTheDocument();
    expect(screen.getByText("technitium-primary")).toBeInTheDocument();
    expect(screen.getByText("In Sync")).toBeInTheDocument();
    expect(screen.getByText("Drift Detected")).toBeInTheDocument();
    expect(screen.getByText("Plan")).toBeInTheDocument();

    // Verify global SSE stream opened at /api/v1/jobs/events.
    await waitFor(() => {
      expect(MockEventSource.instances.some((es) => es.url === "/api/v1/jobs/events")).toBe(true);
    });
    const stream = MockEventSource.instances.find((es) => es.url === "/api/v1/jobs/events");
    expect(stream).toBeDefined();

    // Simulate an Apply job completing over SSE -> dashboard summary refetches and updates cards without reload.
    currentSummary = {
      ...initialSummary,
      discovery: {
        ...initialSummary.discovery,
        pending_count: 5,
      },
      automation: {
        ...initialSummary.automation,
        in_sync_count: 2,
        drift_count: 0,
        targets:
          initialSummary.automation.targets?.map((t) => ({
            ...t,
            last_sync_status: "ok",
          })) ?? [],
      },
    };

    act(() => {
      stream?.emit("status", {
        id: "job-apply-2",
        job_type: "automation_apply",
        status: "succeeded",
        target_name: "caddy-edge",
        trigger_source: "manual",
        progress_completed: 2,
        progress_total: 2,
        queued_at: "2026-11-29T10:01:00Z",
        created_at: "2026-11-29T10:01:00Z",
        updated_at: "2026-11-29T10:01:04Z",
      });
    });

    expect(await screen.findByText("All in sync")).toBeInTheDocument();
    expect(await screen.findByText("5 pending")).toBeInTheDocument();
    expect(screen.queryByText("Drift Detected")).not.toBeInTheDocument();
  });

  it("renders the Monitoring Health tile with counts, Unhealthy Check links, and live SSE updates on check_health", async () => {
    // @ts-expect-error mock browser EventSource
    globalThis.EventSource = MockEventSource;

    let currentSummary: DashboardSummary = {
      generated_at: "2026-11-29T10:00:00Z",
      nodes: { total: 2, online: 2, offline: 0, unknown: 0 },
      services: { total: 3, online: 3, offline: 0, unknown: 0 },
      checks: {
        total: 5,
        healthy: 2,
        unhealthy: 2,
        paused: 1,
        unknown: 0,
        unhealthy_checks: [
          {
            id: "chk-api",
            name: "Core API Health",
            type: "http",
            target: "https://api.homelab.local/health",
            entity_type: "service",
            entity_id: "svc-api",
            entity_label: "Core API",
            last_error: "HTTP 503",
          },
          {
            id: "chk-pve",
            name: "PVE-01 Ping",
            type: "icmp",
            target: "10.0.10.10",
            entity_type: "node",
            entity_id: "node-pve",
            entity_label: "pve-01",
            last_error: "host unreachable",
          },
        ],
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
    };

    server.use(http.get("/api/v1/dashboard/summary", () => HttpResponse.json(currentSummary)));

    render(<App initialPath="/" />);

    const healthTile = await screen.findByRole("region", { name: /monitoring health/i });
    expect(within(healthTile).getByText("2 Healthy")).toBeInTheDocument();
    expect(within(healthTile).getByText("2 Unhealthy")).toBeInTheDocument();
    expect(within(healthTile).getByText("1 Paused")).toBeInTheDocument();

    const apiLink = within(healthTile).getByRole("link", { name: /core api health/i });
    expect(apiLink).toHaveAttribute("href", "/checks/chk-api");
    const pveLink = within(healthTile).getByRole("link", { name: /pve-01 ping/i });
    expect(pveLink).toHaveAttribute("href", "/checks/chk-pve");

    await waitFor(() => {
      expect(MockEventSource.instances.some((es) => es.url === "/api/v1/jobs/events")).toBe(true);
    });
    const stream = MockEventSource.instances.find((es) => es.url === "/api/v1/jobs/events");
    expect(stream).toBeDefined();

    // Simulate both unhealthy checks recovering via check_health SSE event.
    currentSummary = {
      ...currentSummary,
      checks: {
        total: 5,
        healthy: 4,
        unhealthy: 0,
        paused: 1,
        unknown: 0,
        unhealthy_checks: [],
      },
    };

    act(() => {
      stream?.emit("check_health", {
        check_id: "chk-api",
        health: "healthy",
        changed_at: "2026-11-29T10:02:00Z",
      });
    });

    expect(await within(healthTile).findByText("4 Healthy")).toBeInTheDocument();
    expect(within(healthTile).getByText("0 Unhealthy")).toBeInTheDocument();
    expect(
      within(healthTile).queryByRole("link", { name: /core api health/i }),
    ).not.toBeInTheDocument();
  });
});
