import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import {
  type AutomationTarget,
  type ConnectionTestResult,
  defaultAutomationProvidersResponse,
  server,
} from "./msw";

const sampleTechnitiumTarget: AutomationTarget = {
  id: "tgt-tech-1",
  name: "technitium-primary",
  provider_type: "technitium_dns",
  provider_display_name: "Technitium DNS",
  category: "dns",
  config: {
    base_url: "http://10.0.10.2:5380",
    insecure_skip_verify: false,
    timeout_seconds: 10,
  },
  secrets: [
    {
      key: "api_token",
      configured: true,
      masked_value: "••••••••",
      updated_at: "2026-11-28T09:00:00Z",
    },
  ],
  enabled: true,
  auto_sync: false,
  last_test_status: "untested",
  last_test_message: "",
  last_sync_status: "never",
  notes: "Primary homelab authoritative DNS",
  created_at: "2026-11-28T09:00:00Z",
  updated_at: "2026-11-28T09:00:00Z",
};

const sampleCaddyTarget: AutomationTarget = {
  id: "tgt-caddy-1",
  name: "caddy-edge",
  provider_type: "caddy",
  provider_display_name: "Caddy Reverse Proxy",
  category: "reverse_proxy",
  config: {
    delivery_mode: "admin_api",
    admin_url: "http://10.0.10.3:2019",
    timeout_seconds: 10,
  },
  secrets: [
    {
      key: "admin_api_token",
      configured: true,
      masked_value: "••••••••",
      updated_at: "2026-11-28T09:00:00Z",
    },
    {
      key: "ssh_private_key",
      configured: false,
    },
    {
      key: "ssh_passphrase",
      configured: false,
    },
  ],
  enabled: true,
  auto_sync: true,
  last_test_status: "ok",
  last_test_message: "Connected to Caddy Admin API at 10.0.10.3:2019.",
  last_tested_at: "2026-11-28T09:30:00Z",
  last_sync_status: "never",
  notes: "Internal reverse proxy",
  created_at: "2026-11-28T09:00:00Z",
  updated_at: "2026-11-28T09:30:00Z",
};

describe("Automation Targets UI, Masked Secrets & Connectivity Testing", () => {
  it("lists targets with masked credentials, toggles Auto-Sync & Enabled, and creates Technitium and Caddy targets", async () => {
    const user = userEvent.setup();
    let targets: AutomationTarget[] = [sampleTechnitiumTarget, sampleCaddyTarget];
    let lastCreatePayload: Record<string, unknown> | null = null;
    let lastPatchPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: targets,
          total: targets.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.post("/api/v1/automation/targets", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastCreatePayload = body;
        const created: AutomationTarget = {
          id: `tgt-new-${targets.length + 1}`,
          name: String(body.name ?? ""),
          provider_type: String(body.provider_type ?? "technitium_dns"),
          provider_display_name:
            body.provider_type === "caddy" ? "Caddy Reverse Proxy" : "Technitium DNS",
          category: body.provider_type === "caddy" ? "reverse_proxy" : "dns",
          config: (body.config as Record<string, unknown>) ?? {},
          secrets:
            body.provider_type === "caddy"
              ? [
                  { key: "admin_api_token", configured: false },
                  { key: "ssh_private_key", configured: true, masked_value: "••••••••" },
                  { key: "ssh_passphrase", configured: false },
                ]
              : [{ key: "api_token", configured: true, masked_value: "••••••••" }],
          enabled: body.enabled !== false,
          auto_sync: Boolean(body.auto_sync),
          last_test_status: "untested",
          last_test_message: "",
          last_sync_status: "never",
          notes: String(body.notes ?? ""),
          created_at: "2026-11-28T10:00:00Z",
          updated_at: "2026-11-28T10:00:00Z",
        };
        targets = [...targets, created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch("/api/v1/automation/targets/:id", async ({ params, request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastPatchPayload = body;
        targets = targets.map((t) =>
          t.id === params.id
            ? {
                ...t,
                ...(typeof body.name === "string" ? { name: body.name } : {}),
                ...(typeof body.enabled === "boolean" ? { enabled: body.enabled } : {}),
                ...(typeof body.auto_sync === "boolean" ? { auto_sync: body.auto_sync } : {}),
                ...(body.config ? { config: body.config as Record<string, unknown> } : {}),
                ...(typeof body.notes === "string" ? { notes: body.notes } : {}),
              }
            : t,
        );
        const updated = targets.find((t) => t.id === params.id);
        return HttpResponse.json(updated);
      }),
    );

    render(<App initialPath="/targets" />);

    expect(
      await screen.findByRole("heading", { level: 2, name: /automation targets/i }),
    ).toBeInTheDocument();
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();
    expect(screen.getByText("caddy-edge")).toBeInTheDocument();
    expect(screen.getByText("http://10.0.10.2:5380")).toBeInTheDocument();
    expect(screen.getAllByText("••••••••").length).toBeGreaterThanOrEqual(2);

    // Toggle Auto-Sync inline for technitium-primary.
    const autoSyncSwitch = screen.getByRole("switch", {
      name: /toggle auto-sync for technitium-primary/i,
    });
    expect(autoSyncSwitch).toHaveAttribute("aria-checked", "false");
    await user.click(autoSyncSwitch);

    await waitFor(() => {
      expect(lastPatchPayload).toEqual({ auto_sync: true });
    });

    // Toggle Enabled inline for caddy-edge.
    const enabledSwitch = screen.getByRole("switch", {
      name: /toggle enabled for caddy-edge/i,
    });
    expect(enabledSwitch).toHaveAttribute("aria-checked", "true");
    await user.click(enabledSwitch);

    await waitFor(() => {
      expect(lastPatchPayload).toEqual({ enabled: false });
    });

    // Create a new Caddy SSH/SFTP target from the slide-over drawer.
    await user.click(screen.getByRole("button", { name: /new target/i }));
    const drawer = await screen.findByRole("dialog", { name: /new automation target/i });

    await user.type(within(drawer).getByLabelText(/target name/i), "caddy-dmz-ssh");
    await user.selectOptions(within(drawer).getByLabelText(/^provider$/i), "caddy");
    await user.click(within(drawer).getByRole("button", { name: /ssh \/ sftp/i }));

    await user.type(within(drawer).getByLabelText(/^ssh host$/i), "10.0.50.10");
    await user.type(within(drawer).getByLabelText(/ssh username/i), "caddy");
    await user.type(
      within(drawer).getByLabelText(/remote snippet path/i),
      "/etc/caddy/conf.d/homa.caddy",
    );
    await user.type(
      within(drawer).getByLabelText(/ssh private key/i),
      "-----BEGIN OPENSSH PRIVATE KEY-----\ntestkey\n-----END OPENSSH PRIVATE KEY-----",
    );

    await user.click(within(drawer).getByRole("button", { name: /create target/i }));

    await waitFor(() => {
      expect(lastCreatePayload).toMatchObject({
        name: "caddy-dmz-ssh",
        provider_type: "caddy",
        config: expect.objectContaining({
          delivery_mode: "ssh_sftp",
          ssh_host: "10.0.50.10",
          ssh_user: "caddy",
          remote_file_path: "/etc/caddy/conf.d/homa.caddy",
        }),
        secrets: expect.objectContaining({
          ssh_private_key: expect.stringContaining("BEGIN OPENSSH PRIVATE KEY"),
        }),
      });
    });

    expect(await screen.findByText("caddy-dmz-ssh")).toBeInTheDocument();
  });

  it("preserves stored secrets on partial edit without re-entry and supports explicit secret rotation", async () => {
    const user = userEvent.setup();
    let target = { ...sampleTechnitiumTarget };
    const patchPayloads: Record<string, unknown>[] = [];

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: [target],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.patch("/api/v1/automation/targets/:id", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        patchPayloads.push(body);
        target = {
          ...target,
          ...(typeof body.name === "string" ? { name: body.name } : {}),
          ...(body.config ? { config: body.config as Record<string, unknown> } : {}),
        };
        return HttpResponse.json(target);
      }),
    );

    render(<App initialPath="/targets" />);
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();

    // 1. Open Edit drawer -> secret is shown as write-only masked, edit name without touching secret.
    await user.click(screen.getByRole("button", { name: /edit technitium-primary/i }));
    const drawer = await screen.findByRole("dialog", { name: /edit technitium-primary/i });

    expect(within(drawer).getByText(/stored · ••••••••/i)).toBeInTheDocument();
    const nameInput = within(drawer).getByLabelText(/target name/i);
    await user.clear(nameInput);
    await user.type(nameInput, "technitium-core");

    await user.click(within(drawer).getByRole("button", { name: /save target/i }));

    await waitFor(() => {
      expect(patchPayloads).toHaveLength(1);
    });
    expect(patchPayloads[0]).toMatchObject({ name: "technitium-core" });
    expect(patchPayloads[0]).not.toHaveProperty("secrets");

    // 2. Re-open Edit drawer and explicitly rotate api_token.
    await user.click(await screen.findByRole("button", { name: /edit technitium-core/i }));
    const rotateDrawer = await screen.findByRole("dialog", { name: /edit technitium-core/i });

    await user.click(within(rotateDrawer).getByRole("button", { name: /rotate secret/i }));
    await user.type(within(rotateDrawer).getByLabelText(/new api token/i), "rotated-token-xyz");
    await user.click(within(rotateDrawer).getByRole("button", { name: /save target/i }));

    await waitFor(() => {
      expect(patchPayloads).toHaveLength(2);
    });
    expect(patchPayloads[1]).toMatchObject({
      secrets: { api_token: "rotated-token-xyz" },
    });
  });

  it("tests target connectivity and shows clear reachability/auth feedback plus vault warning and delete confirmation", async () => {
    const user = userEvent.setup();
    let targets: AutomationTarget[] = [sampleTechnitiumTarget];
    let testCallCount = 0;

    server.use(
      http.get("/api/v1/automation/providers", () => {
        return HttpResponse.json({
          ...defaultAutomationProvidersResponse,
          vault_configured: false,
          vault_error: "secrets vault is not configured: set HOMA_MASTER_KEY",
        });
      }),
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: targets,
          total: targets.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.post("/api/v1/automation/targets/:id/test", () => {
        testCallCount += 1;
        const result: ConnectionTestResult =
          testCallCount === 1
            ? {
                ok: true,
                message: "Connected to Technitium DNS (3 zones visible).",
                latency_ms: 14,
                details: { zones_count: "3" },
                checked_at: "2026-11-28T10:15:00Z",
              }
            : {
                ok: false,
                message: "Authentication failed: Invalid API token.",
                latency_ms: 9,
                checked_at: "2026-11-28T10:16:00Z",
              };

        targets = targets.map((t) => ({
          ...t,
          last_test_status: result.ok ? "ok" : "error",
          last_test_message: result.message,
          last_tested_at: result.checked_at,
        }));
        return HttpResponse.json(result);
      }),
      http.delete("/api/v1/automation/targets/:id", ({ params }) => {
        targets = targets.filter((t) => t.id !== params.id);
        return new HttpResponse(null, { status: 204 });
      }),
    );

    render(<App initialPath="/targets" />);

    // Vault warning banner is surfaced cleanly when HOMA_MASTER_KEY is missing.
    expect(await screen.findByText(/HOMA_MASTER_KEY/i)).toBeInTheDocument();
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();

    // 1. Test Connection -> success feedback.
    await user.click(
      screen.getByRole("button", { name: /test connection for technitium-primary/i }),
    );
    const okBanner = await screen.findByRole("status");
    expect(
      within(okBanner).getByText(/Connected to Technitium DNS \(3 zones visible\)\./i),
    ).toBeInTheDocument();

    // 2. Test Connection again -> auth error feedback.
    await user.click(
      screen.getByRole("button", { name: /test connection for technitium-primary/i }),
    );
    await waitFor(() => {
      const errBanner = screen.getByRole("status");
      expect(
        within(errBanner).getByText(/Authentication failed: Invalid API token\./i),
      ).toBeInTheDocument();
    });

    // 3. Delete target via confirmation modal.
    await user.click(screen.getByRole("button", { name: /delete technitium-primary/i }));
    const confirmModal = await screen.findByRole("dialog", { name: /delete automation target/i });
    await user.click(within(confirmModal).getByRole("button", { name: /delete target/i }));

    await waitFor(() => {
      expect(screen.queryByText("technitium-primary")).not.toBeInTheDocument();
    });
    expect(screen.getByText(/no automation targets yet/i)).toBeInTheDocument();
  });

  it("creates, edits, displays base_url, and tests connectivity for a miniprox target", async () => {
    const user = userEvent.setup();
    let targets: AutomationTarget[] = [];
    let lastCreatePayload: Record<string, unknown> | null = null;
    const patchPayloads: Record<string, unknown>[] = [];

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: targets,
          total: targets.length,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.post("/api/v1/automation/targets", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastCreatePayload = body;
        const created: AutomationTarget = {
          id: "tgt-miniprox-1",
          name: String(body.name ?? ""),
          provider_type: String(body.provider_type ?? "miniprox"),
          provider_display_name: "miniprox Reverse Proxy",
          category: "reverse_proxy",
          config: (body.config as Record<string, unknown>) ?? {},
          secrets: [
            {
              key: "api_token",
              configured: true,
              masked_value: "••••••••",
              updated_at: "2026-12-21T10:00:00Z",
            },
          ],
          enabled: body.enabled !== false,
          auto_sync: Boolean(body.auto_sync),
          last_test_status: "untested",
          last_test_message: "",
          last_sync_status: "never",
          notes: String(body.notes ?? ""),
          created_at: "2026-12-21T10:00:00Z",
          updated_at: "2026-12-21T10:00:00Z",
        };
        targets = [created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch("/api/v1/automation/targets/:id", async ({ params, request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        patchPayloads.push(body);
        targets = targets.map((t) =>
          t.id === params.id
            ? {
                ...t,
                ...(typeof body.name === "string" ? { name: body.name } : {}),
                ...(body.config ? { config: body.config as Record<string, unknown> } : {}),
              }
            : t,
        );
        return HttpResponse.json(targets.find((t) => t.id === params.id));
      }),
      http.post("/api/v1/automation/targets/:id/test", () => {
        const result: ConnectionTestResult = {
          ok: true,
          message: "Connected to miniprox Reverse Proxy (2 routes visible).",
          latency_ms: 11,
          details: { endpoint: "10.0.10.4:8080", routes_count: "2" },
          checked_at: "2026-12-21T10:05:00Z",
        };
        targets = targets.map((t) => ({
          ...t,
          last_test_status: "ok",
          last_test_message: result.message,
          last_tested_at: result.checked_at,
        }));
        return HttpResponse.json(result);
      }),
    );

    render(<App initialPath="/targets" />);
    expect(await screen.findByText(/no automation targets yet/i)).toBeInTheDocument();

    // 1. Create a new miniprox target.
    await user.click(screen.getByRole("button", { name: /new target/i }));
    const drawer = await screen.findByRole("dialog", { name: /new automation target/i });

    await user.selectOptions(within(drawer).getByLabelText(/^provider$/i), "miniprox");
    await user.type(within(drawer).getByLabelText(/target name/i), "miniprox-edge");
    await user.type(
      within(drawer).getByLabelText(/control-plane base url/i),
      "http://10.0.10.4:8080",
    );
    await user.type(within(drawer).getByLabelText(/api token/i), "mp-secret-token");
    await user.click(within(drawer).getByRole("button", { name: /create target/i }));

    await waitFor(() => {
      expect(lastCreatePayload).toMatchObject({
        name: "miniprox-edge",
        provider_type: "miniprox",
        config: {
          base_url: "http://10.0.10.4:8080",
          insecure_skip_verify: false,
          timeout_seconds: 10,
        },
        secrets: {
          api_token: "mp-secret-token",
        },
      });
    });

    // Table shows target name, endpoint base_url, and masked secret.
    expect(await screen.findByText("miniprox-edge")).toBeInTheDocument();
    expect(screen.getByText("http://10.0.10.4:8080")).toBeInTheDocument();
    expect(screen.getByText("••••••••")).toBeInTheDocument();

    // 2. Edit target non-secret field without re-entering api_token.
    await user.click(screen.getByRole("button", { name: /edit miniprox-edge/i }));
    const editDrawer = await screen.findByRole("dialog", { name: /edit miniprox-edge/i });
    expect(within(editDrawer).getByText(/stored · ••••••••/i)).toBeInTheDocument();
    const nameInput = within(editDrawer).getByLabelText(/target name/i);
    await user.clear(nameInput);
    await user.type(nameInput, "miniprox-core");
    await user.click(within(editDrawer).getByRole("button", { name: /save target/i }));

    await waitFor(() => {
      expect(patchPayloads).toHaveLength(1);
    });
    expect(patchPayloads[0]).toMatchObject({ name: "miniprox-core" });
    expect(patchPayloads[0]).not.toHaveProperty("secrets");

    // 3. Test connectivity against miniprox target.
    await user.click(
      await screen.findByRole("button", { name: /test connection for miniprox-core/i }),
    );
    const statusBanner = await screen.findByRole("status");
    expect(
      within(statusBanner).getByText(/Connected to miniprox Reverse Proxy \(2 routes visible\)\./i),
    ).toBeInTheDocument();
  });
});
