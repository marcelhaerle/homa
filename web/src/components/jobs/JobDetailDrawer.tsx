import { PlanDiffRow } from "@/components/automation/PlanApplyDrawer";
import { JobLogConsole } from "@/components/jobs/JobLogConsole";
import { JobProgressBar } from "@/components/jobs/JobProgressBar";
import { Drawer } from "@/components/ui/drawer";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type JobRun, getAutomationPlan } from "@/lib/api/client";
import {
  formatJobDuration,
  formatJobStatus,
  formatJobTriggerActor,
  formatJobType,
  formatTimestamp,
  formatTriggerSource,
  jobStatusTone,
} from "@/lib/jobs";
import { useJobRunStream } from "@/lib/useJobRunStream";
import { cn } from "@/lib/utils";
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

interface JobDetailDrawerProps {
  runId: string | null;
  initialRun?: JobRun | null;
  onClose: () => void;
}

export function JobDetailDrawer({ runId, initialRun, onClose }: JobDetailDrawerProps) {
  const { activeRun, logs, sseConnected, detailQuery } = useJobRunStream({
    runId,
    enabled: Boolean(runId),
    initialRun,
  });

  const planId =
    activeRun?.summary && typeof activeRun.summary.plan_id === "string"
      ? activeRun.summary.plan_id
      : null;

  const planQuery = useQuery({
    queryKey: ["automation", "plan", planId],
    queryFn: () => getAutomationPlan(planId ?? ""),
    enabled: Boolean(runId && planId),
    retry: false,
  });

  const planActionableChanges = useMemo(
    () =>
      (planQuery.data?.plan.changes ?? []).filter(
        (ch) => ch.action === "create" || ch.action === "update" || ch.action === "delete",
      ),
    [planQuery.data?.plan.changes],
  );

  const summaryEntries = useMemo(() => {
    if (!activeRun?.summary) {
      return [];
    }
    return Object.entries(activeRun.summary);
  }, [activeRun?.summary]);

  const title = activeRun
    ? `${formatJobType(activeRun.job_type)}${activeRun.target_name ? ` · ${activeRun.target_name}` : ""}`
    : "Job Run Detail";

  return (
    <Drawer
      open={Boolean(runId)}
      size="lg"
      title={title}
      description={activeRun ? `Run ID ${activeRun.id}` : undefined}
      onClose={onClose}
    >
      {detailQuery.isError && !activeRun ? (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "Failed to load job run details."}
        </div>
      ) : !activeRun ? (
        <div aria-label="Loading job run" className="space-y-3">
          <div className="h-16 w-full animate-pulse bg-surface" />
          <div className="h-64 w-full animate-pulse bg-surface" />
        </div>
      ) : (
        <div className="space-y-6">
          <div className="grid grid-cols-2 gap-4 bg-surface p-4 sm:grid-cols-4">
            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Status
              </div>
              <StatusIndicator
                tone={jobStatusTone(activeRun.status)}
                label={formatJobStatus(activeRun.status)}
              />
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Trigger
              </div>
              <div className="text-[13px] font-medium text-ink">
                {formatJobTriggerActor(activeRun)}
              </div>
              <div className="font-mono text-[11px] text-ink-subtle">
                {formatTriggerSource(activeRun.trigger_source)}
              </div>
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Started
              </div>
              <div className="font-mono text-[12px] tabular-nums text-ink">
                {formatTimestamp(activeRun.started_at ?? activeRun.queued_at)}
              </div>
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Duration
              </div>
              <div className="font-mono text-[12px] tabular-nums text-ink">
                {formatJobDuration(activeRun.started_at, activeRun.finished_at)}
              </div>
            </div>
          </div>

          {activeRun.progress_total > 0 && (
            <div className="space-y-2 bg-surface px-4 py-3">
              <div className="flex items-center justify-between text-[12px]">
                <span className="font-medium text-ink-muted">Progress</span>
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
              className={cn(
                "border-l-2 bg-surface px-4 py-3 text-[13px] text-ink",
                activeRun.status === "interrupted" ? "border-status-warn" : "border-status-err",
              )}
            >
              {activeRun.error_message}
            </div>
          )}

          {summaryEntries.length > 0 && (
            <div className="space-y-2">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Summary
              </div>
              <div className="flex flex-wrap gap-2">
                {summaryEntries.map(([key, value]) => (
                  <span key={key} className="bg-surface px-2.5 py-1 font-mono text-[12px] text-ink">
                    <span className="text-ink-subtle">{key}=</span>
                    <span>{typeof value === "object" ? JSON.stringify(value) : String(value)}</span>
                  </span>
                ))}
              </div>
            </div>
          )}

          {planQuery.data && planActionableChanges.length > 0 && (
            <div className="space-y-2">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Plan Diff Snapshot ({planActionableChanges.length})
              </div>
              <div className="space-y-1.5">
                {planActionableChanges.map((ch) => (
                  <PlanDiffRow key={`${ch.action}-${ch.resource_key}-${ch.summary}`} change={ch} />
                ))}
              </div>
            </div>
          )}

          <JobLogConsole
            logs={logs}
            status={activeRun.status}
            sseConnected={sseConnected}
            ariaLabel="Job execution logs"
            heightClassName="h-[360px]"
            showFields
          />
        </div>
      )}
    </Drawer>
  );
}
