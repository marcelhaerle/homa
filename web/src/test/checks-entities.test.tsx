import { App } from "@/App";
import type { Check, CheckSuggestion } from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const baseCheck: Check = {
  id: "chk-node-1",
  name: "pve-01 ICMP",
  type: "icmp",
  target: "10.0.10.10",
  verify_tls: true,
  interval_seconds: 60,
  timeout_seconds: 10,
  conditions: [{ field: "reachable", operator: "eq", value: "true" }],
  failure_threshold: 3,
  success_threshold: 2,
  reminder_interval_seconds: 0,
  enabled: true,
  orphaned: false,
  entity_type: "node",
  entity_id: "node-pve-1",
  entity_label: "pve-01",
  entity_detail_url: "/nodes/node-pve-1",
  health: "healthy",
  consecutive_failures: 0,
  consecutive_successes: 3,
  created_at: "2026-12-05T10:00:00Z",
  updated_at: "2026-12-05T12:00:00Z",
};

describe("Linked Entities, Entity Health, Suggestions, and Drift UI", () => {
  it("renders Entity Health, linked Checks with drift hint, and one-click Suggested Checks on an Entity page", async () => {
    const user = userEvent.setup();
    let linkedChecks: Check[] = [
      {
        ...baseCheck,
        drift: {
          expected_target: "10.0.10.20",
          reason: "Linked Node's primary IP changed",
        },
      },
    ];
    let suggestions: CheckSuggestion[] = [
      {
        entity_type: "node",
        entity_id: "node-pve-1",
        entity_label: "pve-01",
        name: "pve-01 ICMP",
        type: "icmp",
        target: "10.0.10.20",
        conditions: [{ field: "reachable", operator: "eq", value: "true" }],
        reason: "ICMP ping to Node primary IP",
      },
    ];
    const createdPayloads: Record<string, unknown>[] = [];
    const patchedTargets: string[] = [];

    server.use(
      http.get("/api/v1/nodes/node-pve-1", () =>
        HttpResponse.json({
          id: "node-pve-1",
          name: "pve-01",
          node_type: "host",
          status: "active",
          notes: "",
          tags: [],
          children: [],
          ip_allocations: [],
          services: [],
          dns_records: [],
          created_at: "2026-12-05T10:00:00Z",
          updated_at: "2026-12-05T10:00:00Z",
        }),
      ),
      http.get("/api/v1/entities/node/node-pve-1/health", () =>
        HttpResponse.json({
          entity_type: "node",
          entity_id: "node-pve-1",
          health: "healthy",
          total_checks: linkedChecks.length,
          enabled_checks: linkedChecks.length,
          healthy_checks: linkedChecks.filter((c) => c.health === "healthy").length,
          unhealthy_checks: 0,
          unknown_checks: linkedChecks.filter((c) => c.health === "unknown").length,
          paused_checks: 0,
          checks: linkedChecks,
          suggestions,
        }),
      ),
      http.patch("/api/v1/checks/:id", async ({ params, request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        if (typeof body.target === "string") {
          patchedTargets.push(body.target);
        }
        linkedChecks = linkedChecks.map((c) =>
          c.id === params.id
            ? { ...c, target: String(body.target ?? c.target), drift: undefined }
            : c,
        );
        return HttpResponse.json(linkedChecks.find((c) => c.id === params.id));
      }),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createdPayloads.push(body);
        const created: Check = {
          ...baseCheck,
          id: "chk-created-from-sug",
          name: String(body.name),
          type: String(body.type),
          target: String(body.target),
          health: "unknown",
        };
        linkedChecks = [...linkedChecks, created];
        suggestions = [];
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    window.history.pushState({}, "", "/nodes/node-pve-1");
    render(<App />);

    const checksSection = await screen.findByRole("region", { name: /checks for pve-01/i });
    expect(
      await within(checksSection).findByText(/drift: entity is now 10\.0\.10\.20/i),
    ).toBeInTheDocument();
    expect(within(checksSection).getByText("Health:")).toBeInTheDocument();

    // One-click drift target update clears the drift hint.
    await user.click(within(checksSection).getByRole("button", { name: /update target/i }));
    await waitFor(() => expect(patchedTargets).toEqual(["10.0.10.20"]));
    await waitFor(() =>
      expect(within(checksSection).queryByText(/drift: entity is now/i)).not.toBeInTheDocument(),
    );

    // Suggestion create opens the form drawer pre-filled and creates the Check on submit.
    expect(within(checksSection).getByText(/suggested checks \(1\)/i)).toBeInTheDocument();
    await user.click(within(checksSection).getByRole("button", { name: /create check/i }));
    const dialog = await screen.findByRole("dialog", { name: /new check/i });
    await user.click(within(dialog).getByRole("button", { name: /create check/i }));
    await waitFor(() => expect(createdPayloads).toHaveLength(1));
    expect(createdPayloads[0]).toMatchObject({
      entity_type: "node",
      entity_id: "node-pve-1",
      type: "icmp",
      target: "10.0.10.20",
    });
    await waitFor(() =>
      expect(within(checksSection).queryByText(/suggested checks/i)).not.toBeInTheDocument(),
    );
  });

  it("shows inventory-wide Suggested Checks review list on ChecksPage with one-click create", async () => {
    const user = userEvent.setup();
    let checks: Check[] = [];
    let suggestions: CheckSuggestion[] = [
      {
        entity_type: "proxy_route",
        entity_id: "route-1",
        entity_label: "media.home.arpa",
        name: "media.home.arpa HTTPS",
        type: "http",
        target: "https://media.home.arpa",
        http_method: "GET",
        conditions: [{ field: "status", operator: "eq", value: "2xx" }],
        reason: "HTTPS 2xx check for Proxy Route",
      },
      {
        entity_type: "proxy_route",
        entity_id: "route-1",
        entity_label: "media.home.arpa",
        name: "media.home.arpa TLS",
        type: "tls",
        target: "media.home.arpa:443",
        conditions: [{ field: "cert_days_remaining", operator: "gte", value: "14" }],
        reason: "TLS certificate expiry check (14 days)",
      },
    ];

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
      http.get("/api/v1/checks/suggestions", () =>
        HttpResponse.json({
          items: suggestions,
          total: suggestions.length,
        }),
      ),
      http.post("/api/v1/checks", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        const created: Check = {
          ...baseCheck,
          id: "chk-media-https",
          name: String(body.name),
          type: String(body.type),
          target: String(body.target),
          entity_type: String(body.entity_type ?? ""),
          entity_id: String(body.entity_id ?? ""),
          entity_label: "media.home.arpa",
          health: "unknown",
        };
        checks = [...checks, created];
        suggestions = suggestions.filter((s) => s.target !== created.target);
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    window.history.pushState({}, "", "/checks");
    render(<App />);

    const suggestionsTab = await screen.findByRole("tab", { name: /suggested checks/i });
    await user.click(suggestionsTab);

    expect(await screen.findByText("media.home.arpa HTTPS")).toBeInTheDocument();
    expect(screen.getByText("media.home.arpa TLS")).toBeInTheDocument();

    const createButtons = screen.getAllByRole("button", { name: /^create$/i });
    await user.click(createButtons[0]);

    // Creating from an HTTPS Suggestion opens the form drawer with verify_tls pre-filled as enabled.
    const dialog = await screen.findByRole("dialog", { name: /new check/i });
    const tlsSwitch = within(dialog).getByRole("switch", { name: /verify tls certificate/i });
    expect(tlsSwitch).toHaveAttribute("aria-checked", "true");
    await user.click(within(dialog).getByRole("button", { name: /create check/i }));

    await waitFor(() =>
      expect(screen.queryByText("media.home.arpa HTTPS")).not.toBeInTheDocument(),
    );
    expect(screen.getByText("media.home.arpa TLS")).toBeInTheDocument();

    // Switch back to Checks tab to confirm the created Check is listed.
    await user.click(screen.getByRole("tab", { name: /^checks/i }));
    expect(await screen.findByText("media.home.arpa HTTPS")).toBeInTheDocument();
  });

  it("displays target drift hint with one-click update and orphaned notice on CheckDetailPage", async () => {
    const user = userEvent.setup();
    let detail: Check = {
      ...baseCheck,
      id: "chk-drift-1",
      name: "API HTTP",
      type: "http",
      target: "http://10.40.0.10:8080",
      entity_type: "service",
      entity_id: "svc-1",
      entity_label: "API",
      entity_detail_url: "/services/svc-1",
      orphaned: true,
      drift: {
        expected_target: "https://api.home.arpa",
        reason: "Linked Service's URL changed",
      },
    };

    server.use(
      http.get("/api/v1/checks/chk-drift-1", () => HttpResponse.json(detail)),
      http.get("/api/v1/checks/chk-drift-1/results", () =>
        HttpResponse.json({ items: [], total: 0, limit: 50, offset: 0 }),
      ),
      http.get("/api/v1/checks/chk-drift-1/history", () =>
        HttpResponse.json({ transitions: [], gaps: [] }),
      ),
      http.patch("/api/v1/checks/chk-drift-1", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        if (typeof body.target === "string") {
          detail = { ...detail, target: body.target, drift: undefined };
        }
        if (body.clear_orphaned === true) {
          detail = { ...detail, orphaned: false };
        }
        return HttpResponse.json(detail);
      }),
    );

    window.history.pushState({}, "", "/checks/chk-drift-1");
    render(<App />);

    expect(await screen.findByText("Target drift detected")).toBeInTheDocument();
    expect(screen.getByText("Orphaned Check")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /update to https:\/\/api\.home\.arpa/i }));
    await waitFor(() =>
      expect(screen.queryByText("Target drift detected")).not.toBeInTheDocument(),
    );

    await user.click(screen.getByRole("button", { name: /dismiss/i }));
    await waitFor(() => expect(screen.queryByText("Orphaned Check")).not.toBeInTheDocument());
  });
});
