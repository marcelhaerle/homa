import type { CheckCondition } from "@/lib/api/client";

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
    default:
      return { tone: "neutral", label: "Unknown" };
  }
}

export function formatCheckType(type: string): string {
  switch (type) {
    case "http":
      return "HTTP(S)";
    case "tcp":
      return "TCP";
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

export function defaultConditionsForType(type: "http" | "tcp"): CheckCondition[] {
  if (type === "tcp") {
    return [{ field: "connected", operator: "eq", value: "true" }];
  }
  return [{ field: "status", operator: "eq", value: "2xx" }];
}

export function conditionFieldsForType(type: "http" | "tcp"): { value: string; label: string }[] {
  if (type === "tcp") {
    return [
      { value: "connected", label: "Connected" },
      { value: "response_time_ms", label: "Response time (ms)" },
    ];
  }
  return [
    { value: "status", label: "HTTP status" },
    { value: "response_time_ms", label: "Response time (ms)" },
    { value: "body", label: "Response body" },
  ];
}

export function conditionOperatorsForField(field: string): { value: string; label: string }[] {
  switch (field) {
    case "status":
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
    case "connected":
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
    default:
      return { field, operator: "eq", value: "" };
  }
}
