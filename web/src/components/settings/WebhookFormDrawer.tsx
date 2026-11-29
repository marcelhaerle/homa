import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  type CreateWebhookPayload,
  type UpdateWebhookPayload,
  type Webhook,
  createWebhook,
  updateWebhook,
} from "@/lib/api/client";
import { WEBHOOK_EVENTS, WEBHOOK_FORMATS, type WebhookPayloadFormat } from "@/lib/webhooks";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useState } from "react";

interface WebhookFormDrawerProps {
  open: boolean;
  webhook: Webhook | null;
  vaultConfigured: boolean;
  vaultError?: string;
  onClose: () => void;
}

export function WebhookFormDrawer({
  open,
  webhook,
  vaultConfigured,
  vaultError,
  onClose,
}: WebhookFormDrawerProps) {
  const queryClient = useQueryClient();
  const baseId = useId();
  const isEditing = webhook !== null;

  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [payloadFormat, setPayloadFormat] = useState<WebhookPayloadFormat>("generic_json");
  const [events, setEvents] = useState<string[]>([
    "discovery.new_items",
    "automation.drift_detected",
    "automation.apply_failed",
  ]);
  const [authHeaderName, setAuthHeaderName] = useState("");
  const [secret, setSecret] = useState("");
  const [clearSecret, setClearSecret] = useState(false);
  const [enabled, setEnabled] = useState(true);
  const [timeoutSeconds, setTimeoutSeconds] = useState("10");
  const [maxRetries, setMaxRetries] = useState("3");
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) {
      return;
    }
    setFormError(null);
    if (webhook) {
      setName(webhook.name);
      setUrl(webhook.url);
      setPayloadFormat((webhook.payload_format as WebhookPayloadFormat) || "generic_json");
      setEvents(webhook.events ?? []);
      setAuthHeaderName(webhook.auth_header_name ?? "");
      setSecret("");
      setClearSecret(false);
      setEnabled(webhook.enabled);
      setTimeoutSeconds(String(webhook.timeout_seconds ?? 10));
      setMaxRetries(String(webhook.max_retries ?? 3));
    } else {
      setName("");
      setUrl("");
      setPayloadFormat("generic_json");
      setEvents(["discovery.new_items", "automation.drift_detected", "automation.apply_failed"]);
      setAuthHeaderName("");
      setSecret("");
      setClearSecret(false);
      setEnabled(true);
      setTimeoutSeconds("10");
      setMaxRetries("3");
    }
  }, [open, webhook]);

  const createMutation = useMutation({
    mutationFn: (payload: CreateWebhookPayload) => createWebhook(payload),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["webhooks"] });
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateWebhookPayload }) =>
      updateWebhook(id, payload),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["webhooks"] });
      onClose();
    },
  });

  const isPending = createMutation.isPending || updateMutation.isPending;
  const activeError =
    formError ??
    (createMutation.error instanceof Error
      ? createMutation.error.message
      : updateMutation.error instanceof Error
        ? updateMutation.error.message
        : null);

  const selectedFormatMeta =
    WEBHOOK_FORMATS.find((item) => item.value === payloadFormat) ?? WEBHOOK_FORMATS[0];

  const toggleEvent = (eventId: string) => {
    setEvents((prev) =>
      prev.includes(eventId) ? prev.filter((item) => item !== eventId) : [...prev, eventId],
    );
  };

  const handleSubmit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setFormError(null);

    const trimmedName = name.trim();
    const trimmedURL = url.trim();
    if (!trimmedName) {
      setFormError("Webhook name is required.");
      return;
    }
    if (!trimmedURL || (!trimmedURL.startsWith("http://") && !trimmedURL.startsWith("https://"))) {
      setFormError("Endpoint URL must start with http:// or https://.");
      return;
    }
    if (events.length === 0) {
      setFormError("Select at least one subscribed event type.");
      return;
    }

    const parsedTimeout = Number.parseInt(timeoutSeconds, 10);
    if (Number.isNaN(parsedTimeout) || parsedTimeout < 1 || parsedTimeout > 30) {
      setFormError("Timeout must be between 1 and 30 seconds.");
      return;
    }
    const parsedRetries = Number.parseInt(maxRetries, 10);
    if (Number.isNaN(parsedRetries) || parsedRetries < 0 || parsedRetries > 5) {
      setFormError("Max retries must be between 0 and 5.");
      return;
    }

    if (isEditing && webhook) {
      const payload: UpdateWebhookPayload = {
        name: trimmedName,
        url: trimmedURL,
        payload_format: payloadFormat,
        events,
        auth_header_name: authHeaderName.trim(),
        enabled,
        timeout_seconds: parsedTimeout,
        max_retries: parsedRetries,
      };
      if (clearSecret) {
        payload.clear_secret = true;
      } else if (secret.length > 0) {
        payload.secret = secret;
      }
      updateMutation.mutate({ id: webhook.id, payload });
    } else {
      const payload: CreateWebhookPayload = {
        name: trimmedName,
        url: trimmedURL,
        payload_format: payloadFormat,
        events,
        auth_header_name: authHeaderName.trim() || undefined,
        secret: secret.length > 0 ? secret : undefined,
        enabled,
        timeout_seconds: parsedTimeout,
        max_retries: parsedRetries,
      };
      createMutation.mutate(payload);
    }
  };

  return (
    <Drawer
      open={open}
      title={isEditing ? `Edit Webhook · ${webhook.name}` : "Add Outgoing Webhook"}
      description="Configure asynchronous HTTP alerts for discovery findings, plan drift, and apply outcomes."
      size="md"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-6" noValidate>
        {activeError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
          >
            {activeError}
          </div>
        )}

        <div className="space-y-4">
          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-name`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Webhook Name
            </label>
            <Input
              id={`${baseId}-name`}
              type="text"
              placeholder="e.g. Homelab ntfy Alerts"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-url`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Endpoint URL
            </label>
            <Input
              id={`${baseId}-url`}
              type="url"
              placeholder="https://ntfy.homelab.local/homa-alerts"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              className="font-mono text-[12px]"
              required
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-format`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Payload Format
            </label>
            <Select
              id={`${baseId}-format`}
              value={payloadFormat}
              onChange={(e) => setPayloadFormat(e.target.value as WebhookPayloadFormat)}
              className="w-full"
            >
              {WEBHOOK_FORMATS.map((fmt) => (
                <option key={fmt.value} value={fmt.value}>
                  {fmt.label}
                </option>
              ))}
            </Select>
            <p className="text-[12px] text-ink-subtle">{selectedFormatMeta.description}</p>
          </div>
        </div>

        <fieldset className="space-y-2.5">
          <legend className="text-[12px] font-medium text-ink-muted">Subscribed Event Types</legend>
          <div className="space-y-2">
            {WEBHOOK_EVENTS.map((ev) => {
              const checked = events.includes(ev.id);
              const checkId = `${baseId}-ev-${ev.id}`;
              return (
                <div
                  key={ev.id}
                  className="flex items-start gap-3 bg-surface px-3 py-2.5 transition-colors duration-150 hover:bg-canvas"
                >
                  <Checkbox
                    id={checkId}
                    checked={checked}
                    onChange={() => toggleEvent(ev.id)}
                    className="mt-0.5"
                  />
                  <label htmlFor={checkId} className="min-w-0 flex-1 cursor-pointer space-y-0.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-[13px] font-medium text-ink">{ev.label}</span>
                      <span className="font-mono text-[11px] text-ink-subtle">{ev.shortLabel}</span>
                    </div>
                    <p className="text-[12px] text-ink-muted">{ev.description}</p>
                  </label>
                </div>
              );
            })}
          </div>
        </fieldset>

        <div className="space-y-4 pt-2">
          <div className="space-y-1">
            <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
              Optional Authentication / Secret
            </h3>
            <p className="text-[12px] text-ink-muted">{selectedFormatMeta.defaultAuthHint}</p>
          </div>

          {!vaultConfigured && (
            <div className="border-l-2 border-status-warn bg-surface px-3 py-2 text-[12px] text-ink-muted">
              {vaultError ||
                "HOMA_MASTER_KEY is not configured. Leave Secret blank or configure HOMA_MASTER_KEY to store encrypted webhook secrets."}
            </div>
          )}

          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-auth-header`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Custom Auth Header Name (optional)
            </label>
            <Input
              id={`${baseId}-auth-header`}
              type="text"
              placeholder="e.g. Authorization or X-Webhook-Token"
              value={authHeaderName}
              onChange={(e) => setAuthHeaderName(e.target.value)}
              className="font-mono text-[12px]"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-secret`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Secret / Token (write-only, encrypted at rest)
            </label>
            <Input
              id={`${baseId}-secret`}
              type="password"
              autoComplete="new-password"
              placeholder={
                isEditing && webhook?.secret_configured
                  ? `${webhook.secret_masked || "••••••••"} (leave blank to keep existing)`
                  : "Optional signing secret or bearer token"
              }
              value={secret}
              disabled={clearSecret}
              onChange={(e) => setSecret(e.target.value)}
            />
            {isEditing && webhook?.secret_configured && (
              <div className="flex items-center gap-2 pt-1">
                <Checkbox
                  id={`${baseId}-clear-secret`}
                  checked={clearSecret}
                  onChange={(e) => {
                    const checked = e.target.checked;
                    setClearSecret(checked);
                    if (checked) {
                      setSecret("");
                    }
                  }}
                />
                <label
                  htmlFor={`${baseId}-clear-secret`}
                  className="cursor-pointer text-[12px] text-ink-muted"
                >
                  Clear stored encrypted secret
                </label>
              </div>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 pt-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-timeout`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Timeout (seconds)
            </label>
            <Input
              id={`${baseId}-timeout`}
              type="number"
              min={1}
              max={30}
              value={timeoutSeconds}
              onChange={(e) => setTimeoutSeconds(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${baseId}-retries`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Max Retries (0–5)
            </label>
            <Input
              id={`${baseId}-retries`}
              type="number"
              min={0}
              max={5}
              value={maxRetries}
              onChange={(e) => setMaxRetries(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>
        </div>

        <div className="flex items-center justify-between bg-surface px-3.5 py-3">
          <div className="space-y-0.5">
            <div className="text-[13px] font-medium text-ink">Enabled</div>
            <div className="text-[12px] text-ink-muted">
              Deliver subscribed events asynchronously when triggered.
            </div>
          </div>
          <Switch checked={enabled} onCheckedChange={setEnabled} aria-label="Enable webhook" />
        </div>

        <div className="flex items-center justify-end gap-3 pt-2">
          <Button type="button" variant="secondary" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" size="sm" disabled={isPending}>
            {isPending
              ? isEditing
                ? "Saving..."
                : "Creating..."
              : isEditing
                ? "Save Webhook"
                : "Create Webhook"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
