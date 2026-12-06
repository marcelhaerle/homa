import { formatJobStatus, jobStatusTone } from "@/lib/jobs";

const DISCOVERY_MODE_META: Record<string, { label: string; tone: "ok" | "warn" | "neutral" }> = {
  arp_icmp: { label: "ARP / ICMP", tone: "ok" },
  arp: { label: "ARP", tone: "ok" },
  icmp: { label: "ICMP", tone: "ok" },
  api: { label: "API Collector", tone: "ok" },
  tcp_connect: { label: "TCP Connect", tone: "ok" },
};

export function isDiscoveryModeFallback(mode?: string, reason?: string): boolean {
  if (mode !== "tcp_connect" || !reason) {
    return false;
  }
  const lower = reason.toLowerCase();
  return (
    lower.includes("fallback") ||
    lower.includes("fell back") ||
    lower.includes("falling back") ||
    lower.includes("unavailable") ||
    lower.includes("eperm") ||
    lower.includes("permission") ||
    lower.includes("cap_net_raw")
  );
}

export function formatDiscoveryMode(mode?: string): string {
  if (!mode) {
    return "Pending";
  }
  return DISCOVERY_MODE_META[mode]?.label ?? mode;
}

export function discoveryModeTone(mode?: string, reason?: string): "ok" | "warn" | "neutral" {
  if (!mode) {
    return "neutral";
  }
  if (mode === "tcp_connect") {
    return isDiscoveryModeFallback(mode, reason) ? "warn" : "ok";
  }
  return DISCOVERY_MODE_META[mode]?.tone ?? "neutral";
}

export function formatLastRunStatus(status?: string): string {
  if (!status || status === "never") {
    return "Never run";
  }
  return formatJobStatus(status);
}

export function lastRunStatusTone(status?: string): "ok" | "warn" | "err" | "neutral" {
  if (!status || status === "never") {
    return "neutral";
  }
  return jobStatusTone(status);
}

export function parsePortsInput(raw: string): { ports: number[]; error?: string } {
  const trimmed = raw.trim();
  if (!trimmed) {
    return { ports: [] };
  }
  const tokens = trimmed
    .split(/[\s,]+/)
    .map((t) => t.trim())
    .filter(Boolean);
  const seen = new Set<number>();
  const ports: number[] = [];

  for (const token of tokens) {
    if (!/^\d+$/.test(token)) {
      return {
        ports: [],
        error: `Invalid port "${token}". Use comma-separated numbers (1-65535).`,
      };
    }
    const num = Number.parseInt(token, 10);
    if (num < 1 || num > 65535) {
      return { ports: [], error: `Port ${num} must be between 1 and 65535.` };
    }
    if (!seen.has(num)) {
      seen.add(num);
      ports.push(num);
    }
  }
  ports.sort((a, b) => a - b);
  return { ports };
}

export function parseCIDRsInput(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map((part) => part.trim())
    .filter(Boolean);
}

export const CRON_PRESETS: { label: string; expr: string }[] = [
  { label: "Manual only", expr: "" },
  { label: "Every 15m", expr: "*/15 * * * *" },
  { label: "Hourly", expr: "0 * * * *" },
  { label: "Every 6h", expr: "0 */6 * * *" },
  { label: "Daily 03:00", expr: "0 3 * * *" },
];
