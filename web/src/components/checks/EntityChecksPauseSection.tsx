import { CheckFormDrawer } from "@/components/checks/CheckFormDrawer";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type Check,
  type CheckSuggestion,
  bulkPauseEntityChecks,
  getEntityHealth,
  ignoreCheckSuggestion,
  suggestionKeyOf,
  toSuggestionKeyInput,
  updateCheck,
} from "@/lib/api/client";
import {
  SNOOZE_PRESETS,
  computeSnoozeUntilISO,
  formatCheckType,
  formatConditionSummary,
  isCheckPaused,
  resolveCheckHealth,
} from "@/lib/checks";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, Clock, EyeOff, Pause, Play, Plus } from "lucide-react";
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
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [initialSuggestion, setInitialSuggestion] = useState<CheckSuggestion | null>(null);
  const [updatingDriftId, setUpdatingDriftId] = useState<string | null>(null);
  const [ignoringSuggestionKey, setIgnoringSuggestionKey] = useState<string | null>(null);

  const healthQuery = useQuery({
    queryKey: ["checks", "entity-health", entityType, entityId],
    queryFn: () => getEntityHealth(entityType, entityId),
    retry: false,
  });

  const bulkMutation = useMutation({
    mutationFn: (payload: { action: "pause" | "snooze" | "resume"; snooze_until?: string }) =>
      bulkPauseEntityChecks(entityType, entityId, payload),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const resolveDriftMutation = useMutation({
    mutationFn: ({ id, target }: { id: string; target: string }) => updateCheck(id, { target }),
    onMutate: ({ id }) => {
      setUpdatingDriftId(id);
    },
    onSettled: () => {
      setUpdatingDriftId(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const ignoreSuggestionMutation = useMutation({
    mutationFn: (sug: CheckSuggestion) => ignoreCheckSuggestion(toSuggestionKeyInput(sug)),
    onMutate: (sug) => {
      setIgnoringSuggestionKey(suggestionKeyOf(sug));
    },
    onSettled: () => {
      setIgnoringSuggestionKey(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const summary = healthQuery.data;
  const items: Check[] = summary?.checks ?? [];
  const suggestions: CheckSuggestion[] = summary?.suggestions ?? [];
  const derivedHealth = resolveCheckHealth(summary?.health ?? "unknown");

  const anyPaused = items.some((chk) => isCheckPaused(chk));
  const allDisabled = items.length > 0 && items.every((chk) => !chk.enabled);

  return (
    <section className="space-y-4" aria-label={`Checks for ${entityLabel}`}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <h2 className="text-[14px] font-semibold text-ink">Checks</h2>
            <span className="font-mono text-[12px] tabular-nums text-ink-muted">
              ({items.length})
            </span>
          </div>
          <div className="flex items-center gap-1.5 text-[12px] text-ink-muted">
            <span>Health:</span>
            <StatusIndicator
              tone={derivedHealth.tone}
              label={derivedHealth.label}
              className="font-medium text-ink"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {items.length > 0 && (
            <>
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
            </>
          )}

          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              setInitialSuggestion(null);
              setDrawerOpen(true);
            }}
          >
            <Plus size={13} strokeWidth={1.5} />
            New Check
          </Button>
        </div>
      </div>

      {bulkMutation.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-2 text-[12px] text-status-err"
        >
          {bulkMutation.error instanceof Error
            ? bulkMutation.error.message
            : "Failed to update checks."}
        </div>
      )}

      {healthQuery.isLoading ? (
        <div className="space-y-2">
          <div className="h-9 w-full animate-pulse bg-surface" />
        </div>
      ) : items.length > 0 ? (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[13px]">
            <thead>
              <tr className="border-b border-hairline bg-surface text-[12px] font-medium text-ink-muted">
                <th className="px-3 py-2">Health</th>
                <th className="px-3 py-2">Check</th>
                <th className="px-3 py-2">Type</th>
                <th className="px-3 py-2">Target</th>
                <th className="px-3 py-2">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline/60">
              {items.map((chk) => {
                const health = resolveCheckHealth(chk.health);
                return (
                  <tr key={chk.id} className="hover:bg-surface/70">
                    <td className="whitespace-nowrap px-3 py-2">
                      <StatusIndicator tone={health.tone} label={health.label} />
                    </td>
                    <td className="px-3 py-2 font-medium text-ink">
                      <Link
                        to="/checks/$checkId"
                        params={{ checkId: chk.id }}
                        className="hover:text-accent hover:underline"
                      >
                        {chk.name}
                      </Link>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 font-mono text-[12px] text-ink-muted">
                      {formatCheckType(chk.type)}
                    </td>
                    <td className="px-3 py-2 font-mono text-[12px] text-ink-muted">
                      <div className="space-y-1">
                        <div className="max-w-xs truncate">{chk.target}</div>
                        {chk.drift && (
                          <div className="flex flex-wrap items-center gap-2 text-[11px] text-status-warn">
                            <span className="inline-flex items-center gap-1">
                              <AlertTriangle size={12} strokeWidth={1.5} />
                              Drift: Entity is now {chk.drift.expected_target}
                            </span>
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={updatingDriftId === chk.id}
                              onClick={() =>
                                chk.drift &&
                                resolveDriftMutation.mutate({
                                  id: chk.id,
                                  target: chk.drift.expected_target,
                                })
                              }
                            >
                              {updatingDriftId === chk.id ? "Updating..." : "Update target"}
                            </Button>
                          </div>
                        )}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 text-[12px] tabular-nums text-ink-muted">
                      {!chk.enabled
                        ? "Disabled"
                        : chk.snooze_until
                          ? `Snoozed until ${formatUTCTimestamp(chk.snooze_until)}`
                          : "Active"}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="bg-surface px-4 py-3 text-[13px] text-ink-muted">
          No Checks linked to this Entity yet.
        </div>
      )}

      {suggestions.length > 0 && (
        <div className="space-y-2 bg-surface px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-[12px] font-semibold uppercase tracking-wide text-ink-muted">
              Suggested Checks ({suggestions.length})
            </h3>
            <span className="text-[11px] text-ink-faint">
              Suggestions are never created automatically
            </span>
          </div>
          <div className="divide-y divide-hairline/60">
            {suggestions.map((sug) => {
              const key = suggestionKeyOf(sug);
              return (
                <div
                  key={key}
                  className="flex flex-wrap items-center justify-between gap-3 py-2 first:pt-1 last:pb-0"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-2 text-[13px]">
                      <span className="font-medium text-ink">{sug.name}</span>
                      <span className="font-mono text-[11px] text-ink-muted">
                        {formatCheckType(sug.type)}
                      </span>
                      <span className="font-mono text-[12px] text-ink-muted">{sug.target}</span>
                    </div>
                    <p className="text-[12px] text-ink-subtle">
                      {sug.reason}
                      {sug.conditions && sug.conditions.length > 0
                        ? ` · ${sug.conditions.map(formatConditionSummary).join(" AND ")}`
                        : ""}
                    </p>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => {
                        setInitialSuggestion(sug);
                        setDrawerOpen(true);
                      }}
                    >
                      <Plus size={13} strokeWidth={1.5} />
                      Create Check
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={ignoringSuggestionKey === key}
                      onClick={() => ignoreSuggestionMutation.mutate(sug)}
                    >
                      <EyeOff size={13} strokeWidth={1.5} />
                      Ignore
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      <CheckFormDrawer
        open={drawerOpen}
        initialSuggestion={initialSuggestion}
        defaultEntityType={entityType}
        defaultEntityId={entityId}
        defaultEntityLabel={entityLabel}
        onClose={() => {
          setDrawerOpen(false);
          setInitialSuggestion(null);
        }}
      />
    </section>
  );
}
