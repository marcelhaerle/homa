import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  type CheckRetentionRunResult,
  getCheckRetentionSettings,
  runCheckRetentionMaintenance,
  updateCheckRetentionSettings,
} from "@/lib/api/client";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, Save } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";

export function MonitoringRetentionSection() {
  const queryClient = useQueryClient();
  const rawHoursId = useId();
  const rollupDaysId = useId();
  const rollupsEnabledId = useId();

  const [rawHours, setRawHours] = useState("48");
  const [rollupDays, setRollupDays] = useState("90");
  const [rollupsEnabled, setRollupsEnabled] = useState(true);
  const [formError, setFormError] = useState<string | null>(null);
  const [saveNotice, setSaveNotice] = useState<string | null>(null);
  const [lastRunResult, setLastRunResult] = useState<CheckRetentionRunResult | null>(null);

  const settingsQuery = useQuery({
    queryKey: ["checks", "retention"],
    queryFn: getCheckRetentionSettings,
    retry: false,
  });

  useEffect(() => {
    if (!settingsQuery.data) {
      return;
    }
    setRawHours(String(settingsQuery.data.raw_retention_hours));
    setRollupDays(String(settingsQuery.data.rollup_retention_days));
    setRollupsEnabled(settingsQuery.data.rollups_enabled);
  }, [settingsQuery.data]);

  const updateMutation = useMutation({
    mutationFn: updateCheckRetentionSettings,
    onSuccess: async (updated) => {
      queryClient.setQueryData(["checks", "retention"], updated);
      setFormError(null);
      setSaveNotice("Retention settings saved.");
      await queryClient.invalidateQueries({ queryKey: ["checks", "retention"] });
    },
  });

  const runNowMutation = useMutation({
    mutationFn: runCheckRetentionMaintenance,
    onSuccess: async (result) => {
      setLastRunResult(result);
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    setSaveNotice(null);

    const parsedRaw = Number.parseInt(rawHours, 10);
    if (!Number.isFinite(parsedRaw) || parsedRaw < 1 || parsedRaw > 8760) {
      setFormError("Raw Check Results retention must be between 1 and 8760 hours.");
      return;
    }

    const parsedRollup = Number.parseInt(rollupDays, 10);
    if (!Number.isFinite(parsedRollup) || parsedRollup < 1 || parsedRollup > 3650) {
      setFormError("Hourly rollup retention must be between 1 and 3650 days.");
      return;
    }

    updateMutation.mutate({
      raw_retention_hours: parsedRaw,
      rollup_retention_days: parsedRollup,
      rollups_enabled: rollupsEnabled,
    });
  };

  const errorMessage =
    formError ??
    (updateMutation.error instanceof Error ? updateMutation.error.message : null) ??
    (runNowMutation.error instanceof Error ? runNowMutation.error.message : null) ??
    (settingsQuery.error instanceof Error ? settingsQuery.error.message : null);

  return (
    <div className="max-w-2xl space-y-8">
      <section className="space-y-1">
        <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
          Monitoring Storage
        </p>
        <h2 className="text-xl font-semibold tracking-tight text-ink">
          Check Results &amp; Rollup Retention
        </h2>
        <p className="text-[13px] leading-relaxed text-ink-muted">
          Control how long raw Check Results and hourly aggregates are retained. Completed hours are
          rolled up into hourly aggregates (counts, pass rate, min/avg/max latency) and expired rows
          are pruned automatically. Health state and state transitions are never pruned.
        </p>
      </section>

      {settingsQuery.isLoading ? (
        <div className="space-y-3">
          <div className="h-12 w-full animate-pulse bg-surface" />
          <div className="h-12 w-full animate-pulse bg-surface" />
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-6 bg-surface p-6" noValidate>
          {errorMessage && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-elevated px-3.5 py-2.5 text-[13px] text-ink"
            >
              {errorMessage}
            </div>
          )}

          {saveNotice && (
            <output className="block border-l-2 border-status-ok bg-elevated px-3.5 py-2.5 text-[13px] text-ink">
              {saveNotice}
            </output>
          )}

          <div className="space-y-1.5">
            <label htmlFor={rawHoursId} className="block text-[12px] font-medium text-ink-muted">
              Raw Check Results retention (hours)
            </label>
            <Input
              id={rawHoursId}
              type="number"
              min={1}
              max={8760}
              value={rawHours}
              onChange={(e) => {
                setSaveNotice(null);
                setRawHours(e.target.value);
              }}
              className="max-w-xs font-mono tabular-nums"
            />
            <p className="text-[12px] text-ink-faint">
              Default: 48 hours. Individual Check Results older than this window are pruned
              automatically.
            </p>
          </div>

          <div className="space-y-2 pt-2">
            <label
              htmlFor={rollupsEnabledId}
              className="flex cursor-pointer items-start gap-3 text-[13px] text-ink"
            >
              <Checkbox
                id={rollupsEnabledId}
                checked={rollupsEnabled}
                onChange={(e) => {
                  setSaveNotice(null);
                  setRollupsEnabled(e.target.checked);
                }}
                className="mt-0.5"
              />
              <span className="space-y-0.5">
                <span className="block font-medium">Enable hourly rollups</span>
                <span className="block text-[12px] text-ink-muted">
                  Aggregate completed hours before pruning raw results so 7d and 30d uptime and
                  latency charts remain available beyond the raw retention window.
                </span>
              </span>
            </label>
          </div>

          <div className="space-y-1.5">
            <label htmlFor={rollupDaysId} className="block text-[12px] font-medium text-ink-muted">
              Hourly rollup retention (days)
            </label>
            <Input
              id={rollupDaysId}
              type="number"
              min={1}
              max={3650}
              disabled={!rollupsEnabled}
              value={rollupDays}
              onChange={(e) => {
                setSaveNotice(null);
                setRollupDays(e.target.value);
              }}
              className="max-w-xs font-mono tabular-nums disabled:opacity-50"
            />
            <p className="text-[12px] text-ink-faint">
              Default: 90 days. Hourly rollups older than this window are pruned automatically.
            </p>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-2">
            <div className="flex flex-wrap items-center gap-2">
              <Button type="submit" variant="primary" size="sm" disabled={updateMutation.isPending}>
                <Save size={16} strokeWidth={1.5} />
                {updateMutation.isPending ? "Saving..." : "Save Retention Settings"}
              </Button>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                disabled={runNowMutation.isPending}
                onClick={() => runNowMutation.mutate()}
              >
                <RefreshCw size={16} strokeWidth={1.5} />
                {runNowMutation.isPending ? "Running..." : "Run Rollup & Prune Now"}
              </Button>
            </div>
            {settingsQuery.data?.updated_at && (
              <span className="font-mono text-[11px] tabular-nums text-ink-faint">
                Updated {formatUTCTimestamp(settingsQuery.data.updated_at)}
              </span>
            )}
          </div>

          {lastRunResult && (
            <output className="block bg-elevated px-3.5 py-2.5 font-mono text-[12px] tabular-nums text-ink-muted">
              Maintenance complete ({formatUTCTimestamp(lastRunResult.ran_at)}):{" "}
              {lastRunResult.rolled_up_buckets} hourly bucket(s) rolled up,{" "}
              {lastRunResult.pruned_raw_results} raw result(s) pruned,{" "}
              {lastRunResult.pruned_rollups} rollup(s) pruned.
            </output>
          )}
        </form>
      )}
    </div>
  );
}
