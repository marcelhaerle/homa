import { CaddyfileDiffViewer } from "@/components/automation/CaddyfileDiffViewer";
import { JobLogConsole } from "@/components/jobs/JobLogConsole";
import { JobProgressBar } from "@/components/jobs/JobProgressBar";
import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  APIError,
  type AutomationPlan,
  type AutomationTarget,
  type JobRun,
  type ResourceChange,
  applyAutomationPlan,
  listAutomationPlans,
  triggerAutomationPlan,
} from "@/lib/api/client";
import { formatShortTimestamp, planStatusLabel, planStatusTone } from "@/lib/automation";
import { formatJobStatus, isActiveJobStatus, jobStatusTone } from "@/lib/jobs";
import { useJobRunStream } from "@/lib/useJobRunStream";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, ChevronRight, Play, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";

interface PlanApplyDrawerProps {
  open: boolean;
  target: AutomationTarget | null;
  onClose: () => void;
}

function fieldStr(obj: Record<string, unknown> | undefined, key: string): string {
  if (!obj) {
    return "";
  }
  const val = obj[key];
  return typeof val === "string" || typeof val === "number" ? String(val) : "";
}

function changeActionMeta(action: string): {
  glyph: string;
  barClass: string;
  glyphClass: string;
} {
  switch (action) {
    case "create":
      return {
        glyph: "+",
        barClass: "border-l-[3px] border-status-ok",
        glyphClass: "text-status-ok",
      };
    case "update":
      return {
        glyph: "~",
        barClass: "border-l-[3px] border-status-warn",
        glyphClass: "text-status-warn",
      };
    case "delete":
      return {
        glyph: "-",
        barClass: "border-l-[3px] border-status-err",
        glyphClass: "text-status-err",
      };
    default:
      return {
        glyph: "·",
        barClass: "border-l-[3px] border-hairline",
        glyphClass: "text-ink-subtle",
      };
  }
}

export function PlanDiffRow({ change }: { change: ResourceChange }) {
  const meta = changeActionMeta(change.action);
  const isProxyRoute = change.resource_type === "proxy_route";
  const recordType =
    fieldStr(change.after, "record_type") || fieldStr(change.before, "record_type");
  const tlsMode = fieldStr(change.after, "tls_mode") || fieldStr(change.before, "tls_mode");
  const badge = recordType || (isProxyRoute && tlsMode ? `TLS ${tlsMode}` : "");

  const resourceLabel =
    fieldStr(change.after, "fqdn") ||
    fieldStr(change.before, "fqdn") ||
    fieldStr(change.after, "hostname") ||
    fieldStr(change.before, "hostname");
  const beforeVal = fieldStr(change.before, "value") || fieldStr(change.before, "upstream");
  const afterVal = fieldStr(change.after, "value") || fieldStr(change.after, "upstream");
  const beforeTTL = fieldStr(change.before, "ttl");
  const afterTTL = fieldStr(change.after, "ttl");
  const beforeTLS = fieldStr(change.before, "tls_mode");
  const afterTLS = fieldStr(change.after, "tls_mode");

  return (
    <div className={cn("bg-surface px-3.5 py-2.5", meta.barClass)}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 font-mono text-[12px]">
          <span className={cn("w-3 font-semibold", meta.glyphClass)}>{meta.glyph}</span>
          {badge && (
            <span className="bg-canvas px-1.5 py-0.5 text-[11px] text-ink-muted">{badge}</span>
          )}
          <span className="font-medium text-ink">{resourceLabel || change.resource_key}</span>
        </div>

        {change.external_drift && (
          <span className="bg-canvas px-1.5 py-0.5 font-mono text-[11px] font-medium text-status-warn">
            DRIFT
          </span>
        )}
      </div>

      <div className="mt-1.5 pl-5 font-mono text-[12px] text-ink-muted">
        {change.action === "create" && (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-status-ok">{afterVal || change.summary}</span>
            {afterTTL && <span className="text-[11px] text-ink-subtle">TTL {afterTTL}s</span>}
          </div>
        )}
        {change.action === "delete" && (
          <div className="flex flex-wrap items-center gap-2">
            <span className="line-through text-status-err">{beforeVal || change.summary}</span>
            <span className="text-[11px] text-ink-subtle">→ removed</span>
          </div>
        )}
        {change.action === "update" && (
          <div className="flex flex-wrap items-center gap-2">
            {beforeVal || afterVal ? (
              <>
                <span className="text-ink-subtle">{beforeVal}</span>
                {beforeTTL && beforeTTL !== afterTTL && (
                  <span className="text-[11px] text-ink-subtle">({beforeTTL}s)</span>
                )}
                {beforeTLS && afterTLS && beforeTLS !== afterTLS && (
                  <span className="text-[11px] text-ink-subtle">(TLS {beforeTLS})</span>
                )}
                <span className="text-ink-subtle">→</span>
                <span className="text-status-warn">{afterVal}</span>
                {afterTTL && <span className="text-[11px] text-ink-subtle">(TTL {afterTTL}s)</span>}
                {beforeTLS && afterTLS && beforeTLS !== afterTLS && (
                  <span className="text-[11px] text-ink-subtle">(TLS {afterTLS})</span>
                )}
              </>
            ) : (
              <span className="text-status-warn">{change.summary}</span>
            )}
          </div>
        )}
        {(change.action === "no_op" || change.action === "unmanaged") && (
          <div className="flex flex-wrap items-center gap-2">
            <span>{beforeVal || afterVal || change.summary}</span>
            {(beforeTTL || afterTTL) && (
              <span className="text-[11px] text-ink-subtle">TTL {beforeTTL || afterTTL}s</span>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

export function PlanApplyDrawer({ open, target, onClose }: PlanApplyDrawerProps) {
  const queryClient = useQueryClient();

  const [selectedPlanId, setSelectedPlanId] = useState<string | null>(null);
  const [confirmingApply, setConfirmingApply] = useState(false);
  const [staleError, setStaleError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [showNoOps, setShowNoOps] = useState(false);
  const [showUnmanaged, setShowUnmanaged] = useState(false);

  const [trackedRunId, setTrackedRunId] = useState<string | null>(null);
  const [trackedInitialRun, setTrackedInitialRun] = useState<JobRun | null>(null);

  const targetId = target?.id ?? null;

  // Reset state whenever drawer opens for a new target.
  useEffect(() => {
    void targetId;
    if (!open) {
      return;
    }
    setSelectedPlanId(null);
    setConfirmingApply(false);
    setStaleError(null);
    setActionError(null);
    setShowNoOps(false);
    setShowUnmanaged(false);
    setTrackedRunId(null);
    setTrackedInitialRun(null);
  }, [open, targetId]);

  const plansQuery = useQuery({
    queryKey: ["automation", "plans", targetId],
    queryFn: () => listAutomationPlans(targetId ?? "", { page: 1, page_size: 20 }),
    enabled: Boolean(open && targetId),
    retry: false,
  });

  const plans = plansQuery.data?.items ?? [];

  const activePlan: AutomationPlan | null = useMemo(() => {
    if (plans.length === 0) {
      return null;
    }
    if (selectedPlanId) {
      const match = plans.find((p) => p.id === selectedPlanId);
      if (match) {
        return match;
      }
    }
    return plans[0] ?? null;
  }, [plans, selectedPlanId]);

  // Show live tracked run logs when running Plan/Apply, or fall back to persisted audit logs for applied plans.
  const effectiveRunId = trackedRunId ?? activePlan?.apply_job_run_id ?? null;

  const handleRunTerminal = useCallback(
    (finished: JobRun) => {
      void queryClient.invalidateQueries({ queryKey: ["automation", "targets"] });
      void queryClient.invalidateQueries({ queryKey: ["automation", "plans", targetId] });
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
      const summaryPlanId =
        finished.summary && typeof finished.summary.plan_id === "string"
          ? finished.summary.plan_id
          : null;
      if (summaryPlanId) {
        setSelectedPlanId(summaryPlanId);
      }
    },
    [queryClient, targetId],
  );

  const { activeRun, logs, sseConnected } = useJobRunStream({
    runId: effectiveRunId,
    enabled: open,
    initialRun: trackedRunId ? trackedInitialRun : null,
    onTerminal: trackedRunId ? handleRunTerminal : undefined,
  });

  const planMutation = useMutation({
    mutationFn: () => triggerAutomationPlan(target?.id ?? ""),
    onMutate: () => {
      setStaleError(null);
      setActionError(null);
      setConfirmingApply(false);
    },
    onSuccess: (run) => {
      setTrackedRunId(run.id);
      setTrackedInitialRun(run);
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (err) => {
      setActionError(err instanceof Error ? err.message : "Failed to start Plan job.");
    },
  });

  const applyMutation = useMutation({
    mutationFn: (planId: string) => applyAutomationPlan(planId),
    onMutate: () => {
      setStaleError(null);
      setActionError(null);
    },
    onSuccess: (run) => {
      setConfirmingApply(false);
      setTrackedRunId(run.id);
      setTrackedInitialRun(run);
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (err) => {
      setConfirmingApply(false);
      if (err instanceof APIError && err.status === 409 && /stale|superseded/i.test(err.message)) {
        setStaleError(err.message);
        void queryClient.invalidateQueries({ queryKey: ["automation", "plans", targetId] });
        return;
      }
      setActionError(err instanceof Error ? err.message : "Failed to apply plan.");
    },
  });

  const actionableChanges = useMemo(
    () =>
      (activePlan?.plan.changes ?? []).filter(
        (ch) => ch.action === "create" || ch.action === "update" || ch.action === "delete",
      ),
    [activePlan?.plan.changes],
  );
  const noOpChanges = useMemo(
    () => (activePlan?.plan.changes ?? []).filter((ch) => ch.action === "no_op"),
    [activePlan?.plan.changes],
  );
  const unmanagedEntries = activePlan?.plan.unmanaged ?? [];

  const isJobRunning = Boolean(activeRun && isActiveJobStatus(activeRun.status));
  const canApply = Boolean(
    target?.enabled &&
      activePlan &&
      activePlan.status === "pending" &&
      activePlan.plan.has_changes &&
      !staleError &&
      !isJobRunning,
  );
  const actionableCount = actionableChanges.length;

  return (
    <Drawer
      open={open}
      size="lg"
      title={target ? `Plan & Apply · ${target.name}` : "Plan & Apply"}
      description={
        target
          ? `${target.provider_display_name} · ${target.auto_sync ? "Auto-Sync enabled" : "Manual Plan & Apply"}`
          : undefined
      }
      onClose={onClose}
    >
      <div className="space-y-6">
        {activePlan && (
          <div className="flex flex-wrap items-center justify-between gap-3 bg-surface px-4 py-3">
            <div className="flex flex-wrap items-center gap-3">
              {plans.length > 0 && (
                <Select
                  aria-label="Select plan snapshot"
                  value={activePlan.id}
                  onChange={(e) => {
                    setSelectedPlanId(e.target.value);
                    setTrackedRunId(null);
                    setTrackedInitialRun(null);
                    setConfirmingApply(false);
                    setStaleError(null);
                    setActionError(null);
                  }}
                >
                  {plans.map((p) => (
                    <option key={p.id} value={p.id}>
                      {formatShortTimestamp(p.created_at) || p.id.slice(0, 8)} ·{" "}
                      {planStatusLabel(p.status)}
                    </option>
                  ))}
                </Select>
              )}
              <StatusIndicator
                tone={planStatusTone(activePlan.status)}
                label={planStatusLabel(activePlan.status)}
              />
            </div>

            <Button
              variant="secondary"
              size="sm"
              disabled={!target?.enabled || planMutation.isPending || isJobRunning}
              onClick={() => planMutation.mutate()}
            >
              <RefreshCw size={16} strokeWidth={1.5} />
              <span>{planMutation.isPending ? "Starting Plan..." : "Re-run Plan"}</span>
            </Button>
          </div>
        )}

        {(staleError || activePlan?.status === "stale") && (
          <div
            role="alert"
            className="border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px] text-ink"
          >
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="space-y-1">
                <StatusIndicator tone="warn" label="Plan is stale — apply blocked" />
                <p className="text-ink-muted">
                  {staleError ||
                    activePlan?.stale_reason ||
                    "Desired or remote state changed after this plan was generated. Re-run Plan to review updated changes."}
                </p>
              </div>
              <Button
                variant="primary"
                size="sm"
                disabled={!target?.enabled || planMutation.isPending || isJobRunning}
                onClick={() => planMutation.mutate()}
              >
                <RefreshCw size={16} strokeWidth={1.5} />
                <span>Re-run Plan</span>
              </Button>
            </div>
          </div>
        )}

        {actionError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {actionError}
          </div>
        )}

        {plansQuery.isLoading ? (
          <div aria-label="Loading automation plans" className="space-y-2">
            <div className="h-14 w-full animate-pulse bg-surface" />
            <div className="h-28 w-full animate-pulse bg-surface" />
          </div>
        ) : !activePlan ? (
          <div className="bg-surface px-6 py-10 text-center">
            <p className="text-[14px] font-medium text-ink">
              No plan generated for this target yet
            </p>
            <p className="mt-1 text-[13px] text-ink-muted">
              Run Plan to inspect live remote state and preview creates, updates, deletes, and
              external drift before making any changes.
            </p>
            <div className="mt-4">
              <Button
                variant="primary"
                size="sm"
                disabled={!target?.enabled || planMutation.isPending || isJobRunning}
                onClick={() => planMutation.mutate()}
              >
                <Play size={16} strokeWidth={1.5} />
                <span>{planMutation.isPending ? "Starting Plan..." : "Run Plan"}</span>
              </Button>
            </div>
          </div>
        ) : (
          <div className="space-y-6">
            <div className="grid grid-cols-3 gap-2 sm:grid-cols-6">
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Create</div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-status-ok">
                  +{activePlan.plan.summary.creates}
                </div>
              </div>
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Update</div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-status-warn">
                  ~{activePlan.plan.summary.updates}
                </div>
              </div>
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Delete</div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-status-err">
                  -{activePlan.plan.summary.deletes}
                </div>
              </div>
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Drift</div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-status-warn">
                  {activePlan.plan.summary.drifts}
                </div>
              </div>
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">No-op</div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-ink-muted">
                  {activePlan.plan.summary.no_ops}
                </div>
              </div>
              <div className="bg-surface px-3 py-2.5">
                <div className="text-[11px] uppercase tracking-wider text-ink-subtle">
                  Unmanaged
                </div>
                <div className="mt-0.5 font-mono text-[15px] font-semibold tabular-nums text-ink-muted">
                  {activePlan.plan.summary.unmanaged}
                </div>
              </div>
            </div>

            {activePlan.plan.drift_warning && (
              <output className="block border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px] text-ink">
                <StatusIndicator tone="warn" label="External drift detected" />
                <p className="mt-1 text-ink-muted">{activePlan.plan.drift_warning}</p>
              </output>
            )}

            {(activePlan.plan.unified_diff || activePlan.plan.rendered_document) && (
              <CaddyfileDiffViewer
                key={activePlan.id}
                unifiedDiff={activePlan.plan.unified_diff}
                renderedDocument={activePlan.plan.rendered_document}
              />
            )}

            {actionableChanges.length === 0 ? (
              <div className="border-l-2 border-status-ok bg-surface px-4 py-3 text-[13px] text-ink">
                No changes required — live remote state matches Homa desired state.
              </div>
            ) : (
              <div className="space-y-2">
                <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Planned Changes ({actionableChanges.length})
                </div>
                <div className="space-y-1.5">
                  {actionableChanges.map((ch) => (
                    <PlanDiffRow
                      key={`${ch.action}-${ch.resource_key}-${ch.summary}`}
                      change={ch}
                    />
                  ))}
                </div>
              </div>
            )}

            {noOpChanges.length > 0 && (
              <div className="space-y-2">
                <button
                  type="button"
                  onClick={() => setShowNoOps((prev) => !prev)}
                  className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  {showNoOps ? (
                    <ChevronDown size={16} strokeWidth={1.5} />
                  ) : (
                    <ChevronRight size={16} strokeWidth={1.5} />
                  )}
                  <span>Unchanged ({noOpChanges.length})</span>
                </button>
                {showNoOps && (
                  <div className="space-y-1.5">
                    {noOpChanges.map((ch) => (
                      <PlanDiffRow key={`noop-${ch.resource_key}-${ch.summary}`} change={ch} />
                    ))}
                  </div>
                )}
              </div>
            )}

            {unmanagedEntries.length > 0 && (
              <div className="space-y-2">
                <button
                  type="button"
                  onClick={() => setShowUnmanaged((prev) => !prev)}
                  className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  {showUnmanaged ? (
                    <ChevronDown size={16} strokeWidth={1.5} />
                  ) : (
                    <ChevronRight size={16} strokeWidth={1.5} />
                  )}
                  <span>Unmanaged — untouched ({unmanagedEntries.length})</span>
                </button>
                {showUnmanaged && (
                  <div className="space-y-1.5">
                    {unmanagedEntries.map((ch) => (
                      <PlanDiffRow key={`unmanaged-${ch.resource_key}-${ch.summary}`} change={ch} />
                    ))}
                  </div>
                )}
              </div>
            )}

            {canApply && (
              <div className="pt-2">
                {confirmingApply ? (
                  <div className="flex flex-wrap items-center justify-between gap-3 border-l-2 border-accent bg-surface px-4 py-3">
                    <div className="text-[13px] text-ink">
                      Apply {actionableCount} {actionableCount === 1 ? "change" : "changes"} to{" "}
                      <span className="font-mono font-medium">{target?.name}</span>?
                    </div>
                    <div className="flex items-center gap-2">
                      <Button
                        variant="secondary"
                        size="sm"
                        disabled={applyMutation.isPending}
                        onClick={() => setConfirmingApply(false)}
                      >
                        Cancel
                      </Button>
                      <Button
                        variant="primary"
                        size="sm"
                        disabled={applyMutation.isPending}
                        onClick={() => applyMutation.mutate(activePlan.id)}
                      >
                        <Play size={16} strokeWidth={1.5} />
                        <span>{applyMutation.isPending ? "Applying..." : "Confirm Apply"}</span>
                      </Button>
                    </div>
                  </div>
                ) : (
                  <div className="flex items-center justify-end gap-3">
                    <Button variant="primary" size="sm" onClick={() => setConfirmingApply(true)}>
                      <Play size={16} strokeWidth={1.5} />
                      <span>Apply Plan</span>
                    </Button>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {activeRun && (
          <div className="space-y-3 pt-2">
            {activeRun.progress_total > 0 && (
              <div className="space-y-1.5 bg-surface px-3.5 py-2.5">
                <div className="flex items-center justify-between text-[12px]">
                  <span className="text-ink-muted">Progress</span>
                  <span className="font-mono tabular-nums text-ink">
                    {activeRun.progress_completed} / {activeRun.progress_total}
                  </span>
                </div>
                <JobProgressBar
                  completed={activeRun.progress_completed}
                  total={activeRun.progress_total}
                  status={activeRun.status}
                  trackClassName="bg-canvas"
                />
              </div>
            )}

            {activeRun.error_message && (
              <div
                role="alert"
                className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
              >
                {activeRun.error_message}
              </div>
            )}

            <JobLogConsole
              logs={logs}
              status={activeRun.status}
              sseConnected={sseConnected}
              ariaLabel="Live execution logs"
              heightClassName="h-[240px]"
              headerExtra={
                <StatusIndicator
                  tone={jobStatusTone(activeRun.status)}
                  label={formatJobStatus(activeRun.status)}
                  className="text-[12px]"
                />
              }
            />
          </div>
        )}
      </div>
    </Drawer>
  );
}
