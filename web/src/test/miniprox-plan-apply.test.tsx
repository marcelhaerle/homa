import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { type AutomationPlan, type AutomationTarget, server } from "./msw";

const miniproxTarget: AutomationTarget = {
  id: "tgt-miniprox-edge",
  name: "miniprox-edge",
  provider_type: "miniprox",
  provider_display_name: "miniprox Reverse Proxy",
  category: "reverse_proxy",
  config: {
    base_url: "http://10.0.10.4:8080",
    insecure_skip_verify: false,
    timeout_seconds: 10,
  },
  secrets: [
    {
      key: "api_token",
      configured: true,
      masked_value: "••••••••",
      updated_at: "2026-12-21T10:00:00Z",
    },
  ],
  enabled: true,
  auto_sync: true,
  last_test_status: "ok",
  last_test_message: "Connected to miniprox Reverse Proxy (2 routes visible).",
  last_sync_status: "drift",
  notes: "Edge miniprox reverse proxy",
  created_at: "2026-12-21T10:00:00Z",
  updated_at: "2026-12-21T12:00:00Z",
};

const sampleMiniproxPlan: AutomationPlan = {
  id: "plan-mp-1",
  target_id: "tgt-miniprox-edge",
  target_name: "miniprox-edge",
  provider_type: "miniprox",
  status: "pending",
  trigger_source: "manual",
  plan_job_run_id: "run-mp-plan-1",
  desired_checksum: "mp-desired-sha-1",
  remote_checksum: "mp-remote-sha-1",
  created_by_name: "Lab Operator",
  created_at: "2026-12-21T12:05:00Z",
  updated_at: "2026-12-21T12:05:00Z",
  plan: {
    has_changes: true,
    has_drift: true,
    desired_checksum: "mp-desired-sha-1",
    remote_checksum: "mp-remote-sha-1",
    summary: {
      creates: 1,
      updates: 1,
      deletes: 1,
      no_ops: 1,
      drifts: 1,
      unmanaged: 1,
    },
    changes: [
      {
        action: "create",
        resource_type: "proxy_route",
        resource_key: "wiki.homelab.local",
        summary: "Create route wiki.homelab.local → http://10.0.10.30:8080 (TLS: auto)",
        after: {
          route_id: "rt-wiki",
          miniprox_id: "homa-rt-wiki",
          hostname: "wiki.homelab.local",
          upstream: "http://10.0.10.30:8080",
          tls_mode: "auto",
        },
        external_drift: false,
      },
      {
        action: "update",
        resource_type: "proxy_route",
        resource_key: "api.homelab.local",
        summary:
          "Update route api.homelab.local: http://10.0.10.40:8000 (TLS: auto) → https://10.0.10.41:8443 (TLS: off)",
        before: {
          route_id: "rt-api",
          miniprox_id: "homa-rt-api",
          hostname: "api.homelab.local",
          upstream: "http://10.0.10.40:8000",
          tls_mode: "auto",
        },
        after: {
          route_id: "rt-api",
          miniprox_id: "homa-rt-api",
          hostname: "api.homelab.local",
          upstream: "https://10.0.10.41:8443",
          tls_mode: "off",
        },
        external_drift: true,
      },
      {
        action: "delete",
        resource_type: "proxy_route",
        resource_key: "old.homelab.local",
        summary: "Delete route old.homelab.local (http://10.0.10.50:8080)",
        before: {
          route_id: "rt-old",
          miniprox_id: "homa-rt-old",
          hostname: "old.homelab.local",
          upstream: "http://10.0.10.50:8080",
          tls_mode: "off",
        },
        external_drift: false,
      },
      {
        action: "no_op",
        resource_type: "proxy_route",
        resource_key: "home.homelab.local",
        summary: "Route home.homelab.local is in sync",
        before: {
          route_id: "rt-home",
          miniprox_id: "homa-rt-home",
          hostname: "home.homelab.local",
          upstream: "http://10.0.10.60:8080",
          tls_mode: "auto",
        },
        after: {
          route_id: "rt-home",
          miniprox_id: "homa-rt-home",
          hostname: "home.homelab.local",
          upstream: "http://10.0.10.60:8080",
          tls_mode: "auto",
        },
        external_drift: false,
      },
    ],
    unmanaged: [
      {
        action: "unmanaged",
        resource_type: "proxy_route",
        resource_key: "manual-grafana.homelab.local",
        summary: "Unmanaged route manual-grafana.homelab.local → http://10.0.10.20:3000",
        before: {
          miniprox_id: "manual-grafana",
          hostname: "manual-grafana.homelab.local",
          upstream: "http://10.0.10.20:3000",
          tls_mode: "auto",
          strip_prefix: "/grafana",
        },
        external_drift: false,
      },
    ],
  },
};

describe("miniprox Plan & Apply drawer", () => {
  it("renders structured proxy_route diff rows and collapsible sections without Caddyfile diff viewer", async () => {
    const user = userEvent.setup();

    server.use(
      http.get("/api/v1/automation/targets", () =>
        HttpResponse.json({
          items: [miniproxTarget],
          total: 1,
          page: 1,
          page_size: 20,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/automation/targets/tgt-miniprox-edge/plans", () =>
        HttpResponse.json({
          items: [sampleMiniproxPlan],
          total: 1,
          page: 1,
          page_size: 20,
          total_pages: 1,
        }),
      ),
    );

    render(<App initialPath="/targets" />);

    expect(await screen.findByText("miniprox-edge")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /plan and apply miniprox-edge/i }));

    const drawer = await screen.findByRole("dialog", {
      name: /plan & apply · miniprox-edge/i,
    });
    await waitFor(() => {
      expect(within(drawer).getByText("wiki.homelab.local")).toBeInTheDocument();
    });

    // Structured proxy_route rows render hostname, upstream, and TLS badges.
    expect(within(drawer).getByText("http://10.0.10.30:8080")).toBeInTheDocument();
    expect(within(drawer).getByText("TLS auto")).toBeInTheDocument();
    expect(within(drawer).getByText("api.homelab.local")).toBeInTheDocument();
    expect(within(drawer).getByText("https://10.0.10.41:8443")).toBeInTheDocument();
    expect(within(drawer).getAllByText("TLS off").length).toBeGreaterThan(0);
    expect(within(drawer).getByText("old.homelab.local")).toBeInTheDocument();

    // Caddyfile diff viewer must NOT be rendered for miniprox plans.
    expect(within(drawer).queryByText(/Caddyfile Diff/i)).not.toBeInTheDocument();
    expect(within(drawer).queryByText(/Rendered Caddyfile/i)).not.toBeInTheDocument();

    // DRIFT indicator renders on externally modified Homa-managed route.
    expect(within(drawer).getByText("DRIFT")).toBeInTheDocument();

    // Collapsible Unchanged & Unmanaged sections expand cleanly.
    const unchangedToggle = within(drawer).getByRole("button", { name: /unchanged/i });
    await user.click(unchangedToggle);
    expect(within(drawer).getByText("home.homelab.local")).toBeInTheDocument();

    const unmanagedToggle = within(drawer).getByRole("button", { name: /unmanaged/i });
    await user.click(unmanagedToggle);
    expect(within(drawer).getByText("manual-grafana.homelab.local")).toBeInTheDocument();
  });
});
