import type { Check, CheckCondition } from "@/lib/api/client";

export interface ResolvedHealth {
  tone: "ok" | "warn" | "err" | "neutral";
  label: string;
}

export function resolveCheckHealth(health: string): ResolvedHealth {
  switch (health) {
    case "healthy":
      return { tone: "ok", label: "Healthy" };
    case "unhealthy":
      return { tone: "err", label: "Unhealthy" };
    case "paused":
      return { tone: "warn", label: "Paused" };
    default:
      return { tone: "neutral", label: "Unknown" };
  }
}

export function isCheckPaused(check: Pick<Check, "health" | "enabled" | "snooze_until">): boolean {
  return check.health === "paused" || !check.enabled || Boolean(check.snooze_until);
}

export function isHTTPSTarget(target: string): boolean {
  return target.trim().toLowerCase().startsWith("https://");
}

export const SNOOZE_PRESETS = [
  { label: "15 minutes", minutes: 15 },
  { label: "1 hour", minutes: 60 },
  { label: "4 hours", minutes: 240 },
  { label: "24 hours", minutes: 1440 },
] as const;

export function computeSnoozeUntilISO(minutes: number): string {
  return new Date(Date.now() + minutes * 60_000).toISOString();
}

export type CheckType = "http" | "tcp" | "dns" | "icmp" | "tls";

export const DNS_RECORD_TYPES = ["A", "AAAA", "CNAME", "TXT", "MX", "NS", "PTR", "SRV"] as const;

export function parseCheckType(raw: string): CheckType {
  switch (raw) {
    case "tcp":
    case "dns":
    case "icmp":
    case "tls":
      return raw;
    default:
      return "http";
  }
}

export function formatCheckType(type: string): string {
  switch (type) {
    case "http":
      return "HTTP(S)";
    case "tcp":
      return "TCP";
    case "dns":
      return "DNS";
    case "icmp":
      return "ICMP";
    case "tls":
      return "TLS";
    default:
      return type.toUpperCase();
  }
}

export function formatIntervalSeconds(seconds: number): string {
  if (seconds < 60) {
    return `${seconds}s`;
  }
  if (seconds % 3600 === 0) {
    return `${seconds / 3600}h`;
  }
  if (seconds % 60 === 0) {
    return `${seconds / 60}m`;
  }
  return `${seconds}s`;
}

export function formatConditionSummary(cond: CheckCondition): string {
  const opLabel: Record<string, string> = {
    eq: "=",
    ne: "!=",
    lt: "<",
    lte: "<=",
    gt: ">",
    gte: ">=",
    contains: "contains",
    not_contains: "does not contain",
  };
  return `${cond.field} ${opLabel[cond.operator] ?? cond.operator} ${cond.value}`;
}

export function defaultConditionsForType(type: CheckType): CheckCondition[] {
  switch (type) {
    case "tcp":
      return [{ field: "connected", operator: "eq", value: "true" }];
    case "dns":
      return [{ field: "resolved", operator: "eq", value: "true" }];
    case "icmp":
      return [{ field: "reachable", operator: "eq", value: "true" }];
    case "tls":
      return [{ field: "cert_days_remaining", operator: "gte", value: "14" }];
    default:
      return [{ field: "status", operator: "eq", value: "2xx" }];
  }
}

export function conditionFieldsForType(type: CheckType): { value: string; label: string }[] {
  switch (type) {
    case "tcp":
      return [
        { value: "connected", label: "Connected" },
        { value: "response_time_ms", label: "Response time (ms)" },
      ];
    case "dns":
      return [
        { value: "resolved", label: "Resolved" },
        { value: "answer", label: "DNS answer" },
        { value: "response_time_ms", label: "Response time (ms)" },
      ];
    case "icmp":
      return [
        { value: "reachable", label: "Reachable" },
        { value: "response_time_ms", label: "Response time (ms)" },
      ];
    case "tls":
      return [
        { value: "cert_days_remaining", label: "Cert days remaining" },
        { value: "response_time_ms", label: "Response time (ms)" },
      ];
    default:
      return [
        { value: "status", label: "HTTP status" },
        { value: "response_time_ms", label: "Response time (ms)" },
        { value: "body", label: "Response body" },
      ];
  }
}

export function conditionOperatorsForField(field: string): { value: string; label: string }[] {
  switch (field) {
    case "status":
    case "cert_days_remaining":
      return [
        { value: "eq", label: "equals" },
        { value: "ne", label: "not equals" },
        { value: "lt", label: "<" },
        { value: "lte", label: "<=" },
        { value: "gt", label: ">" },
        { value: "gte", label: ">=" },
      ];
    case "response_time_ms":
      return [
        { value: "lt", label: "<" },
        { value: "lte", label: "<=" },
        { value: "gt", label: ">" },
        { value: "gte", label: ">=" },
      ];
    case "body":
      return [
        { value: "contains", label: "contains" },
        { value: "not_contains", label: "does not contain" },
      ];
    case "answer":
      return [
        { value: "eq", label: "equals" },
        { value: "ne", label: "not equals" },
        { value: "contains", label: "contains" },
        { value: "not_contains", label: "does not contain" },
      ];
    case "connected":
    case "resolved":
    case "reachable":
      return [{ value: "eq", label: "equals" }];
    default:
      return [{ value: "eq", label: "equals" }];
  }
}

export function defaultConditionForField(field: string): CheckCondition {
  switch (field) {
    case "status":
      return { field: "status", operator: "eq", value: "2xx" };
    case "response_time_ms":
      return { field: "response_time_ms", operator: "lt", value: "500" };
    case "body":
      return { field: "body", operator: "contains", value: "" };
    case "connected":
      return { field: "connected", operator: "eq", value: "true" };
    case "resolved":
      return { field: "resolved", operator: "eq", value: "true" };
    case "answer":
      return { field: "answer", operator: "eq", value: "" };
    case "reachable":
      return { field: "reachable", operator: "eq", value: "true" };
    case "cert_days_remaining":
      return { field: "cert_days_remaining", operator: "gte", value: "14" };
    default:
      return { field, operator: "eq", value: "" };
  }
}

export function isBooleanConditionField(field: string): boolean {
  return field === "connected" || field === "resolved" || field === "reachable";
}

export function targetPlaceholderForType(type: CheckType): string {
  switch (type) {
    case "http":
      return "https://service.homelab.local/health";
    case "tcp":
      return "10.0.10.5:5432";
    case "dns":
      return "app.homelab.local";
    case "icmp":
      return "10.0.10.1 or nas.homelab.local";
    case "tls":
      return "edge.homelab.local:443";
  }
}

export function conditionValuePlaceholder(field: string): string {
  switch (field) {
    case "status":
      return "2xx or 200";
    case "response_time_ms":
      return "500";
    case "cert_days_remaining":
      return "14";
    case "answer":
      return "10.0.10.42";
    case "connected":
    case "resolved":
    case "reachable":
      return "true";
    default:
      return "ok";
  }
}

export function formatUptimePercent(value?: number): string {
  if (value === undefined || value === null || Number.isNaN(value)) {
    return "—";
  }
  if (value === 100 || value === 0) {
    return `${value.toFixed(0)}%`;
  }
  return `${value.toFixed(2).replace(/\.?0+$/, "")}%`;
}

export function uptimeToneClass(value?: number): string {
  if (value === undefined || value === null || Number.isNaN(value)) {
    return "text-ink-faint";
  }
  if (value >= 99) {
    return "text-status-ok";
  }
  if (value >= 95) {
    return "text-status-warn";
  }
  return "text-status-err";
}

export function formatGapDuration(seconds: number): string {
  if (seconds <= 0) {
    return "0s";
  }
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  if (days > 0) {
    return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
  }
  if (hours > 0) {
    return mins > 0 ? `${hours}h ${mins}m` : `${hours}h`;
  }
  if (mins > 0) {
    return `${mins}m`;
  }
  return `${seconds}s`;
}
