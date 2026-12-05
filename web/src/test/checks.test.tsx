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
  interval_seconds: 30,
  timeout_seconds: 10,
  conditions: [
    { field: "status", operator: "eq", value: "200" },
    { field: "response_time_ms", operator: "lt", value: "500" },
  ],
  failure_threshold: 3,
  success_threshold: 2,
  enabled: true,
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
  interval_seconds: 60,
  timeout_seconds: 5,
  conditions: [{ field: "connected", operator: "eq", value: "true" }],
  failure_threshold: 3,
  success_threshold: 2,
  enabled: true,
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
          interval_seconds: Number(body.interval_seconds ?? 60),
          timeout_seconds: Number(body.timeout_seconds ?? 10),
          conditions: (body.conditions as Check["conditions"]) ?? [
            { field: "status", operator: "eq", value: "2xx" },
          ],
          failure_threshold: Number(body.failure_threshold ?? 3),
          success_threshold: Number(body.success_threshold ?? 2),
          enabled: true,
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
});
