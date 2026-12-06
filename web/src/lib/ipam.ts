import type { SubnetUtilization } from "@/lib/api/client";

export type AllocationTypeValue = "static" | "dhcp" | "reserved" | "vip";
export type AllocationStatusValue = "active" | "reserved" | "deprecated" | "offline";

export const ALLOCATION_TYPE_OPTIONS: { value: AllocationTypeValue; label: string }[] = [
  { value: "static", label: "Static" },
  { value: "dhcp", label: "DHCP" },
  { value: "reserved", label: "Reserved" },
  { value: "vip", label: "VIP" },
];

export const ALLOCATION_STATUS_OPTIONS: {
  value: AllocationStatusValue;
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
}[] = [
  { value: "active", label: "Active", tone: "ok" },
  { value: "reserved", label: "Reserved", tone: "warn" },
  { value: "deprecated", label: "Deprecated", tone: "neutral" },
  { value: "offline", label: "Offline", tone: "err" },
];

const allocationTypeMap = new Map<string, string>(
  ALLOCATION_TYPE_OPTIONS.map((opt) => [opt.value, opt.label]),
);

const allocationStatusMap = new Map(ALLOCATION_STATUS_OPTIONS.map((opt) => [opt.value, opt]));

export function formatAllocationType(value: string): string {
  return allocationTypeMap.get(value) ?? value;
}

export function resolveAllocationStatus(value: string): {
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
} {
  const found = allocationStatusMap.get(value as AllocationStatusValue);
  if (found) {
    return { label: found.label, tone: found.tone };
  }
  return { label: value, tone: "neutral" };
}

export function formatCapacityCount(raw: string): string {
  if (!raw) {
    return "0";
  }
  if (raw.length <= 9) {
    const num = Number(raw);
    if (Number.isFinite(num)) {
      return num.toLocaleString("en-US");
    }
  }
  // Compact scientific display for huge IPv6 prefixes (e.g. /64 -> ~1.84e19).
  const lead = raw.slice(0, 1);
  const frac = raw.slice(1, 3);
  const exp = raw.length - 1;
  return `${lead}.${frac}e${exp}`;
}

export function hasOccupiedAddresses(util: SubnetUtilization): boolean {
  return util.occupied_count !== "" && util.occupied_count !== "0";
}

export function formatUtilizationSummary(util: SubnetUtilization): string {
  const pct =
    hasOccupiedAddresses(util) && util.utilization_percent < 0.1
      ? "<0.1%"
      : `${Number.isInteger(util.utilization_percent) ? util.utilization_percent : util.utilization_percent.toFixed(1)}%`;
  return `${formatCapacityCount(util.occupied_count)} / ${formatCapacityCount(util.total_usable)} · ${pct}`;
}

export function utilizationBarTone(percent: number): string {
  if (percent >= 90) {
    return "bg-status-err";
  }
  if (percent >= 75) {
    return "bg-status-warn";
  }
  return "bg-accent";
}
