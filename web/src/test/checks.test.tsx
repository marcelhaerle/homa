import { App } from "@/App";
import type { Check, CheckHistoryResponse, CheckResult } from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const httpCheckFixture: Check = {
  id: "chk-http-1",
  name: "Caddy Edge",
  type: "http",
  target: "https://edge.homelab.local/healthz",
  http_method: "GET",
  verify_tls: true,
  interval_seconds: 30,
  timeout_seconds: 10,
  conditions: [
    { field: "status", operator: "eq", value: "200" },
    { field: "response_time_ms", operator: "lt", value: "500" },
  ],
  failure_threshold: 3,
  success_threshold: 2,
  reminder_interval_seconds: 0,
  enabled: true,
  orphaned: false,
  notes: "Checks the primary reverse proxy endpoint.",
  health: "healthy",
  consecutive_failures: 0,
  consecutive_successes: 4,
  last_run_at: "2026-12-05T12:00:00Z",
  last_state_change_at: "2026-12-05T11:30:00Z",
  last_response_time_ms: 42,
  last_passed: true,
  created_at: "2026-12-05T10:00:00Z",
  updated_at: "2026-12-05T12:00:00Z",
};

const tcpCheckFixture: Check = {
  id: "chk-tcp-1",
  name: "Postgres Primary",
  type: "tcp",
  target: "10.0.10.12:5432",
  verify_tls: true,
  interval_seconds: 60,
  timeout_seconds: 5,
  conditions: [{ field: "connected", operator: "eq", value: "true" }],
  failure_threshold: 3,
  success_threshold: 2,
  reminder_interval_seconds: 0,
  enabled: true,
  orphaned: false,
  health: "unhealthy",
  consecutive_failures: 3,
  consecutive_successes: 0,
  last_run_at: "2026-12-05T12:00:00Z",
  last_state_change_at: "2026-12-05T11:58:00Z",
  last_response_time_ms: 5001,
  last_passed: false,
  last_error: "i/o timeout",
  created_at: "2026-12-05T10:00:00Z",
  updated_at: "2026-12-05T12:00:00Z",
};

describe("Checks list and detail pages", () => {
  it("lists checks with Health and last result, creates a check, and runs a check now", async () => {
    const user = userEvent.setup();
    let checks: Check[] = [httpCheckFixture, tcpCheckFixture];
    let runNowCalls = 0;

    server.use(
      http.get("/api/v1/checks", () =>
        HttpResponse.json({
          items: checks,
          total: checks.length,
          page: 1,
          page_size: 100,
        }),
      ),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        const created: Check = {
          id: "chk-created-1",
          name: String(body.name),
          type: String(body.type),
          target: String(body.target),
          http_method: body.http_method ? String(body.http_method) : undefined,
          verify_tls: typeof body.verify_tls === "boolean" ? body.verify_tls : true,
          interval_seconds: Number(body.interval_seconds ?? 60),
          timeout_seconds: Number(body.timeout_seconds ?? 10),
          conditions: (body.conditions as Check["conditions"]) ?? [
            { field: "status", operator: "eq", value: "2xx" },
          ],
          failure_threshold: Number(body.failure_threshold ?? 3),
          success_threshold: Number(body.success_threshold ?? 2),
          reminder_interval_seconds: Number(body.reminder_interval_seconds ?? 0),
          enabled: true,
          orphaned: false,
          health: "unknown",
          consecutive_failures: 0,
          consecutive_successes: 0,
          created_at: "2026-12-05T12:05:00Z",
          updated_at: "2026-12-05T12:05:00Z",
        };
        checks = [...checks, created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.post("/api/v1/checks/:id/run", ({ params }) => {
        runNowCalls++;
        const existing = checks.find((c) => c.id === params.id) ?? httpCheckFixture;
        const updated: Check = {
          ...existing,
          health: "healthy",
          last_passed: true,
          last_response_time_ms: 19,
          last_run_at: "2026-12-05T12:06:00Z",
        };
        checks = checks.map((c) => (c.id === updated.id ? updated : c));
        return HttpResponse.json({
          check: updated,
          result: {
            id: "res-run-now-1",
            check_id: updated.id,
            checked_at: "2026-12-05T12:06:00Z",
            passed: true,
            response_time_ms: 19,
            status_code: 200,
            condition_results: [
              { field: "status", operator: "eq", expected: "200", observed: "200", passed: true },
            ],
          },
        });
      }),
    );

    render(<App initialPath="/checks" />);

    expect(await screen.findByText("Caddy Edge")).toBeInTheDocument();
    expect(screen.getByText("Postgres Primary")).toBeInTheDocument();
    expect(screen.getByText("https://edge.homelab.local/healthz")).toBeInTheDocument();
    expect(screen.getByText("10.0.10.12:5432")).toBeInTheDocument();
    expect(screen.getByText("42ms")).toBeInTheDocument();

    // Create a new Check via the drawer.
    await user.click(screen.getByRole("button", { name: /new check/i }));
    const dialog = await screen.findByRole("dialog", { name: /new check/i });
    await user.type(within(dialog).getByLabelText(/^name$/i), "Vaultwarden");
    await user.type(
      within(dialog).getByLabelText(/^target$/i),
      "https://vault.homelab.local/alive",
    );
    await user.click(within(dialog).getByRole("button", { name: /create check/i }));

    expect(await screen.findByText("Vaultwarden")).toBeInTheDocument();

    // Run a Check immediately from the list.
    await user.click(screen.getByRole("button", { name: /run caddy edge now/i }));
    await waitFor(() => expect(runNowCalls).toBe(1));
    expect(await screen.findByText("19ms")).toBeInTheDocument();
  });

  it("renders check detail with recent results, state history, downtime gaps, and run now", async () => {
    const user = userEvent.setup();
    let checkState: Check = { ...httpCheckFixture };
    let results: CheckResult[] = [
      {
        id: "res-1",
        check_id: httpCheckFixture.id,
        checked_at: "2026-12-05T12:00:00Z",
        passed: true,
        response_time_ms: 42,
        status_code: 200,
        condition_results: [
          { field: "status", operator: "eq", expected: "200", observed: "200", passed: true },
          {
            field: "response_time_ms",
            operator: "lt",
            expected: "500",
            observed: "42",
            passed: true,
          },
        ],
      },
    ];
    const history: CheckHistoryResponse = {
      transitions: [
        {
          id: "tr-1",
          check_id: httpCheckFixture.id,
          from_health: "unhealthy",
          to_health: "healthy",
          occurred_at: "2026-12-05T11:30:00Z",
          reason: "Passed 2 consecutive runs",
        },
      ],
      gaps: [
        {
          id: "gap-1",
          check_id: httpCheckFixture.id,
          started_at: "2026-12-05T10:15:00Z",
          ended_at: "2026-12-05T10:25:00Z",
          reason: "homa_downtime",
        },
      ],
    };

    server.use(
      http.get(`/api/v1/checks/${httpCheckFixture.id}`, () => HttpResponse.json(checkState)),
      http.get(`/api/v1/checks/${httpCheckFixture.id}/results`, () =>
        HttpResponse.json({
          items: results,
          total: results.length,
          limit: 50,
          offset: 0,
        }),
      ),
      http.get(`/api/v1/checks/${httpCheckFixture.id}/history`, () => HttpResponse.json(history)),
      http.get(`/api/v1/wiki/backlinks/check/${httpCheckFixture.id}`, () =>
        HttpResponse.json({ pages: [] }),
      ),
      http.post(`/api/v1/checks/${httpCheckFixture.id}/run`, () => {
        const newResult: CheckResult = {
          id: "res-2",
          check_id: httpCheckFixture.id,
          checked_at: "2026-12-05T12:01:00Z",
          passed: true,
          response_time_ms: 17,
          status_code: 200,
          condition_results: [
            { field: "status", operator: "eq", expected: "200", observed: "200", passed: true },
          ],
        };
        results = [newResult, ...results];
        checkState = {
          ...checkState,
          last_response_time_ms: 17,
          last_run_at: newResult.checked_at,
        };
        return HttpResponse.json({ check: checkState, result: newResult });
      }),
    );

    render(<App initialPath={`/checks/${httpCheckFixture.id}`} />);

    expect(await screen.findByRole("heading", { name: "Caddy Edge" })).toBeInTheDocument();
    expect(screen.getByText("status = 200")).toBeInTheDocument();
    expect(screen.getByText("response_time_ms < 500")).toBeInTheDocument();
    expect(screen.getByText("Passed 2 consecutive runs")).toBeInTheDocument();
    expect(screen.getByText("Homa downtime")).toBeInTheDocument();
    expect(screen.getByText("Checks the primary reverse proxy endpoint.")).toBeInTheDocument();

    // Trigger Run now from the detail page.
    await user.click(screen.getByRole("button", { name: /run now/i }));
    await waitFor(() => {
      expect(screen.getAllByText("17ms").length).toBeGreaterThan(0);
    });
  });

  it("supports masked HTTP credentials on create, edit retention, and detail display", async () => {
    const user = userEvent.setup();
    const createdPayloads: Record<string, unknown>[] = [];
    const updatedPayloads: Record<string, unknown>[] = [];

    const authCheck: Check = {
      ...httpCheckFixture,
      id: "chk-auth-1",
      name: "Auth Protected API",
      http_auth: {
        auth_header_configured: true,
        auth_header_masked: "••••••••",
        basic_auth_configured: true,
        basic_auth_masked: "••••••••",
        headers: [{ name: "X-API-Key", value_masked: "••••••••" }],
      },
    };

    server.use(
      http.get("/api/v1/checks", () =>
        HttpResponse.json({
          items: [authCheck],
          total: 1,
          page: 1,
          page_size: 100,
          vault_configured: true,
        }),
      ),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createdPayloads.push(body);
        return HttpResponse.json(
          {
            ...authCheck,
            id: "chk-auth-created",
            name: String(body.name),
          },
          { status: 201 },
        );
      }),
      http.patch(`/api/v1/checks/${authCheck.id}`, async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        updatedPayloads.push(body);
        return HttpResponse.json({
          ...authCheck,
          name: String(body.name ?? authCheck.name),
        });
      }),
    );

    render(<App initialPath="/checks" />);
    expect(await screen.findByText("Auth Protected API")).toBeInTheDocument();

    // 1. Create a new HTTP Check with masked Authorization header, Basic Auth, and custom header.
    await user.click(screen.getByRole("button", { name: /new check/i }));
    const createDialog = await screen.findByRole("dialog", { name: /new check/i });
    await user.type(within(createDialog).getByLabelText(/^name$/i), "Protected Endpoint");
    await user.type(
      within(createDialog).getByLabelText(/^target$/i),
      "https://api.homelab.local/health",
    );

    const authHeaderInput = within(createDialog).getByLabelText(/authorization header/i);
    expect(authHeaderInput).toHaveAttribute("type", "password");
    await user.type(authHeaderInput, "Bearer secret-123");

    const basicUserInput = within(createDialog).getByLabelText(/basic auth username/i);
    const basicPassInput = within(createDialog).getByLabelText(/basic auth password/i);
    expect(basicUserInput).toHaveAttribute("type", "password");
    expect(basicPassInput).toHaveAttribute("type", "password");
    await user.type(basicUserInput, "svc-user");
    await user.type(basicPassInput, "svc-pass");

    await user.click(within(createDialog).getByRole("button", { name: /add header/i }));
    const headerNameInput = within(createDialog).getByLabelText(/custom header 1 name/i);
    const headerValInput = within(createDialog).getByLabelText(/custom header 1 value/i);
    expect(headerValInput).toHaveAttribute("type", "password");
    await user.type(headerNameInput, "X-API-Key");
    await user.type(headerValInput, "key-xyz");

    await user.click(within(createDialog).getByRole("button", { name: /create check/i }));

    await waitFor(() => expect(createdPayloads).toHaveLength(1));
    expect(createdPayloads[0]?.http_auth).toEqual({
      auth_header: "Bearer secret-123",
      basic_auth: { username: "svc-user", password: "svc-pass" },
      headers: [{ name: "X-API-Key", value: "key-xyz" }],
    });

    // 2. Edit an existing Check with stored credentials: inputs are masked and blank by default.
    await user.click(screen.getByRole("button", { name: /edit auth protected api/i }));
    const editDialog = await screen.findByRole("dialog", { name: /edit check/i });

    const editAuthInput = within(editDialog).getByLabelText(/^authorization header/i);
    expect(editAuthInput).toHaveAttribute("type", "password");
    expect(editAuthInput).toHaveValue("");
    expect(editAuthInput.getAttribute("placeholder")).toContain("••••••••");

    const editBasicUser = within(editDialog).getByLabelText(/^basic auth username/i);
    expect(editBasicUser).toHaveValue("");
    expect(editBasicUser.getAttribute("placeholder")).toContain("••••••••");

    const editHeaderName = within(editDialog).getByLabelText(/custom header 1 name/i);
    const editHeaderVal = within(editDialog).getByLabelText(/custom header 1 value/i);
    expect(editHeaderName).toHaveValue("X-API-Key");
    expect(editHeaderVal).toHaveValue("");
    expect(editHeaderVal.getAttribute("placeholder")).toContain("••••••••");

    // Save without re-entering secrets -> omits secret values so stored ones are kept.
    await user.click(within(editDialog).getByRole("button", { name: /save changes/i }));
    await waitFor(() => expect(updatedPayloads).toHaveLength(1));
    expect(updatedPayloads[0]?.http_auth).toBeUndefined();
  });

  it("displays masked HTTP credentials on Check detail page", async () => {
    const authCheck: Check = {
      ...httpCheckFixture,
      id: "chk-auth-detail",
      name: "Vault Protected Service",
      http_auth: {
        auth_header_configured: true,
        auth_header_masked: "••••••••",
        basic_auth_configured: true,
        basic_auth_masked: "••••••••",
        headers: [{ name: "X-Custom-Token", value_masked: "••••••••" }],
      },
    };

    server.use(
      http.get(`/api/v1/checks/${authCheck.id}`, () => HttpResponse.json(authCheck)),
      http.get(`/api/v1/checks/${authCheck.id}/results`, () =>
        HttpResponse.json({ items: [], total: 0, limit: 50, offset: 0 }),
      ),
      http.get(`/api/v1/checks/${authCheck.id}/history`, () =>
        HttpResponse.json({ transitions: [], gaps: [] }),
      ),
      http.get(`/api/v1/wiki/backlinks/check/${authCheck.id}`, () =>
        HttpResponse.json({ pages: [] }),
      ),
    );

    render(<App initialPath={`/checks/${authCheck.id}`} />);

    expect(
      await screen.findByRole("heading", { name: "Vault Protected Service" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Authorization: ••••••••")).toBeInTheDocument();
    expect(screen.getByText("Basic Auth: ••••••••")).toBeInTheDocument();
    expect(screen.getByText("X-Custom-Token: ••••••••")).toBeInTheDocument();
  });

  it("supports DNS, ICMP, and TLS-certificate Check types with type-specific fields and Conditions", async () => {
    const user = userEvent.setup();
    const createdPayloads: Record<string, unknown>[] = [];
    let checks: Check[] = [];

    server.use(
      http.get("/api/v1/checks", () =>
        HttpResponse.json({
          items: checks,
          total: checks.length,
          page: 1,
          page_size: 100,
          vault_configured: true,
        }),
      ),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createdPayloads.push(body);
        const created: Check = {
          id: `chk-${createdPayloads.length}`,
          name: String(body.name),
          type: String(body.type),
          target: String(body.target),
          dns_record_type: body.dns_record_type ? String(body.dns_record_type) : undefined,
          dns_resolver: body.dns_resolver ? String(body.dns_resolver) : undefined,
          verify_tls: typeof body.verify_tls === "boolean" ? body.verify_tls : true,
          interval_seconds: Number(body.interval_seconds ?? 60),
          timeout_seconds: Number(body.timeout_seconds ?? 10),
          conditions: (body.conditions as Check["conditions"]) ?? [],
          failure_threshold: Number(body.failure_threshold ?? 3),
          success_threshold: Number(body.success_threshold ?? 2),
          reminder_interval_seconds: Number(body.reminder_interval_seconds ?? 0),
          enabled: true,
          orphaned: false,
          health: "unknown",
          consecutive_failures: 0,
          consecutive_successes: 0,
          created_at: "2026-12-05T12:10:00Z",
          updated_at: "2026-12-05T12:10:00Z",
        };
        checks = [...checks, created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    render(<App initialPath="/checks" />);
    await screen.findByText("No Checks configured");

    // 1. DNS Check with record type, custom resolver, and answer condition
    await user.click(screen.getAllByRole("button", { name: /new check/i })[0]);
    const dialog = await screen.findByRole("dialog", { name: /new check/i });

    await user.selectOptions(within(dialog).getByLabelText(/check type/i), "dns");
    expect(within(dialog).getByLabelText(/condition 1 field/i)).toHaveValue("resolved");
    expect(within(dialog).getByLabelText(/dns record type/i)).toHaveValue("A");

    await user.type(within(dialog).getByLabelText(/^name$/i), "Internal DNS");
    await user.selectOptions(within(dialog).getByLabelText(/dns record type/i), "AAAA");
    await user.type(within(dialog).getByLabelText(/dns resolver/i), "10.0.10.53:53");
    await user.type(within(dialog).getByLabelText(/^target$/i), "app.homelab.local");
    await user.selectOptions(within(dialog).getByLabelText(/condition 1 field/i), "answer");
    await user.type(within(dialog).getByLabelText(/condition 1 value/i), "fd00::42");

    await user.click(within(dialog).getByRole("button", { name: /create check/i }));
    await waitFor(() => expect(createdPayloads).toHaveLength(1));
    expect(createdPayloads[0]).toMatchObject({
      name: "Internal DNS",
      type: "dns",
      target: "app.homelab.local",
      dns_record_type: "AAAA",
      dns_resolver: "10.0.10.53:53",
      conditions: [{ field: "answer", operator: "eq", value: "fd00::42" }],
    });

    // 2. ICMP Check default Condition (reachable = true)
    await user.click(screen.getByRole("button", { name: /new check/i }));
    const icmpDialog = await screen.findByRole("dialog", { name: /new check/i });
    await user.selectOptions(within(icmpDialog).getByLabelText(/check type/i), "icmp");
    expect(within(icmpDialog).getByLabelText(/condition 1 field/i)).toHaveValue("reachable");
    expect(within(icmpDialog).getByLabelText(/condition 1 value/i)).toHaveValue("true");

    await user.type(within(icmpDialog).getByLabelText(/^name$/i), "Core Router");
    await user.type(within(icmpDialog).getByLabelText(/^target$/i), "10.0.10.1");
    await user.click(within(icmpDialog).getByRole("button", { name: /create check/i }));
    await waitFor(() => expect(createdPayloads).toHaveLength(2));
    expect(createdPayloads[1]).toMatchObject({
      name: "Core Router",
      type: "icmp",
      target: "10.0.10.1",
      conditions: [{ field: "reachable", operator: "eq", value: "true" }],
    });

    // 3. TLS-certificate Check default Condition (cert_days_remaining >= 14)
    await user.click(screen.getByRole("button", { name: /new check/i }));
    const tlsDialog = await screen.findByRole("dialog", { name: /new check/i });
    await user.selectOptions(within(tlsDialog).getByLabelText(/check type/i), "tls");
    expect(within(tlsDialog).getByLabelText(/condition 1 field/i)).toHaveValue(
      "cert_days_remaining",
    );
    expect(within(tlsDialog).getByLabelText(/condition 1 operator/i)).toHaveValue("gte");
    expect(within(tlsDialog).getByLabelText(/condition 1 value/i)).toHaveValue("14");

    await user.type(within(tlsDialog).getByLabelText(/^name$/i), "Edge Cert");
    await user.type(within(tlsDialog).getByLabelText(/^target$/i), "edge.homelab.local:443");
    await user.click(within(tlsDialog).getByRole("button", { name: /create check/i }));
    await waitFor(() => expect(createdPayloads).toHaveLength(3));
    expect(createdPayloads[2]).toMatchObject({
      name: "Edge Cert",
      type: "tls",
      target: "edge.homelab.local:443",
      conditions: [{ field: "cert_days_remaining", operator: "gte", value: "14" }],
    });
  });

  it("supports pausing, snoozing, clearing snooze, and displaying Paused Health and gaps", async () => {
    const user = userEvent.setup();
    let currentCheck: Check = { ...httpCheckFixture };
    const patchPayloads: Record<string, unknown>[] = [];
    const history: CheckHistoryResponse = {
      transitions: [],
      gaps: [
        {
          id: "gap-paused-1",
          check_id: httpCheckFixture.id,
          started_at: "2026-12-05T11:00:00Z",
          ended_at: "2026-12-05T11:20:00Z",
          reason: "paused",
        },
      ],
    };

    server.use(
      http.get("/api/v1/checks/:id", () => HttpResponse.json(currentCheck)),
      http.get("/api/v1/checks/:id/results", () =>
        HttpResponse.json({ items: [], total: 0, limit: 50, offset: 0 }),
      ),
      http.get("/api/v1/checks/:id/history", () => HttpResponse.json(history)),
      http.patch("/api/v1/checks/:id", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        patchPayloads.push(body);
        const nextEnabled = typeof body.enabled === "boolean" ? body.enabled : currentCheck.enabled;
        const nextSnooze =
          body.clear_snooze === true
            ? undefined
            : typeof body.snooze_until === "string"
              ? body.snooze_until
              : currentCheck.snooze_until;
        currentCheck = {
          ...currentCheck,
          enabled: nextEnabled,
          snooze_until: nextSnooze,
          health: !nextEnabled || nextSnooze ? "paused" : "healthy",
        };
        return HttpResponse.json(currentCheck);
      }),
    );

    window.history.pushState({}, "", `/checks/${httpCheckFixture.id}`);
    render(<App />);

    expect(await screen.findByRole("heading", { name: "Caddy Edge" })).toBeInTheDocument();
    // Recorded paused gap displays as "Paused" in No-Data Gaps.
    expect(screen.getByText("Paused")).toBeInTheDocument();

    // Pause the Check.
    await user.click(screen.getByRole("button", { name: /^pause$/i }));
    await waitFor(() => expect(patchPayloads).toHaveLength(1));
    expect(patchPayloads[0]).toEqual({ enabled: false });
    expect(await screen.findByRole("button", { name: /^resume$/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /run now/i })).toBeDisabled();

    // Snooze for 4 hours.
    await user.selectOptions(screen.getByLabelText(/snooze duration/i), "240");
    await user.click(screen.getByRole("button", { name: /^snooze$/i }));
    await waitFor(() => expect(patchPayloads).toHaveLength(2));
    expect(typeof patchPayloads[1].snooze_until).toBe("string");

    // Clear snooze early.
    const clearBtn = await screen.findByRole("button", { name: /clear snooze/i });
    await user.click(clearBtn);
    await waitFor(() => expect(patchPayloads).toHaveLength(3));
    expect(patchPayloads[2]).toEqual({ clear_snooze: true });
    expect(await screen.findByRole("button", { name: /^pause$/i })).toBeInTheDocument();
  });

  it("supports bulk snooze, pause, and resume for all Checks of an Entity on the Node page", async () => {
    const user = userEvent.setup();
    const bulkPayloads: Record<string, unknown>[] = [];
    let nodeChecks: Check[] = [
      {
        ...httpCheckFixture,
        id: "chk-node-1",
        name: "Proxmox API",
        entity_type: "node",
        entity_id: "node-pve-1",
      },
      {
        ...tcpCheckFixture,
        id: "chk-node-2",
        name: "Proxmox SSH",
        entity_type: "node",
        entity_id: "node-pve-1",
        health: "healthy",
      },
    ];

    server.use(
      http.get("/api/v1/nodes/:id", () =>
        HttpResponse.json({
          id: "node-pve-1",
          name: "pve-01",
          kind: "host",
          role: "hypervisor",
          status: "online",
          ip_address: "10.0.10.10",
          notes: "",
          tags: [],
          children: [],
          ip_allocations: [],
          services: [],
          dns_records: [],
          proxy_routes: [],
          created_at: "2026-12-01T00:00:00Z",
          updated_at: "2026-12-01T00:00:00Z",
        }),
      ),
      http.get("/api/v1/checks", ({ request }) => {
        const url = new URL(request.url);
        if (
          url.searchParams.get("entity_type") === "node" &&
          url.searchParams.get("entity_id") === "node-pve-1"
        ) {
          return HttpResponse.json({
            items: nodeChecks,
            total: nodeChecks.length,
            page: 1,
            page_size: 100,
            vault_configured: true,
          });
        }
        return HttpResponse.json({
          items: [],
          total: 0,
          page: 1,
          page_size: 100,
          vault_configured: true,
        });
      }),
      http.get("/api/v1/entities/:entityType/:entityId/health", ({ params }) => {
        if (params.entityType === "node" && params.entityId === "node-pve-1") {
          const allPaused = nodeChecks.every((c) => c.health === "paused");
          return HttpResponse.json({
            entity_type: "node",
            entity_id: "node-pve-1",
            health: allPaused ? "paused" : "healthy",
            total_checks: nodeChecks.length,
            enabled_checks: nodeChecks.filter((c) => c.health !== "paused").length,
            healthy_checks: nodeChecks.filter((c) => c.health === "healthy").length,
            unhealthy_checks: 0,
            unknown_checks: 0,
            paused_checks: nodeChecks.filter((c) => c.health === "paused").length,
            checks: nodeChecks,
            suggestions: [],
          });
        }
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
      http.post("/api/v1/entities/:entityType/:entityId/checks/pause", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        bulkPayloads.push(body);
        if (body.action === "snooze") {
          nodeChecks = nodeChecks.map((c) => ({
            ...c,
            health: "paused",
            snooze_until: String(body.snooze_until),
          }));
        } else if (body.action === "pause") {
          nodeChecks = nodeChecks.map((c) => ({
            ...c,
            enabled: false,
            snooze_until: undefined,
            health: "paused",
          }));
        } else if (body.action === "resume") {
          nodeChecks = nodeChecks.map((c) => ({
            ...c,
            enabled: true,
            snooze_until: undefined,
            health: "healthy",
          }));
        }
        return HttpResponse.json({
          entity_type: "node",
          entity_id: "node-pve-1",
          action: body.action,
          affected: nodeChecks.length,
          items: nodeChecks,
        });
      }),
    );

    window.history.pushState({}, "", "/nodes/node-pve-1");
    render(<App />);

    const checksSection = await screen.findByRole("region", { name: /checks for pve-01/i });
    expect(await within(checksSection).findByText("Proxmox API")).toBeInTheDocument();
    expect(within(checksSection).getByText("Proxmox SSH")).toBeInTheDocument();

    // Snooze all Checks of this Node.
    await user.click(within(checksSection).getByRole("button", { name: /snooze all/i }));
    await waitFor(() => expect(bulkPayloads).toHaveLength(1));
    expect(bulkPayloads[0].action).toBe("snooze");
    expect(typeof bulkPayloads[0].snooze_until).toBe("string");

    // Resume all Checks of this Node.
    const resumeAllBtn = await within(checksSection).findByRole("button", { name: /resume all/i });
    await user.click(resumeAllBtn);
    await waitFor(() => expect(bulkPayloads).toHaveLength(2));
    expect(bulkPayloads[1]).toEqual({ action: "resume" });

    // Pause all Checks of this Node.
    const pauseAllBtn = await within(checksSection).findByRole("button", { name: /pause all/i });
    await user.click(pauseAllBtn);
    await waitFor(() => expect(bulkPayloads).toHaveLength(3));
    expect(bulkPayloads[2]).toEqual({ action: "pause" });
  });

  it("shows TLS verification toggle only for http Checks with https:// targets and persists toggle state", async () => {
    const user = userEvent.setup();
    const createdPayloads: Record<string, unknown>[] = [];
    let checks: Check[] = [];

    server.use(
      http.get("/api/v1/checks", () =>
        HttpResponse.json({
          items: checks,
          total: checks.length,
          page: 1,
          page_size: 100,
          vault_configured: true,
        }),
      ),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createdPayloads.push(body);
        const created: Check = {
          ...httpCheckFixture,
          id: "chk-self-signed-1",
          name: String(body.name),
          type: String(body.type),
          target: String(body.target),
          verify_tls: typeof body.verify_tls === "boolean" ? body.verify_tls : true,
        };
        checks = [...checks, created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    render(<App initialPath="/checks" />);
    await screen.findByText("No Checks configured");

    await user.click(screen.getAllByRole("button", { name: /new check/i })[0]);
    const dialog = await screen.findByRole("dialog", { name: /new check/i });

    // Empty target: toggle hidden.
    expect(
      within(dialog).queryByRole("switch", { name: /verify tls certificate/i }),
    ).not.toBeInTheDocument();

    // Plain http:// target: toggle hidden.
    const targetInput = within(dialog).getByLabelText(/^target$/i);
    await user.type(targetInput, "http://plain.homelab.local/health");
    expect(
      within(dialog).queryByRole("switch", { name: /verify tls certificate/i }),
    ).not.toBeInTheDocument();

    // Switch to https:// target: toggle appears and defaults to checked.
    await user.clear(targetInput);
    await user.type(targetInput, "https://selfsigned.homelab.local/health");
    const tlsSwitch = within(dialog).getByRole("switch", { name: /verify tls certificate/i });
    expect(tlsSwitch).toHaveAttribute("aria-checked", "true");

    // Non-http type hides the toggle even if target starts with https://.
    await user.selectOptions(within(dialog).getByLabelText(/check type/i), "tls");
    expect(
      within(dialog).queryByRole("switch", { name: /verify tls certificate/i }),
    ).not.toBeInTheDocument();

    // Switch back to http -> toggle reappears.
    await user.selectOptions(within(dialog).getByLabelText(/check type/i), "http");
    const tlsSwitchAgain = within(dialog).getByRole("switch", { name: /verify tls certificate/i });
    await user.click(tlsSwitchAgain);
    expect(tlsSwitchAgain).toHaveAttribute("aria-checked", "false");

    await user.type(within(dialog).getByLabelText(/^name$/i), "Self-Signed App");
    await user.click(within(dialog).getByRole("button", { name: /create check/i }));

    await waitFor(() => expect(createdPayloads).toHaveLength(1));
    expect(createdPayloads[0]).toMatchObject({
      name: "Self-Signed App",
      type: "http",
      target: "https://selfsigned.homelab.local/health",
      verify_tls: false,
    });
  });

  it("displays TLS verification state on Check detail page and edits it in the Edit drawer", async () => {
    const user = userEvent.setup();
    let detail: Check = {
      ...httpCheckFixture,
      id: "chk-tls-detail",
      name: "Proxmox HTTPS",
      target: "https://10.0.10.10:8006",
      verify_tls: false,
    };
    const patchedPayloads: Record<string, unknown>[] = [];

    server.use(
      http.get("/api/v1/checks/chk-tls-detail", () => HttpResponse.json(detail)),
      http.get("/api/v1/checks/chk-tls-detail/results", () =>
        HttpResponse.json({ items: [], total: 0, limit: 50, offset: 0 }),
      ),
      http.get("/api/v1/checks/chk-tls-detail/history", () =>
        HttpResponse.json({ transitions: [], gaps: [] }),
      ),
      http.get("/api/v1/checks/chk-tls-detail/metrics", () =>
        HttpResponse.json({
          check_id: "chk-tls-detail",
          window: "24h",
          uptime_24h: {
            window: "24h",
            total_count: 0,
            passed_count: 0,
            failed_count: 0,
            gap_seconds: 0,
          },
          uptime_7d: {
            window: "7d",
            total_count: 0,
            passed_count: 0,
            failed_count: 0,
            gap_seconds: 0,
          },
          uptime_30d: {
            window: "30d",
            total_count: 0,
            passed_count: 0,
            failed_count: 0,
            gap_seconds: 0,
          },
          latency_points: [],
        }),
      ),
      http.patch("/api/v1/checks/chk-tls-detail", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        patchedPayloads.push(body);
        detail = {
          ...detail,
          verify_tls: typeof body.verify_tls === "boolean" ? body.verify_tls : detail.verify_tls,
        };
        return HttpResponse.json(detail);
      }),
    );

    render(<App initialPath="/checks/chk-tls-detail" />);

    expect(await screen.findByText("TLS Verification")).toBeInTheDocument();
    expect(screen.getByText("TLS verification off")).toBeInTheDocument();

    // Open edit drawer -> toggle reflects false, flip to true and save.
    await user.click(screen.getByRole("button", { name: /^edit$/i }));
    const dialog = await screen.findByRole("dialog", { name: /edit check/i });
    const tlsSwitch = within(dialog).getByRole("switch", { name: /verify tls certificate/i });
    expect(tlsSwitch).toHaveAttribute("aria-checked", "false");

    await user.click(tlsSwitch);
    expect(tlsSwitch).toHaveAttribute("aria-checked", "true");
    await user.click(within(dialog).getByRole("button", { name: /save changes/i }));

    await waitFor(() => expect(patchedPayloads).toHaveLength(1));
    expect(patchedPayloads[0].verify_tls).toBe(true);
    await waitFor(() => expect(screen.queryByText("TLS verification off")).not.toBeInTheDocument());
  });
});
