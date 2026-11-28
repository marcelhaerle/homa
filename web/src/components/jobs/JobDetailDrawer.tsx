import { JobProgressBar } from "@/components/jobs/JobProgressBar";
import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type JobLogEntry, type JobRun, getJobDetail } from "@/lib/api/client";
import {
  formatJobDuration,
  formatJobStatus,
  formatJobTriggerActor,
  formatJobType,
  formatLogTime,
  formatTimestamp,
  formatTriggerSource,
  isActiveJobStatus,
  jobStatusTone,
} from "@/lib/jobs";
import { cn } from "@/lib/utils";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDownToLine, Check, Copy } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

interface JobDetailDrawerProps {
  runId: string | null;
  initialRun?: JobRun | null;
  onClose: () => void;
}

function mergeLogs(existing: JobLogEntry[], incoming: JobLogEntry[]): JobLogEntry[] {
  if (incoming.length === 0) {
    return existing;
  }
  const byId = new Map<number, JobLogEntry>();
  for (const entry of existing) {
    byId.set(entry.id, entry);
  }
  for (const entry of incoming) {
    byId.set(entry.id, entry);
  }
  return Array.from(byId.values()).sort((a, b) => a.id - b.id);
}

function logLevelClass(level: string): string {
  switch (level) {
    case "error":
      return "text-status-err";
    case "warn":
      return "text-status-warn";
    case "debug":
      return "text-ink-subtle";
    default:
      return "text-ink-muted";
  }
}

export function JobDetailDrawer({ runId, initialRun, onClose }: JobDetailDrawerProps) {
  const queryClient = useQueryClient();
  const [liveRun, setLiveRun] = useState<JobRun | null>(null);
  const [logs, setLogs] = useState<JobLogEntry[]>([]);
  const [sseConnected, setSseConnected] = useState(false);
  const [autoScroll, setAutoScroll] = useState(true);
  const [copied, setCopied] = useState(false);

  const logPaneRef = useRef<HTMLDivElement | null>(null);

  const detailQuery = useQuery({
    queryKey: ["jobs", "detail", runId],
    queryFn: () => getJobDetail(runId ?? ""),
    enabled: Boolean(runId),
    retry: false,
  });

  // Reset local streaming state when switching selected run.
  useEffect(() => {
    setLiveRun(runId && initialRun?.id === runId ? initialRun : null);
    setLogs([]);
    setSseConnected(false);
    setAutoScroll(true);
    setCopied(false);
  }, [initialRun, runId]);

  // Seed run + replayed stored logs from initial GET /api/v1/jobs/{id}.
  useEffect(() => {
    if (!detailQuery.data) {
      return;
    }
    setLiveRun((prev) => {
      if (!prev || prev.id !== detailQuery.data.run.id) {
        return detailQuery.data.run;
      }
      // Prefer whichever snapshot has the more recent updated_at.
      return Date.parse(detailQuery.data.run.updated_at) >= Date.parse(prev.updated_at)
        ? detailQuery.data.run
        : prev;
    });
    setLogs((prev) => mergeLogs(prev, detailQuery.data.logs ?? []));
  }, [detailQuery.data]);

  const activeRun = liveRun ?? detailQuery.data?.run ?? initialRun ?? null;
  const shouldStream = Boolean(runId && activeRun && isActiveJobStatus(activeRun.status));

  // Subscribe to live SSE events while the selected run is queued or running.
  useEffect(() => {
    if (!shouldStream || !runId || typeof EventSource === "undefined") {
      setSseConnected(false);
      return;
    }

    const source = new EventSource(`/api/v1/jobs/${encodeURIComponent(runId)}/events`);
    setSseConnected(true);

    const handleSnapshotOrStatus = (ev: MessageEvent) => {
      try {
        const updated = JSON.parse(String(ev.data)) as JobRun;
        setLiveRun(updated);
        if (!isActiveJobStatus(updated.status)) {
          setSseConnected(false);
          source.close();
          void queryClient.invalidateQueries({ queryKey: ["jobs"] });
        }
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleProgress = (ev: MessageEvent) => {
      try {
        const updated = JSON.parse(String(ev.data)) as JobRun;
        setLiveRun(updated);
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleLog = (ev: MessageEvent) => {
      try {
        const entry = JSON.parse(String(ev.data)) as JobLogEntry;
        setLogs((prev) => mergeLogs(prev, [entry]));
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    source.addEventListener("snapshot", handleSnapshotOrStatus);
    source.addEventListener("status", handleSnapshotOrStatus);
    source.addEventListener("progress", handleProgress);
    source.addEventListener("log", handleLog);
    source.onopen = () => {
      setSseConnected(true);
    };
    source.onerror = () => {
      setSseConnected(false);
    };

    return () => {
      setSseConnected(false);
      source.close();
    };
  }, [queryClient, runId, shouldStream]);

  // Smart auto-scroll when new logs arrive.
  useEffect(() => {
    if (!autoScroll || !logPaneRef.current || logs.length === 0) {
      return;
    }
    logPaneRef.current.scrollTop = logPaneRef.current.scrollHeight;
  }, [autoScroll, logs.length]);

  const handleLogScroll = useCallback(() => {
    const el = logPaneRef.current;
    if (!el) {
      return;
    }
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    setAutoScroll(distanceFromBottom <= 24);
  }, []);

  const handleCopyLogs = useCallback(async () => {
    const text = logs
      .map((entry) => {
        const fields =
          entry.fields && Object.keys(entry.fields).length > 0
            ? ` ${JSON.stringify(entry.fields)}`
            : "";
        return `[${formatLogTime(entry.created_at)}] ${entry.level.toUpperCase()} ${entry.message}${fields}`;
      })
      .join("\n");
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
      }
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // Clipboard unavailable in restricted browser context.
    }
  }, [logs]);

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

          <div className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2.5">
                <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  Execution Logs
                </span>
                {sseConnected && (
                  <StatusIndicator tone="ok" label="Live" className="text-[11px] text-ink-muted" />
                )}
              </div>

              <div className="flex items-center gap-1.5">
                {!autoScroll && (
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      setAutoScroll(true);
                      if (logPaneRef.current) {
                        logPaneRef.current.scrollTop = logPaneRef.current.scrollHeight;
                      }
                    }}
                  >
                    <ArrowDownToLine size={16} strokeWidth={1.5} />
                    <span>Resume auto-scroll</span>
                  </Button>
                )}
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={logs.length === 0}
                  onClick={() => void handleCopyLogs()}
                >
                  {copied ? (
                    <Check size={16} strokeWidth={1.5} />
                  ) : (
                    <Copy size={16} strokeWidth={1.5} />
                  )}
                  <span>{copied ? "Copied" : "Copy logs"}</span>
                </Button>
              </div>
            </div>

            <div
              ref={logPaneRef}
              onScroll={handleLogScroll}
              aria-label="Job execution logs"
              className="h-[360px] overflow-y-auto bg-canvas p-3 font-mono text-[12px] leading-relaxed"
            >
              {logs.length === 0 ? (
                <div className="py-8 text-center text-ink-subtle">
                  {isActiveJobStatus(activeRun.status)
                    ? "Waiting for log output..."
                    : "No log entries recorded for this run."}
                </div>
              ) : (
                <ul className="space-y-1">
                  {logs.map((entry) => (
                    <li key={entry.id} className="flex items-start gap-2.5">
                      <span className="shrink-0 tabular-nums text-ink-subtle">
                        {formatLogTime(entry.created_at)}
                      </span>
                      <span className={cn("w-11 shrink-0 uppercase", logLevelClass(entry.level))}>
                        {entry.level}
                      </span>
                      <span
                        className={cn(
                          "min-w-0 flex-1 break-words text-ink",
                          entry.level === "error" && "text-status-err",
                        )}
                      >
                        {entry.message}
                        {entry.fields && Object.keys(entry.fields).length > 0 && (
                          <span className="ml-2 text-ink-subtle">
                            {JSON.stringify(entry.fields)}
                          </span>
                        )}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        </div>
      )}
    </Drawer>
  );
}
