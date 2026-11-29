import { WebhookDeliveriesDrawer } from "@/components/settings/WebhookDeliveriesDrawer";
import { WebhookFormDrawer } from "@/components/settings/WebhookFormDrawer";
import { Button } from "@/components/ui/button";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { Switch } from "@/components/ui/switch";
import {
  type Webhook,
  type WebhookDelivery,
  deleteWebhook,
  listWebhooks,
  testWebhook,
  updateWebhook,
} from "@/lib/api/client";
import {
  formatWebhookPayloadLabel,
  formatWebhookTimestamp,
  webhookDeliveryLabel,
  webhookDeliveryTone,
} from "@/lib/webhooks";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { History, KeyRound, Pencil, Plus, Send, Trash2 } from "lucide-react";
import { useState } from "react";

export function WebhooksSection() {
  const queryClient = useQueryClient();

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingWebhook, setEditingWebhook] = useState<Webhook | null>(null);
  const [historyWebhook, setHistoryWebhook] = useState<Webhook | null>(null);
  const [webhookToDelete, setWebhookToDelete] = useState<Webhook | null>(null);
  const [testResult, setTestResult] = useState<{
    webhookName: string;
    delivery: WebhookDelivery;
  } | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);

  const webhooksQuery = useQuery({
    queryKey: ["webhooks"],
    queryFn: listWebhooks,
    retry: false,
  });

  const toggleEnabledMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      updateWebhook(id, { enabled }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["webhooks"] });
    },
  });

  const testMutation = useMutation({
    mutationFn: (webhook: Webhook) => {
      setTestingId(webhook.id);
      return testWebhook(webhook.id).then((delivery) => ({
        webhookName: webhook.name,
        delivery,
      }));
    },
    onSuccess: async (result) => {
      setTestResult(result);
      setTestingId(null);
      await queryClient.invalidateQueries({ queryKey: ["webhooks"] });
      await queryClient.invalidateQueries({
        queryKey: ["webhooks", "deliveries", result.delivery.webhook_id],
      });
    },
    onError: () => {
      setTestingId(null);
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteWebhook,
    onSuccess: async () => {
      setWebhookToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["webhooks"] });
    },
  });

  const hooks = webhooksQuery.data?.webhooks ?? [];
  const vaultConfigured = webhooksQuery.data?.vault_configured ?? true;
  const vaultError = webhooksQuery.data?.vault_error;

  const openCreate = () => {
    setEditingWebhook(null);
    setDrawerOpen(true);
  };

  const openEdit = (hook: Webhook) => {
    setEditingWebhook(hook);
    setDrawerOpen(true);
  };

  return (
    <div className="space-y-6">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Proactive Alerting
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">Outgoing Webhooks</h2>
          <p className="max-w-2xl text-[13px] leading-relaxed text-ink-muted">
            Send asynchronous HTTP alerts to ntfy, Discord, Gotify, or custom endpoints when scans
            discover new assets or automation plans detect drift and apply changes.
          </p>
        </div>

        {hooks.length > 0 && (
          <Button variant="primary" size="sm" onClick={openCreate}>
            <Plus size={16} strokeWidth={1.5} />
            <span>Add Webhook</span>
          </Button>
        )}
      </section>

      {testResult && (
        <output
          className={`flex flex-wrap items-center justify-between gap-3 border-l-2 bg-surface px-4 py-3 text-[13px] ${
            testResult.delivery.status === "succeeded" ? "border-status-ok" : "border-status-err"
          }`}
        >
          <div className="space-y-0.5">
            <div className="flex items-center gap-2.5">
              <StatusIndicator
                tone={webhookDeliveryTone(testResult.delivery.status)}
                label={
                  testResult.delivery.status === "succeeded"
                    ? `Test delivery succeeded for ${testResult.webhookName}`
                    : `Test delivery failed for ${testResult.webhookName}`
                }
                className="font-medium text-ink"
              />
              {testResult.delivery.http_status && (
                <span className="font-mono text-[12px] tabular-nums text-ink-muted">
                  HTTP {testResult.delivery.http_status} · {testResult.delivery.duration_ms}ms
                </span>
              )}
            </div>
            {testResult.delivery.error_message && (
              <p className="font-mono text-[12px] text-status-err">
                {testResult.delivery.error_message}
              </p>
            )}
          </div>
          <Button variant="ghost" size="sm" onClick={() => setTestResult(null)}>
            Dismiss
          </Button>
        </output>
      )}

      {testMutation.error instanceof Error && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {testMutation.error.message}
        </div>
      )}

      {webhooksQuery.isLoading && (
        <div className="space-y-2" aria-label="Loading outgoing webhooks">
          <div className="h-10 w-full animate-pulse bg-surface" />
          <div className="h-10 w-full animate-pulse bg-surface" />
        </div>
      )}

      {webhooksQuery.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {webhooksQuery.error instanceof Error
            ? webhooksQuery.error.message
            : "Failed to load outgoing webhooks."}
        </div>
      )}

      {!webhooksQuery.isLoading && !webhooksQuery.isError && hooks.length === 0 && (
        <div className="bg-surface px-6 py-10 text-center space-y-3">
          <p className="text-[14px] font-medium text-ink">No outgoing webhooks configured yet</p>
          <p className="mx-auto max-w-md text-[13px] text-ink-muted">
            Connect ntfy, Discord, Gotify, or any JSON webhook receiver to get notified immediately
            about new Discovery Inbox items, drift detection, and Apply outcomes.
          </p>
          <div className="pt-1">
            <Button variant="primary" size="sm" onClick={openCreate}>
              <Plus size={16} strokeWidth={1.5} />
              <span>Add Webhook</span>
            </Button>
          </div>
        </div>
      )}

      {hooks.length > 0 && (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[13px]">
            <thead className="sticky top-0 z-10">
              <tr className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle">
                <th className="h-9 px-3 font-medium">Webhook</th>
                <th className="h-9 px-3 font-medium">Format</th>
                <th className="h-9 px-3 font-medium">Events</th>
                <th className="h-9 px-3 font-medium">Enabled</th>
                <th className="h-9 px-3 font-medium">Last Delivery</th>
                <th className="h-9 px-3 text-right font-medium">Actions</th>
              </tr>
            </thead>
            <tbody>
              {hooks.map((hook) => (
                <tr
                  key={hook.id}
                  className="border-b border-hairline transition-colors duration-150 hover:bg-surface"
                >
                  <td className="px-3 py-2.5 align-middle">
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span className="font-medium text-ink">{hook.name}</span>
                        {hook.secret_configured && (
                          <span
                            title={
                              hook.auth_header_name
                                ? `Encrypted secret sent in ${hook.auth_header_name}`
                                : "Encrypted secret configured"
                            }
                            className="inline-flex items-center gap-1 bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-ink-muted"
                          >
                            <KeyRound size={16} strokeWidth={1.5} />
                            <span>{hook.auth_header_name || "Signed"}</span>
                          </span>
                        )}
                      </div>
                      <div className="max-w-xs truncate font-mono text-[11px] text-ink-subtle">
                        {hook.url}
                      </div>
                    </div>
                  </td>

                  <td className="px-3 py-2.5 align-middle text-[12px] text-ink-muted">
                    {formatWebhookPayloadLabel(hook.payload_format)}
                  </td>

                  <td className="px-3 py-2.5 align-middle">
                    <div className="flex flex-wrap gap-1">
                      {(hook.events ?? []).map((ev) => (
                        <span
                          key={ev}
                          className="bg-surface px-1.5 py-0.5 font-mono text-[11px] text-ink-muted"
                        >
                          {ev}
                        </span>
                      ))}
                    </div>
                  </td>

                  <td className="px-3 py-2.5 align-middle">
                    <Switch
                      checked={hook.enabled}
                      disabled={toggleEnabledMutation.isPending}
                      aria-label={`Toggle ${hook.name}`}
                      onCheckedChange={(checked) =>
                        toggleEnabledMutation.mutate({ id: hook.id, enabled: checked })
                      }
                    />
                  </td>

                  <td className="px-3 py-2.5 align-middle">
                    <div className="space-y-0.5">
                      <StatusIndicator
                        tone={webhookDeliveryTone(hook.last_delivery_status)}
                        label={webhookDeliveryLabel(hook.last_delivery_status)}
                        className="text-[12px]"
                      />
                      <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                        {formatWebhookTimestamp(hook.last_delivery_at)}
                      </div>
                    </div>
                  </td>

                  <td className="px-3 py-2.5 text-right align-middle">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={testingId === hook.id}
                        aria-label={`Test ${hook.name}`}
                        onClick={() => testMutation.mutate(hook)}
                      >
                        <Send size={16} strokeWidth={1.5} />
                        <span>{testingId === hook.id ? "Sending..." : "Test"}</span>
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={`Delivery history for ${hook.name}`}
                        onClick={() => setHistoryWebhook(hook)}
                      >
                        <History size={16} strokeWidth={1.5} />
                        <span>History</span>
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={`Edit ${hook.name}`}
                        onClick={() => openEdit(hook)}
                      >
                        <Pencil size={16} strokeWidth={1.5} />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={`Delete ${hook.name}`}
                        className="text-ink-muted hover:text-status-err"
                        onClick={() => setWebhookToDelete(hook)}
                      >
                        <Trash2 size={16} strokeWidth={1.5} />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <WebhookFormDrawer
        open={drawerOpen}
        webhook={editingWebhook}
        vaultConfigured={vaultConfigured}
        vaultError={vaultError}
        onClose={() => {
          setDrawerOpen(false);
          setEditingWebhook(null);
        }}
      />

      <WebhookDeliveriesDrawer webhook={historyWebhook} onClose={() => setHistoryWebhook(null)} />

      <Modal
        open={webhookToDelete !== null}
        title="Delete Outgoing Webhook"
        description={
          webhookToDelete
            ? `Permanently delete "${webhookToDelete.name}" and its recorded delivery history?`
            : undefined
        }
        onClose={() => setWebhookToDelete(null)}
      >
        {webhookToDelete && (
          <div className="space-y-4">
            {deleteMutation.error instanceof Error && (
              <div
                role="alert"
                className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
              >
                {deleteMutation.error.message}
              </div>
            )}

            <div className="flex justify-end gap-3">
              <Button variant="secondary" size="sm" onClick={() => setWebhookToDelete(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(webhookToDelete.id)}
                className="bg-status-err text-white hover:bg-status-err/90"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete webhook"}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
