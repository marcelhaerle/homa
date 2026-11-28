import { App } from "@/App";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";
import {
  type AutomationPlan,
  type AutomationTarget,
  type JobLogEntry,
  type JobRun,
  server,
} from "./msw";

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

const technitiumTarget: AutomationTarget = {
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
  last_test_status: "ok",
  last_test_message: "Connected to Technitium DNS (2 zones visible).",
  last_sync_status: "drift",
  notes: "Primary internal authoritative DNS",
  created_at: "2026-11-28T09:00:00Z",
  updated_at: "2026-11-28T11:00:00Z",
};

const samplePendingPlan: AutomationPlan = {
  id: "plan-1",
  target_id: "tgt-tech-1",
  target_name: "technitium-primary",
  provider_type: "technitium_dns",
  status: "pending",
  trigger_source: "manual",
  plan_job_run_id: "run-plan-1",
  desired_checksum: "desired-sha-1",
  remote_checksum: "remote-sha-1",
  created_by_name: "Lab Operator",
  created_at: "2026-11-28T11:05:00Z",
  updated_at: "2026-11-28T11:05:00Z",
  plan: {
    has_changes: true,
    has_drift: true,
    desired_checksum: "desired-sha-1",
    remote_checksum: "remote-sha-1",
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
        resource_type: "dns_record",
        resource_key: "homelab.local:wiki.homelab.local:CNAME",
        summary: "Create CNAME wiki.homelab.local → grafana.homelab.local (TTL 300s)",
        after: {
          zone: "homelab.local",
          fqdn: "wiki.homelab.local",
          record_type: "CNAME",
          value: "grafana.homelab.local",
          ttl: 300,
        },
        external_drift: false,
      },
      {
        action: "update",
        resource_type: "dns_record",
        resource_key: "homelab.local:grafana.homelab.local:A",
        summary: "Drift: update A grafana.homelab.local (10.0.10.99 → 10.0.10.20)",
        before: {
          zone: "homelab.local",
          fqdn: "grafana.homelab.local",
          record_type: "A",
          value: "10.0.10.99",
          ttl: 300,
        },
        after: {
          zone: "homelab.local",
          fqdn: "grafana.homelab.local",
          record_type: "A",
          value: "10.0.10.20",
          ttl: 300,
        },
        external_drift: true,
      },
      {
        action: "delete",
        resource_type: "dns_record",
        resource_key: "homelab.local:old.homelab.local:A",
        summary: "Delete A old.homelab.local (10.0.10.50)",
        before: {
          zone: "homelab.local",
          fqdn: "old.homelab.local",
          record_type: "A",
          value: "10.0.10.50",
          ttl: 300,
        },
        external_drift: false,
      },
      {
        action: "no_op",
        resource_type: "dns_record",
        resource_key: "homelab.local:proxmox.homelab.local:A",
        summary: "Unchanged A proxmox.homelab.local → 10.0.10.10 (TTL 300s)",
        before: {
          zone: "homelab.local",
          fqdn: "proxmox.homelab.local",
          record_type: "A",
          value: "10.0.10.10",
          ttl: 300,
        },
        after: {
          zone: "homelab.local",
          fqdn: "proxmox.homelab.local",
          record_type: "A",
          value: "10.0.10.10",
          ttl: 300,
        },
        external_drift: false,
      },
    ],
    unmanaged: [
      {
        action: "unmanaged",
        resource_type: "dns_record",
        resource_key: "homelab.local:router.homelab.local:A",
        summary: "Unmanaged A router.homelab.local → 10.0.10.1 (TTL 300s)",
        before: {
          zone: "homelab.local",
          fqdn: "router.homelab.local",
          record_type: "A",
          value: "10.0.10.1",
          ttl: 300,
        },
        external_drift: false,
      },
    ],
  },
};

const applyRunningJob: JobRun = {
  id: "run-apply-1",
  job_type: "automation_apply",
  status: "running",
  target_type: "automation_target",
  target_id: "tgt-tech-1",
  target_name: "technitium-primary",
  trigger_source: "manual",
  triggered_by_name: "Lab Operator",
  progress_completed: 1,
  progress_total: 3,
  queued_at: "2026-11-28T11:06:00Z",
  started_at: "2026-11-28T11:06:01Z",
  created_at: "2026-11-28T11:06:00Z",
  updated_at: "2026-11-28T11:06:02Z",
};

const applyInitialLogs: JobLogEntry[] = [
  {
    id: 1,
    run_id: "run-apply-1",
    level: "info",
    message: "Applying [1/3]: Delete A old.homelab.local (10.0.10.50)",
    created_at: "2026-11-28T11:06:01Z",
  },
];

describe("Plan & Apply Review Drawer UI", () => {
  it("displays structured Plan diff with drift & unmanaged entries, requires explicit Apply confirmation, and streams live SSE apply logs", async () => {
    // @ts-expect-error install deterministic mock EventSource for SSE streaming test
    globalThis.EventSource = MockEventSource;

    const user = userEvent.setup();
    let currentPlan: AutomationPlan = samplePendingPlan;
    let applyCalled = false;

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: [technitiumTarget],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/automation/targets/:id/plans", () => {
        return HttpResponse.json({
          items: [currentPlan],
          total: 1,
          page: 1,
          page_size: 20,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/automation/plans/:planId", () => {
        return HttpResponse.json(currentPlan);
      }),
      http.post("/api/v1/automation/plans/:planId/apply", () => {
        applyCalled = true;
        currentPlan = {
          ...currentPlan,
          apply_job_run_id: applyRunningJob.id,
        };
        return HttpResponse.json(applyRunningJob, { status: 202 });
      }),
      http.get("/api/v1/jobs/:id", () => {
        return HttpResponse.json({
          run: applyRunningJob,
          logs: applyInitialLogs,
        });
      }),
    );

    render(<App initialPath="/targets" />);
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();
    expect(screen.getByText(/drift detected/i)).toBeInTheDocument();

    // Open Plan & Apply review drawer.
    await user.click(screen.getByRole("button", { name: /plan and apply technitium-primary/i }));
    const drawer = await screen.findByRole("dialog", {
      name: /plan & apply · technitium-primary/i,
    });

    // Structured resource diff rows + drift badge + unmanaged section are visible.
    expect(await within(drawer).findByText("wiki.homelab.local")).toBeInTheDocument();
    expect(within(drawer).getAllByText("grafana.homelab.local").length).toBeGreaterThanOrEqual(1);
    expect(within(drawer).getByText("old.homelab.local")).toBeInTheDocument();
    expect(within(drawer).getByText("10.0.10.99")).toBeInTheDocument();
    expect(within(drawer).getByText("10.0.10.20")).toBeInTheDocument();
    expect(within(drawer).getByText("DRIFT")).toBeInTheDocument();

    // Expand unmanaged records section to inspect untouched router record.
    await user.click(within(drawer).getByRole("button", { name: /unmanaged/i }));
    expect(within(drawer).getByText("router.homelab.local")).toBeInTheDocument();

    // Explicit Apply confirmation flow: first click opens confirmation, second click executes Apply.
    await user.click(within(drawer).getByRole("button", { name: /^apply plan$/i }));
    expect(applyCalled).toBe(false);
    expect(within(drawer).getByText(/apply 3 changes to/i)).toBeInTheDocument();

    await user.click(within(drawer).getByRole("button", { name: /confirm apply/i }));
    await waitFor(() => {
      expect(applyCalled).toBe(true);
    });

    // Live SSE log console subscribes to the apply job run and renders streamed logs + progress.
    expect(
      await within(drawer).findByText(/Applying \[1\/3\]: Delete A old\.homelab\.local/i),
    ).toBeInTheDocument();

    await waitFor(() => {
      expect(
        MockEventSource.instances.some((es) => es.url.includes("/api/v1/jobs/run-apply-1/events")),
      ).toBe(true);
    });
    const applyES = MockEventSource.instances.find((es) =>
      es.url.includes("/api/v1/jobs/run-apply-1/events"),
    );

    act(() => {
      applyES?.emit("log", {
        id: 2,
        run_id: "run-apply-1",
        level: "info",
        message: "Completed [3/3]: Create CNAME wiki.homelab.local → grafana.homelab.local",
        created_at: "2026-11-28T11:06:03Z",
      });
      applyES?.emit("progress", {
        ...applyRunningJob,
        progress_completed: 3,
        progress_total: 3,
      });
      applyES?.emit("status", {
        ...applyRunningJob,
        status: "succeeded",
        progress_completed: 3,
        progress_total: 3,
        finished_at: "2026-11-28T11:06:04Z",
      });
    });

    expect(
      await within(drawer).findByText(/Completed \[3\/3\]: Create CNAME wiki\.homelab\.local/i),
    ).toBeInTheDocument();
    expect(within(drawer).getByText("3 / 3")).toBeInTheDocument();
  });

  it("blocks applying a stale plan with an actionable alert and allows re-running Plan", async () => {
    const user = userEvent.setup();
    let planRunTriggered = false;

    server.use(
      http.get("/api/v1/automation/targets", () => {
        return HttpResponse.json({
          items: [technitiumTarget],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/automation/targets/:id/plans", () => {
        return HttpResponse.json({
          items: [samplePendingPlan],
          total: 1,
          page: 1,
          page_size: 20,
          total_pages: 1,
        });
      }),
      http.post("/api/v1/automation/plans/:planId/apply", () => {
        return HttpResponse.json(
          {
            status: 409,
            title: "Conflict",
            detail:
              "plan is stale: Desired inventory state changed since this plan was generated. Re-run Plan to review updated changes before applying.",
          },
          { status: 409 },
        );
      }),
      http.post("/api/v1/automation/targets/:id/plan", () => {
        planRunTriggered = true;
        return HttpResponse.json(
          {
            id: "run-replan-2",
            job_type: "automation_plan",
            status: "succeeded",
            target_type: "automation_target",
            target_id: "tgt-tech-1",
            target_name: "technitium-primary",
            trigger_source: "manual",
            triggered_by_name: "Lab Operator",
            summary: { plan_id: "plan-1" },
            progress_completed: 3,
            progress_total: 3,
            queued_at: "2026-11-28T11:10:00Z",
            created_at: "2026-11-28T11:10:00Z",
            updated_at: "2026-11-28T11:10:01Z",
          },
          { status: 202 },
        );
      }),
      http.get("/api/v1/jobs/:id", () => {
        return HttpResponse.json({
          run: {
            id: "run-replan-2",
            job_type: "automation_plan",
            status: "succeeded",
            target_type: "automation_target",
            target_id: "tgt-tech-1",
            target_name: "technitium-primary",
            trigger_source: "manual",
            summary: { plan_id: "plan-1" },
            progress_completed: 3,
            progress_total: 3,
            queued_at: "2026-11-28T11:10:00Z",
            created_at: "2026-11-28T11:10:00Z",
            updated_at: "2026-11-28T11:10:01Z",
          },
          logs: [],
        });
      }),
    );

    render(<App initialPath="/targets" />);
    expect(await screen.findByText("technitium-primary")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /plan and apply technitium-primary/i }));
    const drawer = await screen.findByRole("dialog", {
      name: /plan & apply · technitium-primary/i,
    });

    expect(await within(drawer).findByText("wiki.homelab.local")).toBeInTheDocument();
    await user.click(within(drawer).getByRole("button", { name: /^apply plan$/i }));
    await user.click(within(drawer).getByRole("button", { name: /confirm apply/i }));

    // Stale plan rejection banner appears with a Re-run Plan CTA.
    const alert = await within(drawer).findByRole("alert");
    expect(within(alert).getByText(/desired inventory state changed/i)).toBeInTheDocument();

    await user.click(within(alert).getByRole("button", { name: /re-run plan/i }));
    await waitFor(() => {
      expect(planRunTriggered).toBe(true);
    });
  });
});
