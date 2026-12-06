import { UtilizationBar } from "@/components/ipam/UtilizationBar";
import { JobDetailDrawer } from "@/components/jobs/JobDetailDrawer";
import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type JobRun, fetchSystemHealth, getDashboardSummary } from "@/lib/api/client";
import { formatShortTimestamp, syncStatusLabel, syncStatusTone } from "@/lib/automation";
import { formatCheckType } from "@/lib/checks";
import {
  formatJobDuration,
  formatJobStatus,
  formatJobTriggerActor,
  formatJobType,
  formatTimestamp,
  jobStatusTone,
} from "@/lib/jobs";
import { useGlobalJobsSSE } from "@/lib/useGlobalJobsSSE";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ArrowRight, RefreshCw } from "lucide-react";
import { useState } from "react";

function resolveAutomationHeadline(automation?: {
  total_targets: number;
  in_sync_count: number;
  drift_count: number;
  error_count: number;
}): { tone: "ok" | "warn" | "err" | "neutral"; label: string } {
  if (!automation || automation.total_targets === 0) {
    return { tone: "neutral", label: "No targets" };
  }
  if (automation.error_count > 0) {
    return { tone: "err", label: `${automation.error_count} error` };
  }
  if (automation.drift_count > 0) {
    return { tone: "warn", label: `${automation.drift_count} drift` };
  }
  if (automation.in_sync_count === automation.total_targets) {
    return { tone: "ok", label: "All in sync" };
  }
  return { tone: "neutral", label: `${automation.in_sync_count} synced` };
}

export function OverviewPage() {
  const [selectedJob, setSelectedJob] = useState<JobRun | null>(null);
  const { connected: sseConnected } = useGlobalJobsSSE(true);

  const dashboardQuery = useQuery({
    queryKey: ["dashboard", "summary"],
    queryFn: getDashboardSummary,
    retry: false,
  });

  const healthQuery = useQuery({
    queryKey: ["system", "health"],
    queryFn: fetchSystemHealth,
    retry: false,
  });

  const isRefreshing = dashboardQuery.isFetching || healthQuery.isFetching;
  const handleRefresh = () => {
    void dashboardQuery.refetch();
    void healthQuery.refetch();
  };

  const summary = dashboardQuery.data;
  const health = healthQuery.data;
  const subnets = summary?.subnets ?? [];
  const targets = summary?.automation.targets ?? [];
  const recentJobs = summary?.recent_jobs ?? [];
  const checksSummary = summary?.checks;
  const unhealthyChecks = checksSummary?.unhealthy_checks ?? [];

  const automationHeadline = resolveAutomationHeadline(summary?.automation);

  return (
    <div className="space-y-8">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Operations Overview
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">Home Dashboard</h2>
        </div>

        <div className="flex items-center gap-3">
          {sseConnected && (
            <StatusIndicator
              tone="ok"
              label="Live SSE"
              className="font-mono text-[11px] text-ink-muted"
            />
          )}
          <Button variant="secondary" size="sm" onClick={handleRefresh} disabled={isRefreshing}>
            <RefreshCw size={16} strokeWidth={1.5} className={isRefreshing ? "animate-spin" : ""} />
            <span>Refresh</span>
          </Button>
        </div>
      </section>

      {dashboardQuery.isLoading && (
        <section aria-label="Loading operational dashboard" className="space-y-6">
          <div className="grid grid-cols-1 gap-6 sm:grid-cols-2 xl:grid-cols-4">
            <div className="h-28 animate-pulse bg-surface" />
            <div className="h-28 animate-pulse bg-surface" />
            <div className="h-28 animate-pulse bg-surface" />
            <div className="h-28 animate-pulse bg-surface" />
          </div>
          <div className="h-44 animate-pulse bg-surface" />
        </section>
      )}

      {dashboardQuery.isError && (
        <section
          role="alert"
          className="space-y-3 border-l-2 border-status-err bg-surface px-5 py-4"
        >
          <StatusIndicator
            tone="err"
            label="Operational summary unavailable"
            className="font-medium"
          />
          <p className="text-[13px] text-ink-muted">
            {dashboardQuery.error instanceof Error
              ? dashboardQuery.error.message
              : "Failed to load dashboard metrics."}
          </p>
        </section>
      )}

      {summary && (
        <>
          {/* Top KPI Summary Strip */}
          <section
            aria-label="Lab health summary"
            className="grid grid-cols-1 gap-6 sm:grid-cols-2 xl:grid-cols-4"
          >
            {/* Node Health */}
            <Link
              to="/nodes"
              className="group block space-y-3 bg-surface px-5 py-4 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Node Health
                </span>
                <ArrowRight
                  size={16}
                  strokeWidth={1.5}
                  className="text-ink-subtle transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-ink"
                />
              </div>
              <div className="flex items-baseline gap-2">
                <span className="font-mono text-2xl font-semibold tabular-nums text-ink">
                  {summary.nodes.total}
                </span>
                <span className="text-[12px] text-ink-muted">total nodes</span>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] tabular-nums">
                <StatusIndicator tone="ok" label={`${summary.nodes.online} online`} />
                <StatusIndicator
                  tone={summary.nodes.offline > 0 ? "err" : "neutral"}
                  label={`${summary.nodes.offline} offline`}
                />
                {summary.nodes.unknown > 0 && (
                  <span className="text-ink-subtle">{summary.nodes.unknown} unseen</span>
                )}
              </div>
            </Link>

            {/* Discovery Inbox */}
            <Link
              to="/inbox"
              className="group block space-y-3 bg-surface px-5 py-4 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Discovery Inbox
                </span>
                {summary.discovery.pending_count > 0 ? (
                  <span className="bg-status-warn/15 px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-status-warn">
                    {summary.discovery.pending_count} pending
                  </span>
                ) : (
                  <ArrowRight
                    size={16}
                    strokeWidth={1.5}
                    className="text-ink-subtle transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-ink"
                  />
                )}
              </div>
              <div className="flex items-baseline gap-2">
                <span className="font-mono text-2xl font-semibold tabular-nums text-ink">
                  {summary.discovery.pending_count}
                </span>
                <span className="text-[12px] text-ink-muted">awaiting triage</span>
              </div>
              <div className="flex items-center justify-between gap-2 text-[12px]">
                <StatusIndicator
                  tone={summary.discovery.pending_count > 0 ? "warn" : "ok"}
                  label={
                    summary.discovery.pending_count > 0 ? "Triage new findings" : "Inbox clear"
                  }
                />
                {summary.discovery.last_scan && (
                  <span className="truncate font-mono text-[11px] text-ink-subtle">
                    {summary.discovery.last_scan.profile_name}
                  </span>
                )}
              </div>
            </Link>

            {/* Automation Sync */}
            <Link
              to="/targets"
              className="group block space-y-3 bg-surface px-5 py-4 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Automation Targets
                </span>
                <ArrowRight
                  size={16}
                  strokeWidth={1.5}
                  className="text-ink-subtle transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-ink"
                />
              </div>
              <div className="flex items-baseline gap-2">
                <span className="font-mono text-2xl font-semibold tabular-nums text-ink">
                  {summary.automation.total_targets}
                </span>
                <span className="text-[12px] text-ink-muted">configured</span>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] tabular-nums">
                <StatusIndicator tone={automationHeadline.tone} label={automationHeadline.label} />
                {summary.automation.drift_count > 0 && summary.automation.error_count > 0 && (
                  <span className="text-status-warn">{summary.automation.drift_count} drift</span>
                )}
              </div>
            </Link>

            {/* Services & Active Jobs */}
            <Link
              to="/services"
              className="group block space-y-3 bg-surface px-5 py-4 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Services & Jobs
                </span>
                <ArrowRight
                  size={16}
                  strokeWidth={1.5}
                  className="text-ink-subtle transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-ink"
                />
              </div>
              <div className="flex items-baseline gap-2">
                <span className="font-mono text-2xl font-semibold tabular-nums text-ink">
                  {summary.services.total}
                </span>
                <span className="text-[12px] text-ink-muted">services</span>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] tabular-nums">
                <StatusIndicator tone="ok" label={`${summary.services.online} online`} />
                {summary.active_jobs.running > 0 ? (
                  <StatusIndicator
                    tone="warn"
                    label={`${summary.active_jobs.running} active job(s)`}
                  />
                ) : (
                  <span className="text-ink-subtle">Runner idle</span>
                )}
              </div>
            </Link>
          </section>

          {/* Monitoring Health Tile */}
          {checksSummary && (
            <section aria-label="Monitoring Health" className="space-y-4">
              <div className="flex items-baseline justify-between gap-4">
                <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
                  Monitoring Health
                </h3>
                <Link
                  to="/checks"
                  className="text-[12px] text-ink-muted transition-colors duration-150 hover:text-ink"
                >
                  View all checks
                </Link>
              </div>

              <div className="bg-surface px-5 py-4 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-4">
                  <div className="flex items-baseline gap-2">
                    <span className="font-mono text-2xl font-semibold tabular-nums text-ink">
                      {checksSummary.total}
                    </span>
                    <span className="text-[12px] text-ink-muted">checks</span>
                  </div>

                  <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[13px] tabular-nums">
                    <StatusIndicator tone="ok" label={`${checksSummary.healthy} Healthy`} />
                    <StatusIndicator
                      tone={checksSummary.unhealthy > 0 ? "err" : "neutral"}
                      label={`${checksSummary.unhealthy} Unhealthy`}
                    />
                    <StatusIndicator
                      tone={checksSummary.paused > 0 ? "warn" : "neutral"}
                      label={`${checksSummary.paused} Paused`}
                    />
                    {checksSummary.unknown > 0 && (
                      <StatusIndicator tone="neutral" label={`${checksSummary.unknown} Unknown`} />
                    )}
                  </div>
                </div>

                {checksSummary.total === 0 ? (
                  <div className="bg-canvas px-4 py-3 space-y-1.5">
                    <p className="text-[13px] font-medium text-ink">No Checks configured yet</p>
                    <p className="text-[12px] text-ink-muted">
                      Add HTTP, TCP, DNS, ICMP, or TLS Checks to monitor your homelab inventory.
                    </p>
                    <div className="pt-0.5">
                      <Link
                        to="/checks"
                        className="inline-flex items-center gap-1.5 text-[12px] font-medium text-accent hover:underline"
                      >
                        <span>Configure Checks</span>
                        <ArrowRight size={16} strokeWidth={1.5} />
                      </Link>
                    </div>
                  </div>
                ) : unhealthyChecks.length === 0 ? (
                  <p className="text-[12px] text-ink-muted">No Unhealthy Checks right now.</p>
                ) : (
                  <div className="space-y-2">
                    <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                      Currently Unhealthy
                    </p>
                    <div className="space-y-1.5">
                      {unhealthyChecks.map((chk) => (
                        <Link
                          key={chk.id}
                          to="/checks/$checkId"
                          params={{ checkId: chk.id }}
                          className="group flex flex-wrap items-center justify-between gap-3 bg-canvas px-3.5 py-2.5 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                        >
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex flex-wrap items-center gap-2">
                              <StatusIndicator
                                tone="err"
                                label={chk.name}
                                className="font-medium text-ink"
                              />
                              <span className="bg-surface px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-muted">
                                {formatCheckType(chk.type)}
                              </span>
                              {chk.entity_label && (
                                <span className="text-[12px] text-ink-muted">
                                  {chk.entity_label}
                                </span>
                              )}
                            </div>
                            <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px]">
                              <span className="truncate font-mono text-ink-subtle">
                                {chk.target}
                              </span>
                              {chk.last_error && (
                                <span className="truncate text-status-err">{chk.last_error}</span>
                              )}
                            </div>
                          </div>
                          <ArrowRight
                            size={16}
                            strokeWidth={1.5}
                            className="shrink-0 text-ink-subtle transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-ink"
                          />
                        </Link>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            </section>
          )}

          {/* Main Operational Panels: Subnet IPAM Utilization + Automation Target Cards */}
          <section className="grid grid-cols-1 gap-8 xl:grid-cols-12">
            {/* Subnet IPAM Utilization */}
            <div className="space-y-4 xl:col-span-7">
              <div className="flex items-baseline justify-between gap-4">
                <div>
                  <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
                    Subnet IPAM Utilization
                  </h3>
                </div>
                <Link
                  to="/networks"
                  className="text-[12px] text-ink-muted transition-colors duration-150 hover:text-ink"
                >
                  View all networks
                </Link>
              </div>

              {subnets.length === 0 ? (
                <div className="bg-surface px-5 py-6 space-y-2">
                  <p className="text-[13px] font-medium text-ink">No subnets defined yet</p>
                  <p className="text-[12px] text-ink-muted">
                    Add your homelab VLANs and CIDR prefixes to track IP allocations and pool
                    utilization.
                  </p>
                  <div className="pt-1">
                    <Link
                      to="/networks"
                      className="inline-flex items-center gap-1.5 text-[12px] font-medium text-accent hover:underline"
                    >
                      <span>Configure Networks & IPAM</span>
                      <ArrowRight size={16} strokeWidth={1.5} />
                    </Link>
                  </div>
                </div>
              ) : (
                <div className="space-y-2">
                  {subnets.map((subnet) => (
                    <Link
                      key={subnet.id}
                      to="/networks/$subnetId"
                      params={{ subnetId: subnet.id }}
                      className="grid grid-cols-1 items-center gap-3 bg-surface px-4 py-3 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent sm:grid-cols-12"
                    >
                      <div className="min-w-0 space-y-0.5 sm:col-span-6">
                        <div className="flex items-center gap-2">
                          <span className="truncate text-[13px] font-medium text-ink">
                            {subnet.name}
                          </span>
                          {subnet.vlan_id !== undefined && subnet.vlan_id !== null && (
                            <span className="bg-elevated px-1.5 py-0.5 font-mono text-[10px] tabular-nums text-ink-muted">
                              VLAN {subnet.vlan_id}
                            </span>
                          )}
                        </div>
                        <div className="font-mono text-[12px] text-ink-subtle">{subnet.cidr}</div>
                      </div>
                      <div className="sm:col-span-6">
                        <UtilizationBar utilization={subnet.utilization} className="w-full" />
                      </div>
                    </Link>
                  ))}
                </div>
              )}
            </div>

            {/* Automation Target Status Cards */}
            <div className="space-y-4 xl:col-span-5">
              <div className="flex items-baseline justify-between gap-4">
                <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
                  Automation Target Sync & Drift
                </h3>
                <Link
                  to="/targets"
                  className="text-[12px] text-ink-muted transition-colors duration-150 hover:text-ink"
                >
                  Manage targets
                </Link>
              </div>

              {targets.length === 0 ? (
                <div className="bg-surface px-5 py-6 space-y-2">
                  <p className="text-[13px] font-medium text-ink">No automation targets yet</p>
                  <p className="text-[12px] text-ink-muted">
                    Connect Technitium DNS or Caddy to preview diffs and reconcile desired state.
                  </p>
                  <div className="pt-1">
                    <Link
                      to="/targets"
                      className="inline-flex items-center gap-1.5 text-[12px] font-medium text-accent hover:underline"
                    >
                      <span>Add Automation Target</span>
                      <ArrowRight size={16} strokeWidth={1.5} />
                    </Link>
                  </div>
                </div>
              ) : (
                <div className="space-y-2">
                  {targets.map((target) => (
                    <Link
                      key={target.id}
                      to="/targets"
                      className="block space-y-2 bg-surface px-4 py-3 transition-colors duration-150 hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                    >
                      <div className="flex items-center justify-between gap-3">
                        <div className="min-w-0 flex items-center gap-2">
                          <span className="truncate text-[13px] font-medium text-ink">
                            {target.name}
                          </span>
                          {target.auto_sync && (
                            <span className="bg-elevated px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-muted">
                              Auto-Sync
                            </span>
                          )}
                          {!target.enabled && (
                            <span className="bg-elevated px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-subtle">
                              Disabled
                            </span>
                          )}
                        </div>
                        <StatusIndicator
                          tone={syncStatusTone(target.last_sync_status)}
                          label={syncStatusLabel(target.last_sync_status)}
                          className="shrink-0 text-[12px] font-medium"
                        />
                      </div>
                      <div className="flex items-center justify-between gap-2 text-[11px] text-ink-subtle">
                        <span>{target.provider_display_name}</span>
                        <span className="font-mono tabular-nums">
                          {target.last_synced_at
                            ? `Synced ${formatShortTimestamp(target.last_synced_at)}`
                            : "Not synced yet"}
                        </span>
                      </div>
                    </Link>
                  ))}
                </div>
              )}
            </div>
          </section>

          {/* Recent Job History Activity */}
          <section className="space-y-4">
            <div className="flex items-baseline justify-between gap-4">
              <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
                Recent Job History
              </h3>
              <Link
                to="/jobs"
                className="text-[12px] text-ink-muted transition-colors duration-150 hover:text-ink"
              >
                View all jobs
              </Link>
            </div>

            {recentJobs.length === 0 ? (
              <div className="bg-surface px-5 py-6">
                <p className="text-[13px] text-ink-muted">
                  No scans, plans, or applies have run yet. Trigger a network scan or automation
                  Plan to view live activity here.
                </p>
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-[13px]">
                  <thead className="sticky top-0 z-10">
                    <tr className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle">
                      <th className="h-9 px-3 font-medium">Job</th>
                      <th className="h-9 px-3 font-medium">Target</th>
                      <th className="h-9 px-3 font-medium">Status</th>
                      <th className="h-9 px-3 font-medium">Triggered By</th>
                      <th className="h-9 px-3 font-medium">Duration</th>
                      <th className="h-9 px-3 text-right font-medium">Started</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentJobs.map((run) => (
                      <tr
                        key={run.id}
                        tabIndex={0}
                        onClick={() => setSelectedJob(run)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            setSelectedJob(run);
                          }
                        }}
                        className="h-10 cursor-pointer border-b border-hairline transition-colors duration-150 hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-accent"
                      >
                        <td className="px-3 font-medium text-ink">{formatJobType(run.job_type)}</td>
                        <td className="px-3 text-ink-muted">{run.target_name || "—"}</td>
                        <td className="px-3">
                          <StatusIndicator
                            tone={jobStatusTone(run.status)}
                            label={formatJobStatus(run.status)}
                          />
                        </td>
                        <td className="px-3 text-[12px] text-ink-muted">
                          {formatJobTriggerActor(run)}
                        </td>
                        <td className="px-3 font-mono text-[12px] tabular-nums text-ink-muted">
                          {formatJobDuration(run.started_at, run.finished_at)}
                        </td>
                        <td className="px-3 text-right font-mono text-[12px] tabular-nums text-ink-subtle">
                          {formatTimestamp(run.started_at ?? run.created_at)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      )}

      {/* Control Plane System Health Strip */}
      <section className="space-y-4">
        <div className="flex items-baseline justify-between gap-4">
          <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
            Control Plane Health
          </h3>
          {health && (
            <span className="font-mono text-[11px] tabular-nums text-ink-subtle">
              {health.timestamp}
            </span>
          )}
        </div>

        {healthQuery.isError && (
          <div className="space-y-3 border-l-2 border-status-err bg-surface px-5 py-4">
            <StatusIndicator tone="err" label="System unreachable" className="font-medium" />
            <p className="text-[13px] text-ink-muted">
              {healthQuery.error instanceof Error
                ? healthQuery.error.message
                : "Could not reach Homa backend."}
            </p>
            <div>
              <Button variant="primary" size="sm" onClick={() => void healthQuery.refetch()}>
                Retry connection
              </Button>
            </div>
          </div>
        )}

        {health && (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <div className="space-y-1 bg-surface px-4 py-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                API Server
              </div>
              <StatusIndicator
                tone={health.status === "ok" ? "ok" : "err"}
                label={health.status === "ok" ? "Operational" : health.status}
                className="text-[13px] font-medium"
              />
            </div>

            <div className="space-y-1 bg-surface px-4 py-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Build Version
              </div>
              <div className="font-mono text-[13px] tabular-nums text-ink">{health.version}</div>
            </div>

            <div className="space-y-1 bg-surface px-4 py-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Database Engine
              </div>
              <div className="flex items-baseline gap-2 font-mono text-[13px] text-ink">
                <span>{health.database.driver}</span>
                <span className="text-[12px] text-ink-muted">{health.database.journal_mode}</span>
              </div>
            </div>

            <div className="space-y-1 bg-surface px-4 py-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Schema Migration
              </div>
              <div className="font-mono text-[13px] tabular-nums text-ink">
                v{health.database.schema_version}
              </div>
            </div>
          </div>
        )}
      </section>

      <JobDetailDrawer
        runId={selectedJob?.id ?? null}
        initialRun={selectedJob}
        onClose={() => setSelectedJob(null)}
      />
    </div>
  );
}
