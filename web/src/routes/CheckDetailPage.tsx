import { CheckFormDrawer } from "@/components/checks/CheckFormDrawer";
import { LatencySparkline } from "@/components/checks/LatencySparkline";
import { Button } from "@/components/ui/button";
import { MarkdownView } from "@/components/ui/markdown";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { EntityDeleteModal } from "@/components/wiki/EntityDeleteModal";
import { EntityWikiSection } from "@/components/wiki/EntityWikiSection";
import {
  type CheckMetricsWindow,
  deleteCheck,
  getCheck,
  getCheckHistory,
  getCheckMetrics,
  listCheckResults,
  runCheckNow,
  updateCheck,
} from "@/lib/api/client";
import {
  SNOOZE_PRESETS,
  computeSnoozeUntilISO,
  formatCheckType,
  formatConditionSummary,
  formatGapDuration,
  formatIntervalSeconds,
  formatUptimePercent,
  isCheckPaused,
  isHTTPSTarget,
  resolveCheckHealth,
  uptimeToneClass,
} from "@/lib/checks";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import {
  AlertTriangle,
  ChevronRight,
  Clock,
  Link2,
  Pause,
  Pencil,
  Play,
  Trash2,
} from "lucide-react";
import { useEffect, useState } from "react";

export function CheckDetailPage() {
  const { checkId } = useParams({ strict: false }) as { checkId: string };
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [editingNotes, setEditingNotes] = useState(false);
  const [notesDraft, setNotesDraft] = useState("");
  const [notesTab, setNotesTab] = useState<"write" | "preview">("write");
  const [snoozeMinutes, setSnoozeMinutes] = useState<number>(60);
  const [metricsWindow, setMetricsWindow] = useState<CheckMetricsWindow>("24h");

  const checkQuery = useQuery({
    queryKey: ["checks", "detail", checkId],
    queryFn: () => getCheck(checkId),
    retry: false,
  });

  const metricsQuery = useQuery({
    queryKey: ["checks", "metrics", checkId, metricsWindow],
    queryFn: () => getCheckMetrics(checkId, metricsWindow),
    retry: false,
  });

  const resultsQuery = useQuery({
    queryKey: ["checks", "results", checkId],
    queryFn: () => listCheckResults(checkId, 50, 0),
    retry: false,
  });

  const historyQuery = useQuery({
    queryKey: ["checks", "history", checkId],
    queryFn: () => getCheckHistory(checkId, 50),
    retry: false,
  });

  const runNowMutation = useMutation({
    mutationFn: () => runCheckNow(checkId),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const updateCheckMutation = useMutation({
    mutationFn: (payload: {
      enabled?: boolean;
      snooze_until?: string;
      clear_snooze?: boolean;
      target?: string;
      clear_orphaned?: boolean;
    }) => updateCheck(checkId, payload),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["checks", "detail", checkId], updated);
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const saveNotesMutation = useMutation({
    mutationFn: (notes: string) => updateCheck(checkId, { notes }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["checks", "detail", checkId], updated);
      setEditingNotes(false);
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteCheck(checkId),
    onSuccess: async () => {
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
      await navigate({ to: "/checks" });
    },
  });

  useEffect(() => {
    void checkId;
    setEditingNotes(false);
    setNotesDraft("");
    setNotesTab("write");
    setEditDrawerOpen(false);
    setDeleteModalOpen(false);
  }, [checkId]);

  if (checkQuery.isLoading) {
    return (
      <div className="space-y-4">
        <div className="h-7 w-64 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-48 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (checkQuery.isError || !checkQuery.data) {
    return (
      <div className="space-y-4">
        <div className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err">
          {checkQuery.error instanceof Error ? checkQuery.error.message : "Check not found."}
        </div>
        <Link to="/checks" className="text-[13px] text-accent hover:underline">
          Back to Checks
        </Link>
      </div>
    );
  }

  const check = checkQuery.data;
  const health = resolveCheckHealth(check.health);
  const paused = isCheckPaused(check);
  const isHTTPSCheck = check.type === "http" && isHTTPSTarget(check.target);
  const results = resultsQuery.data?.items ?? [];
  const transitions = historyQuery.data?.transitions ?? [];
  const gaps = historyQuery.data?.gaps ?? [];

  return (
    <div className="space-y-8">
      <div className="space-y-3">
        <nav
          aria-label="Breadcrumb"
          className="flex items-center gap-1.5 text-[12px] text-ink-muted"
        >
          <Link to="/checks" className="hover:text-ink">
            Checks
          </Link>
          <ChevronRight size={13} strokeWidth={1.5} />
          <span className="text-ink">{check.name}</span>
        </nav>

        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center gap-3">
              <h1 className="text-xl font-semibold tracking-tight text-ink">{check.name}</h1>
              <StatusIndicator tone={health.tone} label={health.label} className="font-medium" />
              {!check.enabled && (
                <span className="bg-surface px-2 py-0.5 text-[11px] font-medium text-ink-muted">
                  Disabled
                </span>
              )}
              {check.snooze_until && (
                <span className="bg-surface px-2 py-0.5 font-mono text-[11px] tabular-nums text-ink-muted">
                  Snoozed until {formatUTCTimestamp(check.snooze_until)}
                </span>
              )}
              {check.orphaned && (
                <span className="bg-surface px-2 py-0.5 text-[11px] font-medium text-status-warn">
                  Orphaned
                </span>
              )}
              {isHTTPSCheck && !check.verify_tls && (
                <span className="bg-surface px-2 py-0.5 text-[11px] font-medium text-status-warn">
                  TLS verification off
                </span>
              )}
            </div>
            <p className="font-mono text-[13px] text-ink-muted">
              {formatCheckType(check.type)}
              {check.http_method ? ` · ${check.http_method}` : ""}
              {check.dns_record_type ? ` · ${check.dns_record_type}` : ""} · {check.target}
              {check.dns_resolver ? ` · resolver ${check.dns_resolver}` : ""}
            </p>
            {check.entity_type && check.entity_id && (
              <p className="flex items-center gap-1.5 text-[12px] text-ink-muted">
                <Link2 size={13} strokeWidth={1.5} />
                <span>Linked Entity:</span>
                {check.entity_detail_url ? (
                  <Link
                    to={check.entity_detail_url as "/nodes"}
                    className="font-medium text-ink hover:text-accent hover:underline"
                  >
                    {check.entity_label || `${check.entity_type}:${check.entity_id}`}
                  </Link>
                ) : (
                  <span className="font-medium text-ink">
                    {check.entity_label || `${check.entity_type}:${check.entity_id}`}
                  </span>
                )}
              </p>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="primary"
              size="sm"
              disabled={runNowMutation.isPending || paused}
              title={paused ? "Paused Checks do not run" : undefined}
              onClick={() => runNowMutation.mutate()}
            >
              <Play size={14} strokeWidth={1.5} />
              {runNowMutation.isPending ? "Running..." : "Run now"}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              disabled={updateCheckMutation.isPending}
              onClick={() =>
                updateCheckMutation.mutate(
                  paused ? { enabled: true, clear_snooze: true } : { enabled: false },
                )
              }
            >
              {paused ? (
                <Play size={14} strokeWidth={1.5} />
              ) : (
                <Pause size={14} strokeWidth={1.5} />
              )}
              {paused ? "Resume" : "Pause"}
            </Button>
            <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
              <Pencil size={14} strokeWidth={1.5} />
              Edit
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className="text-ink-muted hover:text-status-err"
              onClick={() => setDeleteModalOpen(true)}
            >
              <Trash2 size={14} strokeWidth={1.5} />
              Delete
            </Button>
          </div>
        </div>
      </div>

      {check.orphaned && (
        <output className="flex flex-wrap items-center justify-between gap-3 border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px]">
          <div className="flex items-start gap-2">
            <AlertTriangle
              size={16}
              strokeWidth={1.5}
              className="mt-0.5 shrink-0 text-status-warn"
            />
            <div className="space-y-0.5">
              <p className="font-medium text-ink">Orphaned Check</p>
              <p className="text-[12px] text-ink-muted">
                The linked Entity was deleted. This Check was unlinked and continues running with
                its own target.
              </p>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Button
              variant="secondary"
              size="sm"
              disabled={updateCheckMutation.isPending}
              onClick={() => updateCheckMutation.mutate({ clear_orphaned: true })}
            >
              Dismiss
            </Button>
          </div>
        </output>
      )}

      {check.drift && (
        <output className="flex flex-wrap items-center justify-between gap-3 border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px]">
          <div className="flex items-start gap-2">
            <AlertTriangle
              size={16}
              strokeWidth={1.5}
              className="mt-0.5 shrink-0 text-status-warn"
            />
            <div className="space-y-0.5">
              <p className="font-medium text-ink">Target drift detected</p>
              <p className="text-[12px] text-ink-muted">
                {check.drift.reason}. Current target is{" "}
                <span className="font-mono text-ink">{check.target}</span>, while the linked Entity
                now points to{" "}
                <span className="font-mono text-ink">{check.drift.expected_target}</span>.
              </p>
            </div>
          </div>
          <Button
            variant="secondary"
            size="sm"
            disabled={updateCheckMutation.isPending}
            onClick={() =>
              check.drift && updateCheckMutation.mutate({ target: check.drift.expected_target })
            }
          >
            Update to {check.drift.expected_target}
          </Button>
        </output>
      )}

      {runNowMutation.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
        >
          {runNowMutation.error instanceof Error
            ? runNowMutation.error.message
            : "Failed to run check."}
        </div>
      )}

      {updateCheckMutation.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
        >
          {updateCheckMutation.error instanceof Error
            ? updateCheckMutation.error.message
            : "Failed to update pause state."}
        </div>
      )}

      <section className="flex flex-wrap items-center justify-between gap-4 bg-surface px-5 py-3.5">
        <div className="space-y-0.5">
          <p className="text-[12px] font-medium text-ink">Maintenance &amp; Snooze</p>
          <p className="text-[12px] text-ink-muted">
            {check.snooze_until
              ? `Snoozed until ${formatUTCTimestamp(check.snooze_until)}. Paused periods are recorded as no-data gaps.`
              : !check.enabled
                ? "Check is disabled and will not run or send alerts until resumed."
                : "Temporarily silence this Check for planned work without alerts or uptime impact."}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select
            aria-label="Snooze duration"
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
            disabled={updateCheckMutation.isPending}
            onClick={() =>
              updateCheckMutation.mutate({
                enabled: true,
                snooze_until: computeSnoozeUntilISO(snoozeMinutes),
              })
            }
          >
            <Clock size={13} strokeWidth={1.5} />
            Snooze
          </Button>
          {check.snooze_until && (
            <Button
              variant="ghost"
              size="sm"
              disabled={updateCheckMutation.isPending}
              onClick={() => updateCheckMutation.mutate({ clear_snooze: true })}
            >
              Clear snooze
            </Button>
          )}
        </div>
      </section>

      <section className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="space-y-0.5">
            <h2 className="text-[14px] font-semibold text-ink">Uptime &amp; Response Time</h2>
            <p className="text-[12px] text-ink-muted">
              Gap periods (Homa downtime and paused periods) are excluded from uptime percentages.
              Windows beyond raw retention are computed from hourly rollups.
            </p>
          </div>
          <fieldset aria-label="Latency window" className="inline-flex bg-surface">
            {(["24h", "7d", "30d"] as const).map((win) => (
              <button
                key={win}
                type="button"
                aria-pressed={metricsWindow === win}
                onClick={() => setMetricsWindow(win)}
                className={`cursor-pointer px-3 py-1 font-mono text-[12px] transition-colors ${
                  metricsWindow === win
                    ? "bg-accent text-white"
                    : "text-ink-muted hover:bg-elevated hover:text-ink"
                }`}
              >
                {win}
              </button>
            ))}
          </fieldset>
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          {(
            [
              { label: "24h Uptime", data: metricsQuery.data?.uptime_24h },
              { label: "7d Uptime", data: metricsQuery.data?.uptime_7d },
              { label: "30d Uptime", data: metricsQuery.data?.uptime_30d },
            ] as const
          ).map(({ label, data }) => (
            <div key={label} className="space-y-1 bg-surface px-5 py-4">
              <p className="text-[11px] font-medium uppercase tracking-wider text-ink-faint">
                {label}
              </p>
              <p
                className={`font-mono text-2xl font-semibold tabular-nums ${uptimeToneClass(
                  data?.uptime_percent,
                )}`}
              >
                {formatUptimePercent(data?.uptime_percent)}
              </p>
              <p className="font-mono text-[11px] tabular-nums text-ink-faint">
                {data && data.total_count > 0
                  ? `${data.passed_count} / ${data.total_count} runs passed`
                  : "No runs in window"}
                {data && data.gap_seconds > 0
                  ? ` · excl. ${formatGapDuration(data.gap_seconds)} gap`
                  : ""}
              </p>
            </div>
          ))}
        </div>

        <div className="space-y-3 bg-surface px-5 py-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-[12px] font-medium text-ink">Response Time ({metricsWindow})</p>
            <div className="flex flex-wrap items-center gap-4 font-mono text-[12px] tabular-nums text-ink-muted">
              <span>
                Min:{" "}
                <strong className="font-medium text-ink">
                  {metricsQuery.data?.min_response_time_ms !== undefined
                    ? `${metricsQuery.data.min_response_time_ms}ms`
                    : "—"}
                </strong>
              </span>
              <span>
                Avg:{" "}
                <strong className="font-medium text-ink">
                  {metricsQuery.data?.avg_response_time_ms !== undefined
                    ? `${metricsQuery.data.avg_response_time_ms}ms`
                    : "—"}
                </strong>
              </span>
              <span>
                Max:{" "}
                <strong className="font-medium text-ink">
                  {metricsQuery.data?.max_response_time_ms !== undefined
                    ? `${metricsQuery.data.max_response_time_ms}ms`
                    : "—"}
                </strong>
              </span>
            </div>
          </div>

          {metricsQuery.isLoading ? (
            <div className="h-24 w-full animate-pulse bg-elevated" />
          ) : (metricsQuery.data?.latency_points ?? []).length === 0 ? (
            <p className="py-6 text-center text-[12px] text-ink-faint">
              No latency samples recorded in the {metricsWindow} window yet.
            </p>
          ) : (
            <div className="space-y-2">
              <LatencySparkline
                points={(metricsQuery.data?.latency_points ?? []).map((pt) => ({
                  timestamp: pt.timestamp,
                  valueMs: pt.avg_response_time_ms,
                  passed: pt.pass_rate >= 0.5,
                }))}
                width={640}
                height={96}
                showArea
                className="h-24 w-full"
                ariaLabel={`${check.name} ${metricsWindow} response time chart`}
              />
              {metricsQuery.data?.latency_points?.some((pt) => pt.source === "rollup") && (
                <p className="text-[11px] text-ink-faint">
                  Includes hourly rolled-up aggregates for periods beyond the raw retention window.
                </p>
              )}
            </div>
          )}
        </div>
      </section>

      <section className="grid grid-cols-2 gap-4 bg-surface p-5 sm:grid-cols-4">
        <div className="space-y-1">
          <p className="text-[11px] uppercase tracking-wider text-ink-faint">Interval / Timeout</p>
          <p className="font-mono text-[14px] tabular-nums text-ink">
            {formatIntervalSeconds(check.interval_seconds)} / {check.timeout_seconds}s
          </p>
        </div>
        <div className="space-y-1">
          <p className="text-[11px] uppercase tracking-wider text-ink-faint">Thresholds</p>
          <p className="font-mono text-[14px] tabular-nums text-ink">
            {check.failure_threshold} fail / {check.success_threshold} pass
          </p>
        </div>
        <div className="space-y-1">
          <p className="text-[11px] uppercase tracking-wider text-ink-faint">Last Response</p>
          <p className="font-mono text-[14px] tabular-nums text-ink">
            {check.last_response_time_ms !== undefined ? `${check.last_response_time_ms}ms` : "—"}
          </p>
        </div>
        <div className="space-y-1">
          <p className="text-[11px] uppercase tracking-wider text-ink-faint">Consecutive Streak</p>
          <p className="font-mono text-[14px] tabular-nums text-ink">
            {check.consecutive_failures > 0
              ? `${check.consecutive_failures} failed`
              : check.consecutive_successes > 0
                ? `${check.consecutive_successes} passed`
                : "0"}
          </p>
        </div>
        {isHTTPSCheck && (
          <div className="space-y-1">
            <p className="text-[11px] uppercase tracking-wider text-ink-faint">TLS Verification</p>
            <p
              className={`text-[14px] font-medium ${check.verify_tls ? "text-ink" : "text-status-warn"}`}
            >
              {check.verify_tls ? "Enabled" : "Disabled"}
            </p>
          </div>
        )}
      </section>

      <section className="space-y-3">
        <h2 className="text-[14px] font-semibold text-ink">Conditions (AND)</h2>
        <div className="flex flex-wrap gap-2">
          {(check.conditions ?? []).map((cond, idx) => (
            <span
              key={`${cond.field}-${cond.operator}-${idx}`}
              className="bg-surface px-2.5 py-1 font-mono text-[12px] text-ink"
            >
              {formatConditionSummary(cond)}
            </span>
          ))}
        </div>
      </section>

      {check.type === "http" &&
        check.http_auth &&
        (check.http_auth.auth_header_configured ||
          check.http_auth.basic_auth_configured ||
          (check.http_auth.headers?.length ?? 0) > 0) && (
          <section className="space-y-3">
            <h2 className="text-[14px] font-semibold text-ink">HTTP Credentials (Masked)</h2>
            <div className="flex flex-wrap gap-2">
              {check.http_auth.auth_header_configured && (
                <span className="bg-surface px-2.5 py-1 font-mono text-[12px] text-ink">
                  Authorization: {check.http_auth.auth_header_masked || "••••••••"}
                </span>
              )}
              {check.http_auth.basic_auth_configured && (
                <span className="bg-surface px-2.5 py-1 font-mono text-[12px] text-ink">
                  Basic Auth: {check.http_auth.basic_auth_masked || "••••••••"}
                </span>
              )}
              {(check.http_auth.headers ?? []).map((h) => (
                <span
                  key={h.name}
                  className="bg-surface px-2.5 py-1 font-mono text-[12px] text-ink"
                >
                  {h.name}: {h.value_masked}
                </span>
              ))}
            </div>
          </section>
        )}

      <section className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-[14px] font-semibold text-ink">Recent Check Results</h2>
          <span className="text-[12px] tabular-nums text-ink-muted">
            {resultsQuery.data?.total ?? 0} recorded
          </span>
        </div>

        {results.length === 0 ? (
          <div className="bg-surface px-4 py-6 text-[13px] text-ink-muted">
            No Check Results recorded yet. Click Run now to execute this Check immediately.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead>
                <tr className="sticky top-0 border-b border-hairline bg-surface text-[12px] font-medium text-ink-muted">
                  <th className="px-3 py-2">Checked At</th>
                  <th className="px-3 py-2">Outcome</th>
                  <th className="px-3 py-2">Response Time</th>
                  <th className="px-3 py-2">Details</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-hairline/60">
                {results.map((res) => (
                  <tr key={res.id} className="hover:bg-surface/70">
                    <td className="whitespace-nowrap px-3 py-2 font-mono text-[12px] tabular-nums text-ink-muted">
                      {formatUTCTimestamp(res.checked_at)}
                    </td>
                    <td className="whitespace-nowrap px-3 py-2">
                      <StatusIndicator
                        tone={res.passed ? "ok" : "err"}
                        label={res.passed ? "Pass" : "Fail"}
                      />
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 font-mono text-[12px] tabular-nums text-ink-muted">
                      {res.response_time_ms}ms
                    </td>
                    <td className="px-3 py-2 font-mono text-[12px] text-ink-muted">
                      {res.error_message ? (
                        <span className="text-status-err">{res.error_message}</span>
                      ) : (
                        <div className="flex flex-wrap gap-2">
                          {(res.condition_results ?? []).map((cr, idx) => (
                            <span
                              key={`${res.id}-${idx}`}
                              className={cr.passed ? "text-ink-muted" : "text-status-err"}
                            >
                              {cr.field}: {cr.observed} (
                              {cr.passed ? "ok" : `expected ${cr.operator} ${cr.expected}`})
                            </span>
                          ))}
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <div className="space-y-3">
          <h2 className="text-[14px] font-semibold text-ink">State History</h2>
          {transitions.length === 0 ? (
            <div className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
              No Health state transitions recorded yet.
            </div>
          ) : (
            <div className="divide-y divide-hairline/60 bg-surface">
              {transitions.map((tr) => {
                const fromH = resolveCheckHealth(tr.from_health);
                const toH = resolveCheckHealth(tr.to_health);
                return (
                  <div
                    key={tr.id}
                    className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-[13px]"
                  >
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        <StatusIndicator tone={fromH.tone} label={fromH.label} />
                        <span className="text-ink-faint">→</span>
                        <StatusIndicator tone={toH.tone} label={toH.label} />
                      </div>
                      {tr.reason && <p className="text-[12px] text-ink-muted">{tr.reason}</p>}
                    </div>
                    <span className="font-mono text-[12px] tabular-nums text-ink-faint">
                      {formatUTCTimestamp(tr.occurred_at)}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div className="space-y-3">
          <h2 className="text-[14px] font-semibold text-ink">No-Data Gaps</h2>
          {gaps.length === 0 ? (
            <div className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
              No downtime gaps recorded.
            </div>
          ) : (
            <div className="divide-y divide-hairline/60 bg-surface">
              {gaps.map((gap) => (
                <div key={gap.id} className="space-y-1 px-4 py-3 text-[13px]">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium text-ink">
                      {gap.reason === "homa_downtime"
                        ? "Homa downtime"
                        : gap.reason === "paused"
                          ? "Paused"
                          : gap.reason}
                    </span>
                    <span className="font-mono text-[12px] text-ink-faint">no data</span>
                  </div>
                  <p className="font-mono text-[12px] tabular-nums text-ink-muted">
                    {formatUTCTimestamp(gap.started_at)} → {formatUTCTimestamp(gap.ended_at)}
                  </p>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>

      <section className="max-w-3xl space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-[14px] font-semibold text-ink">Notes</h2>
          {!editingNotes && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setNotesDraft(check.notes ?? "");
                setNotesTab("write");
                setEditingNotes(true);
              }}
            >
              <Pencil size={13} strokeWidth={1.5} />
              Edit Notes
            </Button>
          )}
        </div>

        {editingNotes ? (
          <div className="space-y-3 bg-surface p-4">
            <div className="flex items-center gap-4 border-b border-hairline pb-2 text-[12px]">
              <button
                type="button"
                onClick={() => setNotesTab("write")}
                className={
                  notesTab === "write"
                    ? "border-b-2 border-accent pb-1 font-medium text-ink"
                    : "pb-1 text-ink-muted hover:text-ink"
                }
              >
                Write
              </button>
              <button
                type="button"
                onClick={() => setNotesTab("preview")}
                className={
                  notesTab === "preview"
                    ? "border-b-2 border-accent pb-1 font-medium text-ink"
                    : "pb-1 text-ink-muted hover:text-ink"
                }
              >
                Preview
              </button>
            </div>
            {notesTab === "write" ? (
              <textarea
                rows={5}
                value={notesDraft}
                onChange={(e) => setNotesDraft(e.target.value)}
                className="w-full border border-hairline bg-canvas px-3 py-2 text-[13px] text-ink focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent focus:ring-offset-2 focus:ring-offset-canvas"
              />
            ) : (
              <div className="min-h-[100px] bg-canvas p-3">
                <MarkdownView content={notesDraft} />
              </div>
            )}
            <div className="flex justify-end gap-2">
              <Button variant="secondary" size="sm" onClick={() => setEditingNotes(false)}>
                Cancel
              </Button>
              <Button
                variant="primary"
                size="sm"
                disabled={saveNotesMutation.isPending}
                onClick={() => saveNotesMutation.mutate(notesDraft)}
              >
                {saveNotesMutation.isPending ? "Saving..." : "Save Notes"}
              </Button>
            </div>
          </div>
        ) : check.notes ? (
          <div className="bg-surface p-4">
            <MarkdownView content={check.notes} />
          </div>
        ) : (
          <p className="text-[13px] text-ink-muted">No Notes added for this Check yet.</p>
        )}
      </section>

      <EntityWikiSection
        entityType="check"
        entityId={check.id}
        entityLabel={check.name}
        suggestedTitle={check.name}
      />

      <CheckFormDrawer
        open={editDrawerOpen}
        editingCheck={check}
        onClose={() => setEditDrawerOpen(false)}
      />

      <EntityDeleteModal
        open={deleteModalOpen}
        entityType="check"
        entityId={check.id}
        title="Delete Check"
        description={`Delete Check "${check.name}" and all of its recorded Check Results and Health history?`}
        confirmLabel="Delete Check"
        pending={deleteMutation.isPending}
        error={deleteMutation.error}
        onClose={() => setDeleteModalOpen(false)}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  );
}
