import type { AutomationTarget } from "@/lib/api/client";

export type ProviderTypeValue = "technitium_dns" | "caddy" | "miniprox";
export type CaddyDeliveryModeValue = "admin_api" | "local_file" | "ssh_sftp";

export const PROVIDER_OPTIONS: { value: ProviderTypeValue; label: string }[] = [
  { value: "technitium_dns", label: "Technitium DNS" },
  { value: "caddy", label: "Caddy Reverse Proxy" },
  { value: "miniprox", label: "miniprox Reverse Proxy" },
];

export const CADDY_DELIVERY_MODE_OPTIONS: { value: CaddyDeliveryModeValue; label: string }[] = [
  { value: "admin_api", label: "Caddy Admin API" },
  { value: "local_file", label: "Local Mounted File" },
  { value: "ssh_sftp", label: "SSH / SFTP" },
];

export function formatDeliveryMode(mode: unknown): string {
  switch (mode) {
    case "admin_api":
      return "Admin API";
    case "local_file":
      return "Local File";
    case "ssh_sftp":
      return "SSH / SFTP";
    default:
      return typeof mode === "string" && mode ? mode : "Unknown";
  }
}

export function formatTargetEndpoint(target: AutomationTarget): string {
  const cfg = target.config ?? {};
  if (target.provider_type === "technitium_dns" || target.provider_type === "miniprox") {
    return typeof cfg.base_url === "string" ? cfg.base_url : "—";
  }
  if (target.provider_type === "caddy") {
    const mode = cfg.delivery_mode;
    if (mode === "admin_api") {
      return typeof cfg.admin_url === "string" ? cfg.admin_url : "—";
    }
    if (mode === "local_file") {
      return typeof cfg.file_path === "string" ? cfg.file_path : "—";
    }
    if (mode === "ssh_sftp") {
      const user = typeof cfg.ssh_user === "string" ? cfg.ssh_user : "";
      const host = typeof cfg.ssh_host === "string" ? cfg.ssh_host : "";
      const port = typeof cfg.ssh_port === "number" ? cfg.ssh_port : 22;
      const remotePath = typeof cfg.remote_file_path === "string" ? cfg.remote_file_path : "";
      const base = user && host ? `${user}@${host}:${port}` : host || "—";
      return remotePath ? `${base} · ${remotePath}` : base;
    }
  }
  return "—";
}

export function testStatusTone(status: string): "ok" | "err" | "neutral" {
  if (status === "ok") {
    return "ok";
  }
  if (status === "error") {
    return "err";
  }
  return "neutral";
}

export function testStatusLabel(status: string): string {
  if (status === "ok") {
    return "Reachable";
  }
  if (status === "error") {
    return "Failed";
  }
  return "Untested";
}

export function syncStatusTone(status: string): "ok" | "warn" | "err" | "neutral" {
  switch (status) {
    case "ok":
      return "ok";
    case "drift":
      return "warn";
    case "error":
      return "err";
    default:
      return "neutral";
  }
}

export function syncStatusLabel(status: string): string {
  switch (status) {
    case "ok":
      return "In Sync";
    case "drift":
      return "Drift Detected";
    case "error":
      return "Sync Failed";
    default:
      return "Never Synced";
  }
}

export function planStatusTone(status: string): "ok" | "warn" | "err" | "neutral" {
  switch (status) {
    case "applied":
    case "no_changes":
      return "ok";
    case "pending":
    case "stale":
      return "warn";
    case "failed":
      return "err";
    default:
      return "neutral";
  }
}

export function planStatusLabel(status: string): string {
  switch (status) {
    case "pending":
      return "Pending Review";
    case "no_changes":
      return "In Sync";
    case "applied":
      return "Applied";
    case "stale":
      return "Stale";
    case "superseded":
      return "Superseded";
    case "failed":
      return "Failed";
    default:
      return status;
  }
}

export function formatShortTimestamp(iso?: string): string {
  if (!iso) {
    return "";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
