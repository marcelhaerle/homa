import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import type { JobLogEntry } from "@/lib/api/client";
import { formatLogTime, isActiveJobStatus } from "@/lib/jobs";
import { cn } from "@/lib/utils";
import { ArrowDownToLine, Check, Copy } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";

interface JobLogConsoleProps {
  logs: JobLogEntry[];
  status: string;
  sseConnected: boolean;
  ariaLabel?: string;
  heightClassName?: string;
  showFields?: boolean;
  headerExtra?: React.ReactNode;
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

export function JobLogConsole({
  logs,
  status,
  sseConnected,
  ariaLabel = "Job execution logs",
  heightClassName = "h-[360px]",
  showFields = false,
  headerExtra,
}: JobLogConsoleProps) {
  const [autoScroll, setAutoScroll] = useState(true);
  const [copied, setCopied] = useState(false);
  const logPaneRef = useRef<HTMLDivElement | null>(null);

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
          showFields && entry.fields && Object.keys(entry.fields).length > 0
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
  }, [logs, showFields]);

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <span className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Execution Logs
          </span>
          {headerExtra}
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
            {copied ? <Check size={16} strokeWidth={1.5} /> : <Copy size={16} strokeWidth={1.5} />}
            <span>{copied ? "Copied" : "Copy logs"}</span>
          </Button>
        </div>
      </div>

      <div
        ref={logPaneRef}
        onScroll={handleLogScroll}
        aria-label={ariaLabel}
        className={cn(
          heightClassName,
          "overflow-y-auto bg-canvas p-3 font-mono text-[12px] leading-relaxed",
        )}
      >
        {logs.length === 0 ? (
          <div className="py-8 text-center text-ink-subtle">
            {isActiveJobStatus(status)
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
                  {showFields && entry.fields && Object.keys(entry.fields).length > 0 && (
                    <span className="ml-2 text-ink-subtle">{JSON.stringify(entry.fields)}</span>
                  )}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
