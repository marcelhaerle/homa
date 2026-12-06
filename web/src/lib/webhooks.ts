export type WebhookPayloadFormat = "generic_json" | "ntfy" | "discord" | "gotify";

export const WEBHOOK_FORMATS: ReadonlyArray<{
  value: WebhookPayloadFormat;
  label: string;
  description: string;
  defaultAuthHint: string;
}> = [
  {
    value: "generic_json",
    label: "Generic JSON",
    description: "Structured Homa JSON envelope with event metadata and payload data.",
    defaultAuthHint: "Signs requests with X-Homa-Signature-256 (HMAC-SHA256) when header is blank.",
  },
  {
    value: "ntfy",
    label: "ntfy",
    description: "Plain-text message with Title, Priority, and Tags headers for an ntfy topic URL.",
    defaultAuthHint: "Sends Authorization: Bearer <secret> when custom header is blank.",
  },
  {
    value: "discord",
    label: "Discord",
    description: "Rich Discord webhook embed with semantic status color and event fields.",
    defaultAuthHint: "Optional secret sent via custom header or X-Homa-Signature-256.",
  },
  {
    value: "gotify",
    label: "Gotify",
    description: "Gotify /message JSON payload with priority and homa extras metadata.",
    defaultAuthHint: "Sends X-Gotify-Key: <secret> when custom header is blank.",
  },
];

export const WEBHOOK_EVENTS: ReadonlyArray<{
  id: string;
  label: string;
  shortLabel: string;
  description: string;
}> = [
  {
    id: "discovery.new_items",
    label: "Discovery: New Inbox Items",
    shortLabel: "discovery.new_items",
    description: "Fires when a network scan stages newly discovered hosts or services.",
  },
  {
    id: "automation.drift_detected",
    label: "Automation: Drift Detected",
    shortLabel: "automation.drift_detected",
    description: "Fires when a Plan run detects pending changes or external target drift.",
  },
  {
    id: "automation.apply_succeeded",
    label: "Automation: Apply Succeeded",
    shortLabel: "automation.apply_succeeded",
    description: "Fires when an explicit Apply or Auto-Sync finishes cleanly.",
  },
  {
    id: "automation.apply_failed",
    label: "Automation: Apply Failed",
    shortLabel: "automation.apply_failed",
    description: "Fires when an Apply or Auto-Sync encounters an error or stale plan.",
  },
  {
    id: "check.unhealthy",
    label: "Check: Unhealthy",
    shortLabel: "check.unhealthy",
    description:
      "Fires when a Check crosses its failure threshold (and optionally repeats on its reminder interval).",
  },
  {
    id: "check.recovered",
    label: "Check: Recovered",
    shortLabel: "check.recovered",
    description: "Fires when an Unhealthy Check crosses its success threshold and recovers.",
  },
];

export function formatWebhookPayloadLabel(format: string): string {
  return WEBHOOK_FORMATS.find((item) => item.value === format)?.label ?? format;
}

export function formatWebhookEventLabel(eventType: string): string {
  if (eventType === "webhook.test") {
    return "Test Fire";
  }
  return WEBHOOK_EVENTS.find((item) => item.id === eventType)?.label ?? eventType;
}

const DELIVERY_STATUS_META: Record<
  string,
  { label: string; tone: "ok" | "warn" | "err" | "neutral" }
> = {
  succeeded: { label: "Succeeded", tone: "ok" },
  failed: { label: "Failed", tone: "err" },
  pending: { label: "Pending", tone: "warn" },
  never: { label: "Never fired", tone: "neutral" },
};

export function webhookDeliveryTone(status: string): "ok" | "warn" | "err" | "neutral" {
  return DELIVERY_STATUS_META[status]?.tone ?? "neutral";
}

export function webhookDeliveryLabel(status: string): string {
  return DELIVERY_STATUS_META[status]?.label ?? "Never fired";
}

export function formatWebhookTimestamp(iso?: string): string {
  if (!iso) {
    return "Never";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return `${date.toISOString().replace("T", " ").slice(0, 19)} UTC`;
}
