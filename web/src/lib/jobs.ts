import type { JobRun } from "@/lib/api/client";

export type JobStatusValue = "queued" | "running" | "succeeded" | "failed" | "interrupted";

const JOB_STATUS_META: Record<
  JobStatusValue,
  { label: string; tone: "ok" | "warn" | "err" | "neutral" }
> = {
  queued: { label: "Queued", tone: "neutral" },
  running: { label: "Running", tone: "warn" },
  succeeded: { label: "Succeeded", tone: "ok" },
  failed: { label: "Failed", tone: "err" },
  interrupted: { label: "Interrupted", tone: "warn" },
};

export const JOB_STATUS_OPTIONS: { value: JobStatusValue; label: string }[] = (
  Object.entries(JOB_STATUS_META) as [JobStatusValue, { label: string }][]
).map(([value, meta]) => ({ value, label: meta.label }));

export function isActiveJobStatus(status: string): boolean {
  return status === "queued" || status === "running";
}

export function formatJobType(jobType: string): string {
  switch (jobType) {
    case "automation_plan":
      return "Plan";
    case "automation_apply":
      return "Apply";
    case "automation_auto_sync":
      return "Auto-Sync";
    case "network_scan":
      return "Network Scan";
    default:
      return jobType
        .split("_")
        .filter(Boolean)
        .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
        .join(" ");
  }
}

export function formatJobStatus(status: string): string {
  return JOB_STATUS_META[status as JobStatusValue]?.label ?? status;
}

export function jobStatusTone(status: string): "ok" | "warn" | "err" | "neutral" {
  return JOB_STATUS_META[status as JobStatusValue]?.tone ?? "neutral";
}

export function formatTriggerSource(source: string): string {
  switch (source) {
    case "manual":
      return "Manual";
    case "schedule":
      return "Schedule";
    case "auto_sync":
      return "Auto-Sync";
    case "system":
      return "System";
    default:
      return source;
  }
}

export function formatJobTriggerActor(run: JobRun): string {
  if (run.trigger_source === "schedule" && run.schedule_name) {
    return run.schedule_name;
  }
  if (run.triggered_by_name) {
    return run.triggered_by_name;
  }
  return formatTriggerSource(run.trigger_source);
}

export function formatJobDuration(startedAt?: string, finishedAt?: string): string {
  if (!startedAt) {
    return "—";
  }
  const startMs = Date.parse(startedAt);
  if (Number.isNaN(startMs)) {
    return "—";
  }
  const endMs = finishedAt ? Date.parse(finishedAt) : Date.now();
  if (Number.isNaN(endMs) || endMs < startMs) {
    return "—";
  }
  const diffMs = endMs - startMs;
  if (diffMs < 1000) {
    return `${diffMs}ms`;
  }
  const totalSec = diffMs / 1000;
  if (totalSec < 60) {
    return `${totalSec.toFixed(1)}s`;
  }
  const mins = Math.floor(totalSec / 60);
  const secs = Math.round(totalSec % 60);
  return `${mins}m ${secs}s`;
}

export function formatLogTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  const hh = String(date.getUTCHours()).padStart(2, "0");
  const mm = String(date.getUTCMinutes()).padStart(2, "0");
  const ss = String(date.getUTCSeconds()).padStart(2, "0");
  const ms = String(date.getUTCMilliseconds()).padStart(3, "0");
  return `${hh}:${mm}:${ss}.${ms}`;
}

export function formatTimestamp(iso?: string): string {
  if (!iso) {
    return "—";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}
