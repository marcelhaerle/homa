import { App } from "@/App";
import type { Check, CheckMetrics, CheckRetentionSettings } from "@/lib/api/client";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

const checkWithMetricsFixture: Check = {
  id: "chk-metrics-1",
  name: "Core Reverse Proxy",
  type: "http",
  target: "https://proxy.homelab.local/health",
  http_method: "GET",
  verify_tls: true,
  interval_seconds: 60,
  timeout_seconds: 10,
  conditions: [{ field: "status", operator: "eq", value: "200" }],
  failure_threshold: 3,
  success_threshold: 2,
  reminder_interval_seconds: 0,
  enabled: true,
  orphaned: false,
  health: "healthy",
  consecutive_failures: 0,
  consecutive_successes: 10,
  last_run_at: "2026-12-05T12:00:00Z",
  last_response_time_ms: 34,
  last_passed: true,
  uptime: {
    uptime_24h: 100,
    uptime_7d: 99.5,
    uptime_30d: 98.25,
  },
  sparkline: [
    { timestamp: "2026-12-05T10:00:00Z", response_time_ms: 28, passed: true },
    { timestamp: "2026-12-05T11:00:00Z", response_time_ms: 45, passed: true },
    { timestamp: "2026-12-05T12:00:00Z", response_time_ms: 34, passed: true },
  ],
  created_at: "2026-11-01T10:00:00Z",
  updated_at: "2026-12-05T12:00:00Z",
};

const metrics24hFixture: CheckMetrics = {
  check_id: "chk-metrics-1",
  window: "24h",
  uptime_24h: {
    window: "24h",
    uptime_percent: 100,
    total_count: 24,
    passed_count: 24,
    failed_count: 0,
    gap_seconds: 7200,
  },
  uptime_7d: {
    window: "7d",
    uptime_percent: 99.5,
    total_count: 200,
    passed_count: 199,
    failed_count: 1,
    gap_seconds: 7200,
  },
  uptime_30d: {
    window: "30d",
    uptime_percent: 98.25,
    total_count: 800,
    passed_count: 786,
    failed_count: 14,
    gap_seconds: 14400,
  },
  min_response_time_ms: 22,
  avg_response_time_ms: 35.5,
  max_response_time_ms: 58,
  latency_points: [
    {
      timestamp: "2026-12-05T10:00:00Z",
      min_response_time_ms: 22,
      avg_response_time_ms: 28,
      max_response_time_ms: 32,
      total_count: 1,
      passed_count: 1,
      pass_rate: 1,
      source: "raw",
    },
    {
      timestamp: "2026-12-05T11:00:00Z",
      min_response_time_ms: 40,
      avg_response_time_ms: 45,
      max_response_time_ms: 58,
      total_count: 1,
      passed_count: 1,
      pass_rate: 1,
      source: "raw",
    },
  ],
};

const metrics30dFixture: CheckMetrics = {
  ...metrics24hFixture,
  window: "30d",
  min_response_time_ms: 18,
  avg_response_time_ms: 41.2,
  max_response_time_ms: 190,
  latency_points: [
    {
      timestamp: "2026-11-15T10:00:00Z",
      min_response_time_ms: 18,
      avg_response_time_ms: 62,
      max_response_time_ms: 190,
      total_count: 60,
      passed_count: 58,
      pass_rate: 0.9667,
      source: "rollup",
    },
    {
      timestamp: "2026-12-05T11:00:00Z",
      min_response_time_ms: 22,
      avg_response_time_ms: 35,
      max_response_time_ms: 58,
      total_count: 24,
      passed_count: 24,
      pass_rate: 1,
      source: "raw",
    },
  ],
};

describe("Checks uptime charts, sparklines, and retention settings", () => {
  it("renders 24h/7d/30d uptime and response-time sparkline on Checks list and detail pages", async () => {
    const user = userEvent.setup();
    const requestedWindows: string[] = [];

    server.use(
      http.get("/api/v1/checks", () =>
        HttpResponse.json({
          items: [checkWithMetricsFixture],
          total: 1,
          page: 1,
          page_size: 100,
        }),
      ),
      http.get("/api/v1/checks/chk-metrics-1", () => HttpResponse.json(checkWithMetricsFixture)),
      http.get("/api/v1/checks/chk-metrics-1/results", () =>
        HttpResponse.json({ items: [], total: 0 }),
      ),
      http.get("/api/v1/checks/chk-metrics-1/history", () =>
        HttpResponse.json({ transitions: [], gaps: [] }),
      ),
      http.get("/api/v1/checks/chk-metrics-1/metrics", ({ request }) => {
        const win = new URL(request.url).searchParams.get("window") ?? "24h";
        requestedWindows.push(win);
        return HttpResponse.json(win === "30d" ? metrics30dFixture : metrics24hFixture);
      }),
    );

    window.history.pushState({}, "", "/checks");
    render(<App />);

    // Checks overview table shows 24h/7d/30d uptime and sparkline SVG.
    expect(await screen.findByText("Core Reverse Proxy")).toBeInTheDocument();
    expect(screen.getByText("100%")).toBeInTheDocument();
    expect(screen.getByText("99.5%")).toBeInTheDocument();
    expect(screen.getByText("98.25%")).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "Core Reverse Proxy response time sparkline" }),
    ).toBeInTheDocument();

    // Navigate to Check detail page.
    await user.click(screen.getByRole("link", { name: "Core Reverse Proxy" }));

    expect(await screen.findByText("Uptime & Response Time")).toBeInTheDocument();
    expect(screen.getByText("24 / 24 runs passed · excl. 2h gap")).toBeInTheDocument();
    expect(screen.getByText("199 / 200 runs passed · excl. 2h gap")).toBeInTheDocument();
    expect(screen.getByText("786 / 800 runs passed · excl. 4h gap")).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "Core Reverse Proxy 24h response time chart" }),
    ).toBeInTheDocument();

    // Switch latency chart window to 30d (uses hourly rollups).
    await user.click(screen.getByRole("button", { name: "30d" }));

    await waitFor(() => {
      expect(requestedWindows).toContain("30d");
    });
    expect(
      await screen.findByRole("img", { name: "Core Reverse Proxy 30d response time chart" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Includes hourly rolled-up aggregates for periods beyond the raw retention window.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("190ms")).toBeInTheDocument();
  });

  it("manages Check Result retention settings and triggers rollup/prune maintenance in Settings", async () => {
    const user = userEvent.setup();
    let retention: CheckRetentionSettings = {
      raw_retention_hours: 48,
      rollup_retention_days: 90,
      rollups_enabled: true,
    };
    let lastPatchBody: Record<string, unknown> | null = null;
    let maintenanceRuns = 0;

    server.use(
      http.get("/api/v1/checks/retention", () => HttpResponse.json(retention)),
      http.patch("/api/v1/checks/retention", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        lastPatchBody = body;
        retention = {
          raw_retention_hours: Number(body.raw_retention_hours ?? retention.raw_retention_hours),
          rollup_retention_days: Number(
            body.rollup_retention_days ?? retention.rollup_retention_days,
          ),
          rollups_enabled: Boolean(body.rollups_enabled ?? retention.rollups_enabled),
          updated_at: "2026-12-05T12:15:00Z",
        };
        return HttpResponse.json(retention);
      }),
      http.post("/api/v1/checks/retention/run", () => {
        maintenanceRuns++;
        return HttpResponse.json({
          rolled_up_buckets: 3,
          pruned_raw_results: 42,
          pruned_rollups: 1,
          ran_at: "2026-12-05T12:16:00Z",
        });
      }),
    );

    window.history.pushState({}, "", "/settings");
    render(<App />);

    // Open Monitoring tab in Settings.
    const monitoringTab = await screen.findByRole("tab", { name: "Monitoring" });
    await user.click(monitoringTab);

    const rawInput = await screen.findByLabelText("Raw Check Results retention (hours)");
    const rollupCheckbox = screen.getByLabelText(/Enable hourly rollups/i);
    const rollupDaysInput = screen.getByLabelText("Hourly rollup retention (days)");

    expect(rawInput).toHaveValue(48);
    expect(rollupCheckbox).toBeChecked();
    expect(rollupDaysInput).toHaveValue(90);

    // Change raw window to 24h, rollup window to 30d, and turn rollups off.
    await user.clear(rawInput);
    await user.type(rawInput, "24");
    await user.clear(rollupDaysInput);
    await user.type(rollupDaysInput, "30");
    await user.click(rollupCheckbox);
    expect(rollupCheckbox).not.toBeChecked();
    expect(rollupDaysInput).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Save Retention Settings" }));

    expect(await screen.findByText("Retention settings saved.")).toBeInTheDocument();
    expect(lastPatchBody).toEqual({
      raw_retention_hours: 24,
      rollup_retention_days: 30,
      rollups_enabled: false,
    });

    // Trigger immediate rollup & prune pass.
    await user.click(screen.getByRole("button", { name: "Run Rollup & Prune Now" }));
    expect(
      await screen.findByText(
        /3 hourly bucket\(s\) rolled up, 42 raw result\(s\) pruned, 1 rollup\(s\) pruned/i,
      ),
    ).toBeInTheDocument();
    expect(maintenanceRuns).toBe(1);
  });
});
