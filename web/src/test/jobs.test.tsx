import { App } from "@/App";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";
import { type JobLogEntry, type JobRun, server } from "./msw";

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

const runningJob: JobRun = {
  id: "run-active-1",
  job_type: "automation_apply",
  status: "running",
  target_type: "automation_target",
  target_id: "tgt-tech-1",
  target_name: "technitium-primary",
  trigger_source: "manual",
  triggered_by_name: "Lab Operator",
  progress_completed: 1,
  progress_total: 3,
  queued_at: "2026-11-28T11:00:00Z",
  started_at: "2026-11-28T11:00:01Z",
  created_at: "2026-11-28T11:00:00Z",
  updated_at: "2026-11-28T11:00:02Z",
};

const interruptedJob: JobRun = {
  id: "run-int-2",
  job_type: "network_scan",
  status: "interrupted",
  target_type: "scan_profile",
  target_name: "LAN 10.0.10.0/24",
  trigger_source: "schedule",
  schedule_name: "lan-5m-scan",
  error_message: "Run interrupted by unexpected server restart",
  progress_completed: 12,
  progress_total: 254,
  queued_at: "2026-11-28T10:30:00Z",
  started_at: "2026-11-28T10:30:01Z",
  finished_at: "2026-11-28T10:35:00Z",
  created_at: "2026-11-28T10:30:00Z",
  updated_at: "2026-11-28T10:35:00Z",
};

const succeededJob: JobRun = {
  id: "run-ok-3",
  job_type: "automation_plan",
  status: "succeeded",
  target_type: "automation_target",
  target_name: "caddy-edge",
  trigger_source: "manual",
  triggered_by_name: "Lab Operator",
  summary: { creates: 1, updates: 2 },
  progress_completed: 3,
  progress_total: 3,
  queued_at: "2026-11-28T09:00:00Z",
  started_at: "2026-11-28T09:00:01Z",
  finished_at: "2026-11-28T09:00:04Z",
  created_at: "2026-11-28T09:00:00Z",
  updated_at: "2026-11-28T09:00:04Z",
};

const initialActiveLogs: JobLogEntry[] = [
  {
    id: 10,
    run_id: "run-active-1",
    level: "info",
    message: "Started automation_apply job run.",
    created_at: "2026-11-28T11:00:01Z",
  },
  {
    id: 11,
    run_id: "run-active-1",
    level: "info",
    message: "Creating A record grafana.homelab.local -> 10.0.10.20",
    created_at: "2026-11-28T11:00:02Z",
  },
];

const interruptedLogs: JobLogEntry[] = [
  {
    id: 20,
    run_id: "run-int-2",
    level: "info",
    message: "Scanning 10.0.10.0/24",
    created_at: "2026-11-28T10:30:01Z",
  },
  {
    id: 21,
    run_id: "run-int-2",
    level: "warn",
    message:
      "Run was still in running state at server startup and was automatically transitioned to interrupted.",
    created_at: "2026-11-28T10:35:00Z",
  },
];

describe("Job History UI & Live SSE Log Viewer", () => {
  it("lists past and active runs, filters by type and status, and replays stored logs for completed/interrupted runs", async () => {
    const user = userEvent.setup();
    const allRuns = [runningJob, interruptedJob, succeededJob];

    server.use(
      http.get("/api/v1/jobs/active", () => {
        return HttpResponse.json({
          running: 1,
          queued: 0,
          active_runs: [runningJob],
        });
      }),
      http.get("/api/v1/jobs", ({ request }) => {
        const url = new URL(request.url);
        const status = url.searchParams.get("status") ?? "";
        const jobType = url.searchParams.get("job_type") ?? "";
        const filtered = allRuns.filter(
          (r) => (!status || r.status === status) && (!jobType || r.job_type === jobType),
        );
        return HttpResponse.json({
          items: filtered,
          total: filtered.length,
          page: 1,
          page_size: 25,
          total_pages: filtered.length > 0 ? 1 : 0,
          job_types: ["automation_apply", "automation_plan", "network_scan"],
        });
      }),
      http.get("/api/v1/jobs/:id", ({ params }) => {
        if (params.id === interruptedJob.id) {
          return HttpResponse.json({ run: interruptedJob, logs: interruptedLogs });
        }
        return HttpResponse.json({ run: succeededJob, logs: [] });
      }),
    );

    render(<App initialPath="/jobs" />);

    expect(
      await screen.findByRole("heading", { level: 2, name: /job history/i }),
    ).toBeInTheDocument();
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();
    expect(screen.getByText("LAN 10.0.10.0/24")).toBeInTheDocument();
    expect(screen.getByText("caddy-edge")).toBeInTheDocument();

    // Active job badge in AppShell shows live running job count.
    expect(await screen.findByText(/1 running/i)).toBeInTheDocument();

    // Filter by job_type=automation_plan.
    await user.selectOptions(screen.getByLabelText(/filter by job type/i), "automation_plan");
    await waitFor(() => {
      expect(screen.queryByText("technitium-primary")).not.toBeInTheDocument();
    });
    expect(screen.getByText("caddy-edge")).toBeInTheDocument();

    // Reset job type filter and filter by status=interrupted.
    await user.selectOptions(screen.getByLabelText(/filter by job type/i), "");
    await user.selectOptions(screen.getByLabelText(/filter by status/i), "interrupted");
    await waitFor(() => {
      expect(screen.queryByText("caddy-edge")).not.toBeInTheDocument();
    });
    expect(screen.getByText("LAN 10.0.10.0/24")).toBeInTheDocument();

    // Click the interrupted run to open the detail drawer and inspect replayed audit logs.
    await user.click(screen.getByRole("button", { name: /inspect run lan 10\.0\.10\.0\/24/i }));
    const drawer = await screen.findByRole("dialog", { name: /network scan/i });
    expect(
      await within(drawer).findByText(
        /Run was still in running state at server startup and was automatically transitioned to interrupted\./i,
      ),
    ).toBeInTheDocument();
    expect(within(drawer).getByText(/lan-5m-scan/i)).toBeInTheDocument();
  });

  it("replays initial logs and tails live SSE log, progress, and status events while a run is active", async () => {
    // @ts-expect-error install deterministic mock EventSource for SSE streaming test
    globalThis.EventSource = MockEventSource;

    const user = userEvent.setup();
    server.use(
      http.get("/api/v1/jobs", () => {
        return HttpResponse.json({
          items: [runningJob],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
          job_types: ["automation_apply"],
        });
      }),
      http.get("/api/v1/jobs/active", () => {
        return HttpResponse.json({
          running: 1,
          queued: 0,
          active_runs: [runningJob],
        });
      }),
      http.get("/api/v1/jobs/:id", () => {
        return HttpResponse.json({
          run: runningJob,
          logs: initialActiveLogs,
        });
      }),
    );

    render(<App initialPath="/jobs" />);
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /inspect run technitium-primary/i }));
    const drawer = await screen.findByRole("dialog", { name: /apply/i });

    // Stored initial log line is replayed immediately.
    expect(
      await within(drawer).findByText(
        /Creating A record grafana\.homelab\.local -> 10\.0\.10\.20/i,
      ),
    ).toBeInTheDocument();

    // Wait for EventSource subscription to the active run's SSE endpoint.
    await waitFor(() => {
      expect(
        MockEventSource.instances.some((es) => es.url.includes("/api/v1/jobs/run-active-1/events")),
      ).toBe(true);
    });
    const runES = MockEventSource.instances.find((es) =>
      es.url.includes("/api/v1/jobs/run-active-1/events"),
    );
    expect(runES).toBeDefined();

    // Emit duplicate replayed log id=11 (should deduplicate!) + new live log id=12 + progress + succeeded status.
    act(() => {
      runES?.emit("log", initialActiveLogs[1]);
      runES?.emit("log", {
        id: 12,
        run_id: "run-active-1",
        level: "info",
        message: "Verified Technitium DNS zone reload complete.",
        created_at: "2026-11-28T11:00:03Z",
      });
      runES?.emit("progress", {
        ...runningJob,
        progress_completed: 3,
        progress_total: 3,
      });
      runES?.emit("status", {
        ...runningJob,
        status: "succeeded",
        progress_completed: 3,
        progress_total: 3,
        finished_at: "2026-11-28T11:00:04Z",
      });
    });

    expect(
      await within(drawer).findByText(/Verified Technitium DNS zone reload complete\./i),
    ).toBeInTheDocument();
    // Deduplication check: log id=11 appears exactly once.
    expect(
      within(drawer).getAllByText(/Creating A record grafana\.homelab\.local -> 10\.0\.10\.20/i),
    ).toHaveLength(1);
    expect(within(drawer).getByText("3 / 3")).toBeInTheDocument();
    expect(within(drawer).getByText(/succeeded/i)).toBeInTheDocument();

    // Closing the drawer cleans up the EventSource.
    await user.click(within(drawer).getByRole("button", { name: /close drawer/i }));
    await waitFor(() => {
      expect(runES?.closed).toBe(true);
    });
  });
});
