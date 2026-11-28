import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { type AutomationPlan, type AutomationTarget, server } from "./msw";

const caddyTarget: AutomationTarget = {
  id: "tgt-caddy-edge",
  name: "caddy-edge",
  provider_type: "caddy",
  provider_display_name: "Caddy Reverse Proxy",
  category: "reverse_proxy",
  config: {
    delivery_mode: "ssh_sftp",
    ssh_host: "10.0.10.3",
    ssh_port: 22,
    ssh_user: "caddy",
    remote_file_path: "/etc/caddy/conf.d/homa.caddy",
    caddy_config_path: "/etc/caddy/Caddyfile",
    timeout_seconds: 10,
  },
  secrets: [
    {
      key: "ssh_private_key",
      configured: true,
      masked_value: "••••••••",
      updated_at: "2026-11-28T10:00:00Z",
    },
  ],
  enabled: true,
  auto_sync: false,
  last_test_status: "ok",
  last_test_message: "Authenticated via SSH to caddy@10.0.10.3:22.",
  last_sync_status: "drift",
  notes: "Edge Caddy reverse proxy",
  created_at: "2026-11-28T10:00:00Z",
  updated_at: "2026-11-28T12:00:00Z",
};

const sampleCaddyUnifiedDiff = `--- deployed (/etc/caddy/conf.d/homa.caddy)
+++ desired (/etc/caddy/conf.d/homa.caddy)
@@ -4,7 +4,11 @@
 grafana.homelab.local {
 \ttls internal
-\treverse_proxy http://10.0.10.99:3000
+\treverse_proxy http://10.0.10.20:3000
 }
+
+wiki.homelab.local {
+\treverse_proxy http://10.0.10.30:8080
+}
 
 # END HOMA MANAGED ROUTES
`;

const sampleRenderedCaddyfile = `# Managed by Homa (target: caddy-edge)
# Do not edit manually; changes will be overwritten by Homa Plan & Apply.
# BEGIN HOMA MANAGED ROUTES

grafana.homelab.local {
\ttls internal
\treverse_proxy http://10.0.10.20:3000
}

wiki.homelab.local {
\treverse_proxy http://10.0.10.30:8080
}

# END HOMA MANAGED ROUTES
`;

const sampleCaddyPlan: AutomationPlan = {
  id: "plan-caddy-1",
  target_id: "tgt-caddy-edge",
  target_name: "caddy-edge",
  provider_type: "caddy",
  status: "pending",
  trigger_source: "manual",
  plan_job_run_id: "run-caddy-plan-1",
  desired_checksum: "caddy-desired-sha-1",
  remote_checksum: "caddy-remote-sha-1",
  created_by_name: "Lab Operator",
  created_at: "2026-11-28T12:05:00Z",
  updated_at: "2026-11-28T12:05:00Z",
  plan: {
    has_changes: true,
    has_drift: true,
    desired_checksum: "caddy-desired-sha-1",
    remote_checksum: "caddy-remote-sha-1",
    unified_diff: sampleCaddyUnifiedDiff,
    rendered_document: sampleRenderedCaddyfile,
    drift_warning: "Remote managed Caddyfile changed externally since the last Homa apply.",
    summary: {
      creates: 1,
      updates: 1,
      deletes: 0,
      no_ops: 0,
      drifts: 1,
      unmanaged: 0,
    },
    changes: [
      {
        action: "create",
        resource_type: "proxy_route",
        resource_key: "wiki.homelab.local",
        summary: "Create route wiki.homelab.local → http://10.0.10.30:8080 (TLS: auto)",
        after: {
          hostname: "wiki.homelab.local",
          site_address: "wiki.homelab.local",
          upstream: "http://10.0.10.30:8080",
          tls_mode: "auto",
        },
        external_drift: false,
      },
      {
        action: "update",
        resource_type: "proxy_route",
        resource_key: "grafana.homelab.local",
        summary:
          "Drift: update route grafana.homelab.local (http://10.0.10.99:3000 → http://10.0.10.20:3000)",
        before: {
          hostname: "grafana.homelab.local",
          site_address: "grafana.homelab.local",
          upstream: "http://10.0.10.99:3000",
          tls_mode: "internal",
        },
        after: {
          hostname: "grafana.homelab.local",
          site_address: "grafana.homelab.local",
          upstream: "http://10.0.10.20:3000",
          tls_mode: "internal",
        },
        external_drift: true,
      },
    ],
  },
};

describe("Caddy Adapter Selection UI & Caddyfile Plan Diff Preview", () => {
  it("supports switching across all three Caddy delivery adapters and submitting adapter-specific config", async () => {
    const user = userEvent.setup();
    const createdPayloads: Record<string, unknown>[] = [];
    let targets: AutomationTarget[] = [];

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: targets,
          total: targets.length,
          page: 1,
          page_size: 25,
          total_pages: targets.length > 0 ? 1 : 0,
        });
      }),
      http.post("/api/v1/automation/targets", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createdPayloads.push(body);
        const created: AutomationTarget = {
          id: `tgt-caddy-${createdPayloads.length}`,
          name: String(body.name ?? ""),
          provider_type: "caddy",
          provider_display_name: "Caddy Reverse Proxy",
          category: "reverse_proxy",
          config: (body.config as Record<string, unknown>) ?? {},
          secrets: [],
          enabled: true,
          auto_sync: false,
          last_test_status: "untested",
          last_test_message: "",
          last_sync_status: "never",
          notes: "",
          created_at: "2026-11-28T12:00:00Z",
          updated_at: "2026-11-28T12:00:00Z",
        };
        targets = [...targets, created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    render(<App initialPath="/targets" />);
    await screen.findByRole("heading", { level: 2, name: /automation targets/i });

    // 1. Open drawer, select Caddy, verify Admin API custom_import_path field & submit.
    await user.click(screen.getByRole("button", { name: /new target/i }));
    const drawer = await screen.findByRole("dialog", { name: /new automation target/i });

    await user.type(within(drawer).getByLabelText(/target name/i), "caddy-admin");
    await user.selectOptions(within(drawer).getByLabelText(/^provider$/i), "caddy");
    await user.type(within(drawer).getByLabelText(/admin api url/i), "http://10.0.10.3:2019");
    await user.type(
      within(drawer).getByLabelText(/custom directives import path/i),
      "/etc/caddy/custom.caddy",
    );

    await user.click(within(drawer).getByRole("button", { name: /create target/i }));
    await waitFor(() => {
      expect(createdPayloads).toHaveLength(1);
    });
    expect(createdPayloads[0]).toMatchObject({
      name: "caddy-admin",
      provider_type: "caddy",
      config: expect.objectContaining({
        delivery_mode: "admin_api",
        admin_url: "http://10.0.10.3:2019",
        custom_import_path: "/etc/caddy/custom.caddy",
      }),
    });

    // 2. Open drawer again, select Local Mounted File adapter with reload_command & reload_url.
    await user.click(screen.getByRole("button", { name: /new target/i }));
    const localDrawer = await screen.findByRole("dialog", { name: /new automation target/i });

    await user.type(within(localDrawer).getByLabelText(/target name/i), "caddy-mounted");
    await user.selectOptions(within(localDrawer).getByLabelText(/^provider$/i), "caddy");
    await user.click(within(localDrawer).getByRole("button", { name: /local mounted file/i }));

    await user.type(
      within(localDrawer).getByLabelText(/snippet file path/i),
      "/etc/caddy/conf.d/homa.caddy",
    );
    await user.type(
      within(localDrawer).getByLabelText(/reload command/i),
      "caddy reload --config /etc/caddy/Caddyfile",
    );
    await user.type(
      within(localDrawer).getByLabelText(/reload endpoint url/i),
      "http://127.0.0.1:8081/reload",
    );

    await user.click(within(localDrawer).getByRole("button", { name: /create target/i }));
    await waitFor(() => {
      expect(createdPayloads).toHaveLength(2);
    });
    expect(createdPayloads[1]).toMatchObject({
      name: "caddy-mounted",
      provider_type: "caddy",
      config: expect.objectContaining({
        delivery_mode: "local_file",
        file_path: "/etc/caddy/conf.d/homa.caddy",
        reload_command: "caddy reload --config /etc/caddy/Caddyfile",
        reload_url: "http://127.0.0.1:8081/reload",
      }),
    });

    // 3. Open drawer a third time, select SSH / SFTP adapter and submit with caddy_config_path & SSH key.
    await user.click(screen.getByRole("button", { name: /new target/i }));
    const sshDrawer = await screen.findByRole("dialog", { name: /new automation target/i });

    await user.type(within(sshDrawer).getByLabelText(/target name/i), "caddy-ssh-edge");
    await user.selectOptions(within(sshDrawer).getByLabelText(/^provider$/i), "caddy");
    await user.click(within(sshDrawer).getByRole("button", { name: /ssh \/ sftp/i }));

    await user.type(within(sshDrawer).getByLabelText(/^ssh host$/i), "10.0.10.3");
    await user.type(within(sshDrawer).getByLabelText(/ssh username/i), "caddy");
    await user.type(
      within(sshDrawer).getByLabelText(/remote snippet path/i),
      "/etc/caddy/conf.d/homa.caddy",
    );
    await user.type(
      within(sshDrawer).getByLabelText(/remote caddyfile path/i),
      "/etc/caddy/Caddyfile",
    );
    await user.type(
      within(sshDrawer).getByLabelText(/ssh private key/i),
      "-----BEGIN OPENSSH PRIVATE KEY-----\nkeybody\n-----END OPENSSH PRIVATE KEY-----",
    );

    await user.click(within(sshDrawer).getByRole("button", { name: /create target/i }));
    await waitFor(() => {
      expect(createdPayloads).toHaveLength(3);
    });
    expect(createdPayloads[2]).toMatchObject({
      name: "caddy-ssh-edge",
      provider_type: "caddy",
      config: expect.objectContaining({
        delivery_mode: "ssh_sftp",
        ssh_host: "10.0.10.3",
        ssh_user: "caddy",
        remote_file_path: "/etc/caddy/conf.d/homa.caddy",
        caddy_config_path: "/etc/caddy/Caddyfile",
      }),
      secrets: expect.objectContaining({
        ssh_private_key: expect.stringContaining("BEGIN OPENSSH PRIVATE KEY"),
      }),
    });
  });

  it("renders Caddyfile unified line-by-line diff, external drift warning, route summary, and full rendered Caddyfile preview", async () => {
    const user = userEvent.setup();

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: [caddyTarget],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/automation/targets/:id/plans", () => {
        return HttpResponse.json({
          items: [sampleCaddyPlan],
          total: 1,
          page: 1,
          page_size: 20,
          total_pages: 1,
        });
      }),
    );

    render(<App initialPath="/targets" />);
    expect(await screen.findByText("caddy-edge")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /plan and apply caddy-edge/i }));
    const drawer = await screen.findByRole("dialog", {
      name: /plan & apply · caddy-edge/i,
    });

    // External drift warning banner is prominently displayed.
    expect(
      await within(drawer).findByText(
        /Remote managed Caddyfile changed externally since the last Homa apply\./i,
      ),
    ).toBeInTheDocument();

    // Route-level structured changes display proxy route upstream transitions.
    expect(within(drawer).getByText("wiki.homelab.local")).toBeInTheDocument();
    expect(within(drawer).getByText("grafana.homelab.local")).toBeInTheDocument();
    expect(within(drawer).getByText("http://10.0.10.99:3000")).toBeInTheDocument();
    expect(within(drawer).getByText("http://10.0.10.20:3000")).toBeInTheDocument();

    // Unified line-by-line Caddyfile diff pane is rendered with added/removed lines.
    const diffPane = within(drawer).getByRole("region", { name: /caddyfile diff/i });
    expect(within(diffPane).getByText(/@@ -4,7 \+4,11 @@/)).toBeInTheDocument();
    expect(
      within(diffPane).getByText(/reverse_proxy http:\/\/10\.0\.10\.99:3000/),
    ).toBeInTheDocument();
    expect(
      within(diffPane).getByText(/reverse_proxy http:\/\/10\.0\.10\.20:3000/),
    ).toBeInTheDocument();
    expect(within(diffPane).getByText(/wiki\.homelab\.local \{/)).toBeInTheDocument();

    // Toggle to Rendered Caddyfile tab to inspect the complete managed snippet.
    await user.click(within(drawer).getByRole("button", { name: /rendered caddyfile/i }));
    const snippetPane = within(drawer).getByRole("region", { name: /rendered caddyfile/i });
    expect(within(snippetPane).getByText(/# BEGIN HOMA MANAGED ROUTES/)).toBeInTheDocument();
    expect(within(snippetPane).getByText(/# END HOMA MANAGED ROUTES/)).toBeInTheDocument();
  });
});
