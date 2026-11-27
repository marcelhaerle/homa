export type ServiceProtocolValue = "tcp" | "udp" | "http" | "https";
export type ServiceStatusValue =
  | "active"
  | "planned"
  | "degraded"
  | "maintenance"
  | "offline"
  | "deprecated";

export const SERVICE_PROTOCOL_OPTIONS: { value: ServiceProtocolValue; label: string }[] = [
  { value: "https", label: "HTTPS" },
  { value: "http", label: "HTTP" },
  { value: "tcp", label: "TCP" },
  { value: "udp", label: "UDP" },
];

export const SERVICE_STATUS_OPTIONS: {
  value: ServiceStatusValue;
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
}[] = [
  { value: "active", label: "Active", tone: "ok" },
  { value: "planned", label: "Planned", tone: "warn" },
  { value: "degraded", label: "Degraded", tone: "warn" },
  { value: "maintenance", label: "Maintenance", tone: "warn" },
  { value: "offline", label: "Offline", tone: "err" },
  { value: "deprecated", label: "Deprecated", tone: "neutral" },
];

const protocolMap = new Map<string, string>(
  SERVICE_PROTOCOL_OPTIONS.map((opt) => [opt.value, opt.label]),
);

const statusMap = new Map(SERVICE_STATUS_OPTIONS.map((opt) => [opt.value, opt]));

export function formatServiceProtocol(value: string): string {
  return protocolMap.get(value.toLowerCase()) ?? value.toUpperCase();
}

export function resolveServiceStatus(value: string): {
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
} {
  const found = statusMap.get(value as ServiceStatusValue);
  if (found) {
    return { label: found.label, tone: found.tone };
  }
  return { label: value, tone: "neutral" };
}

export function formatServiceEndpoint(ipAddress?: string, port?: number): string {
  const addr = ipAddress?.trim() ?? "";
  if (addr && port) {
    return addr.includes(":") ? `[${addr}]:${port}` : `${addr}:${port}`;
  }
  if (addr) {
    return addr;
  }
  if (port) {
    return `:${port}`;
  }
  return "";
}

export function resolveServiceLaunchURL(service: {
  url?: string;
  protocol?: string;
  ip_address?: string;
  port?: number;
}): string | null {
  const raw = service.url?.trim() ?? "";
  if (!raw) {
    return null;
  }
  if (/^https?:\/\//i.test(raw)) {
    return raw;
  }
  if (raw.startsWith("/")) {
    const proto = service.protocol?.toLowerCase();
    const addr = service.ip_address?.trim();
    if ((proto === "http" || proto === "https") && addr) {
      const host = addr.includes(":") ? `[${addr}]` : addr;
      const portSuffix = service.port ? `:${service.port}` : "";
      return `${proto}://${host}${portSuffix}${raw}`;
    }
  }
  return null;
}
