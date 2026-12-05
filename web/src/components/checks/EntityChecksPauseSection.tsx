import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { bulkPauseEntityChecks, listChecks } from "@/lib/api/client";
import {
  SNOOZE_PRESETS,
  computeSnoozeUntilISO,
  formatCheckType,
  isCheckPaused,
  resolveCheckHealth,
} from "@/lib/checks";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Clock, Pause, Play } from "lucide-react";
import { useState } from "react";

export interface EntityChecksPauseSectionProps {
  entityType: string;
  entityId: string;
  entityLabel: string;
}

export function EntityChecksPauseSection({
  entityType,
  entityId,
  entityLabel,
}: EntityChecksPauseSectionProps) {
  const queryClient = useQueryClient();
  const [snoozeMinutes, setSnoozeMinutes] = useState<number>(60);

  const checksQuery = useQuery({
    queryKey: ["checks", "entity", entityType, entityId],
    queryFn: () =>
      listChecks({
        entity_type: entityType,
        entity_id: entityId,
        page: 1,
        page_size: 100,
      }),
    retry: false,
  });

  const bulkMutation = useMutation({
    mutationFn: (payload: { action: "pause" | "snooze" | "resume"; snooze_until?: string }) =>
      bulkPauseEntityChecks(entityType, entityId, payload),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const items = checksQuery.data?.items ?? [];
  if (items.length === 0) {
    return null;
  }

  const anyPaused = items.some((chk) => isCheckPaused(chk));
  const allDisabled = items.every((chk) => !chk.enabled);

  return (
    <section className="space-y-3" aria-label={`Checks for ${entityLabel}`}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h2 className="text-[14px] font-semibold text-ink">Checks</h2>
          <span className="font-mono text-[12px] tabular-nums text-ink-muted">
            ({items.length})
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Select
            aria-label={`Snooze duration for ${entityLabel} checks`}
            value={String(snoozeMinutes)}
            onChange={(e) => setSnoozeMinutes(Number(e.target.value))}
            className="h-8 w-32 text-[12px]"
          >
            {SNOOZE_PRESETS.map((preset) => (
              <option key={preset.minutes} value={preset.minutes}>
                {preset.label}
              </option>
            ))}
          </Select>

          <Button
            variant="secondary"
            size="sm"
            disabled={bulkMutation.isPending}
            onClick={() =>
              bulkMutation.mutate({
                action: "snooze",
                snooze_until: computeSnoozeUntilISO(snoozeMinutes),
              })
            }
          >
            <Clock size={13} strokeWidth={1.5} />
            Snooze all
          </Button>

          {!allDisabled && (
            <Button
              variant="secondary"
              size="sm"
              disabled={bulkMutation.isPending}
              onClick={() => bulkMutation.mutate({ action: "pause" })}
            >
              <Pause size={13} strokeWidth={1.5} />
              Pause all
            </Button>
          )}

          {anyPaused && (
            <Button
              variant="secondary"
              size="sm"
              disabled={bulkMutation.isPending}
              onClick={() => bulkMutation.mutate({ action: "resume" })}
            >
              <Play size={13} strokeWidth={1.5} />
              Resume all
            </Button>
          )}
        </div>
      </div>

      {bulkMutation.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-2.5 text-[13px] text-status-err"
        >
          {bulkMutation.error instanceof Error
            ? bulkMutation.error.message
            : "Failed to update checks."}
        </div>
      )}

      <div className="divide-y divide-hairline/60 bg-surface">
        {items.map((check) => {
          const health = resolveCheckHealth(check.health);
          return (
            <div
              key={check.id}
              className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-[13px]"
            >
              <div className="flex flex-wrap items-center gap-3">
                <StatusIndicator tone={health.tone} label={health.label} />
                <Link
                  to="/checks/$checkId"
                  params={{ checkId: check.id }}
                  className="font-medium text-ink hover:text-accent hover:underline"
                >
                  {check.name}
                </Link>
                <span className="font-mono text-[12px] text-ink-muted">
                  {formatCheckType(check.type)} · {check.target}
                </span>
              </div>
              {check.snooze_until ? (
                <span className="font-mono text-[12px] tabular-nums text-ink-muted">
                  Snoozed until {formatUTCTimestamp(check.snooze_until)}
                </span>
              ) : !check.enabled ? (
                <span className="text-[12px] text-ink-muted">Disabled</span>
              ) : null}
            </div>
          );
        })}
      </div>
    </section>
  );
}
