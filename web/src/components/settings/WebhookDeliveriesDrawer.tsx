import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type Webhook, listWebhookDeliveries } from "@/lib/api/client";
import {
  formatWebhookEventLabel,
  formatWebhookPayloadLabel,
  formatWebhookTimestamp,
  webhookDeliveryLabel,
  webhookDeliveryTone,
} from "@/lib/webhooks";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";

interface WebhookDeliveriesDrawerProps {
  webhook: Webhook | null;
  onClose: () => void;
}

export function WebhookDeliveriesDrawer({ webhook, onClose }: WebhookDeliveriesDrawerProps) {
  const deliveriesQuery = useQuery({
    queryKey: ["webhooks", "deliveries", webhook?.id],
    queryFn: () => listWebhookDeliveries(webhook?.id ?? "", 1, 25),
    enabled: webhook !== null,
    retry: false,
  });

  const items = deliveriesQuery.data?.items ?? [];

  return (
    <Drawer
      open={webhook !== null}
      title={webhook ? `Delivery History · ${webhook.name}` : "Delivery History"}
      description={
        webhook
          ? `${formatWebhookPayloadLabel(webhook.payload_format)} · ${webhook.url}`
          : undefined
      }
      size="lg"
      onClose={onClose}
    >
      <div className="space-y-5">
        <div className="flex items-center justify-between gap-3">
          <div className="text-[12px] text-ink-muted">
            {deliveriesQuery.data
              ? `${deliveriesQuery.data.total} recorded delivery attempt sequence(s)`
              : "Loading delivery audit log..."}
          </div>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => void deliveriesQuery.refetch()}
            disabled={deliveriesQuery.isFetching}
          >
            <RefreshCw
              size={16}
              strokeWidth={1.5}
              className={deliveriesQuery.isFetching ? "animate-spin" : ""}
            />
            <span>Refresh</span>
          </Button>
        </div>

        {deliveriesQuery.isLoading && (
          <div className="space-y-2">
            <div className="h-14 w-full animate-pulse bg-surface" />
            <div className="h-14 w-full animate-pulse bg-surface" />
          </div>
        )}

        {deliveriesQuery.isError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {deliveriesQuery.error instanceof Error
              ? deliveriesQuery.error.message
              : "Failed to load delivery history."}
          </div>
        )}

        {!deliveriesQuery.isLoading && !deliveriesQuery.isError && items.length === 0 && (
          <div className="bg-surface px-5 py-8 text-center">
            <p className="text-[13px] font-medium text-ink">No deliveries recorded yet</p>
            <p className="mt-1 text-[12px] text-ink-muted">
              Use Test Fire or wait for a subscribed discovery/automation event to inspect outcomes.
            </p>
          </div>
        )}

        {items.length > 0 && (
          <div className="space-y-3">
            {items.map((delivery) => (
              <div key={delivery.id} className="space-y-2.5 bg-surface px-4 py-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <StatusIndicator
                      tone={webhookDeliveryTone(delivery.status)}
                      label={webhookDeliveryLabel(delivery.status)}
                      className="text-[12px] font-medium"
                    />
                    <span className="text-[13px] font-medium text-ink">
                      {formatWebhookEventLabel(delivery.event_type)}
                    </span>
                    {delivery.is_test && (
                      <span className="bg-elevated px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-muted">
                        Test
                      </span>
                    )}
                  </div>
                  <span className="font-mono text-[11px] tabular-nums text-ink-subtle">
                    {formatWebhookTimestamp(delivery.triggered_at)}
                  </span>
                </div>

                <div className="flex flex-wrap items-center gap-4 font-mono text-[11px] tabular-nums text-ink-muted">
                  <span>
                    HTTP:{" "}
                    <strong className="font-medium text-ink">{delivery.http_status ?? "—"}</strong>
                  </span>
                  <span>
                    Attempts: <strong className="font-medium text-ink">{delivery.attempts}</strong>
                  </span>
                  <span>
                    Duration:{" "}
                    <strong className="font-medium text-ink">{delivery.duration_ms}ms</strong>
                  </span>
                  <span>Format: {formatWebhookPayloadLabel(delivery.payload_format)}</span>
                </div>

                {delivery.error_message && (
                  <div className="border-l-2 border-status-err bg-canvas px-3 py-2 font-mono text-[11px] text-status-err">
                    {delivery.error_message}
                  </div>
                )}

                {delivery.response_body && (
                  <pre className="max-h-28 overflow-auto bg-canvas px-3 py-2 font-mono text-[11px] text-ink-muted">
                    {delivery.response_body}
                  </pre>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </Drawer>
  );
}
