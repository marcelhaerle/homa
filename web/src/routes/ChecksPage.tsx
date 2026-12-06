import { CheckFormDrawer } from "@/components/checks/CheckFormDrawer";
import { LatencySparkline } from "@/components/checks/LatencySparkline";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { Switch } from "@/components/ui/switch";
import {
  type Check,
  type CheckSuggestion,
  ignoreCheckSuggestion,
  listCheckSuggestions,
  listChecks,
  restoreCheckSuggestion,
  runCheckNow,
  suggestionKeyOf,
  toSuggestionKeyInput,
  updateCheck,
} from "@/lib/api/client";
import {
  type CheckType,
  formatCheckType,
  formatConditionSummary,
  formatIntervalSeconds,
  formatUptimePercent,
  isCheckPaused,
  resolveCheckHealth,
  uptimeToneClass,
} from "@/lib/checks";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, EyeOff, Pause, Pencil, Play, Plus, RotateCcw, Search } from "lucide-react";
import { useState } from "react";

export function ChecksPage() {
  const queryClient = useQueryClient();

  const [activeTab, setActiveTab] = useState<"checks" | "suggestions">("checks");
  const [showIgnored, setShowIgnored] = useState(false);
  const [search, setSearch] = useState("");
  const [typeFilter, setTypeFilter] = useState<"" | CheckType>("");
  const [healthFilter, setHealthFilter] = useState<
    "" | "unknown" | "healthy" | "unhealthy" | "paused"
  >("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingCheck, setEditingCheck] = useState<Check | null>(null);
  const [initialSuggestion, setInitialSuggestion] = useState<CheckSuggestion | null>(null);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [togglingId, setTogglingId] = useState<string | null>(null);
  const [pendingSuggestionKey, setPendingSuggestionKey] = useState<string | null>(null);

  const checksQuery = useQuery({
    queryKey: ["checks", "list", { search, type: typeFilter, health: healthFilter }],
    queryFn: () =>
      listChecks({
        search: search.trim() || undefined,
        type: typeFilter || undefined,
        health: healthFilter || undefined,
        page: 1,
        page_size: 100,
      }),
    retry: false,
  });

  const suggestionsQuery = useQuery({
    queryKey: ["checks", "suggestions", { ignored: false }],
    queryFn: () => listCheckSuggestions({ ignored: false }),
    retry: false,
  });

  const ignoredSuggestionsQuery = useQuery({
    queryKey: ["checks", "suggestions", { ignored: true }],
    queryFn: () => listCheckSuggestions({ ignored: true }),
    enabled: activeTab === "suggestions" && showIgnored,
    retry: false,
  });

  const ignoreSuggestionMutation = useMutation({
    mutationFn: (sug: CheckSuggestion) => ignoreCheckSuggestion(toSuggestionKeyInput(sug)),
    onMutate: (sug) => {
      setPendingSuggestionKey(suggestionKeyOf(sug));
    },
    onSettled: () => {
      setPendingSuggestionKey(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const restoreSuggestionMutation = useMutation({
    mutationFn: (sug: CheckSuggestion) => restoreCheckSuggestion(toSuggestionKeyInput(sug)),
    onMutate: (sug) => {
      setPendingSuggestionKey(suggestionKeyOf(sug));
    },
    onSettled: () => {
      setPendingSuggestionKey(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const runNowMutation = useMutation({
    mutationFn: (id: string) => runCheckNow(id),
    onMutate: (id) => {
      setRunningId(id);
    },
    onSettled: () => {
      setRunningId(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const togglePauseMutation = useMutation({
    mutationFn: (check: Check) => {
      if (isCheckPaused(check)) {
        return updateCheck(check.id, { enabled: true, clear_snooze: true });
      }
      return updateCheck(check.id, { enabled: false });
    },
    onMutate: (check) => {
      setTogglingId(check.id);
    },
    onSettled: () => {
      setTogglingId(null);
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });

  const items = checksQuery.data?.items ?? [];
  const suggestions = suggestionsQuery.data?.items ?? [];
  const displayedSuggestions = showIgnored
    ? (ignoredSuggestionsQuery.data?.items ?? [])
    : suggestions;
  const displayedSuggestionsLoading = showIgnored
    ? ignoredSuggestionsQuery.isLoading
    : suggestionsQuery.isLoading;

  const handleOpenCreate = () => {
    setEditingCheck(null);
    setInitialSuggestion(null);
    setDrawerOpen(true);
  };

  const handleOpenCreateFromSuggestion = (sug: CheckSuggestion) => {
    setEditingCheck(null);
    setInitialSuggestion(sug);
    setDrawerOpen(true);
  };

  const handleOpenEdit = (check: Check) => {
    setInitialSuggestion(null);
    setEditingCheck(check);
    setDrawerOpen(true);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-xl font-semibold tracking-tight text-ink">Checks</h1>
          <p className="text-[13px] text-ink-muted">
            Recurring HTTP(S), TCP, DNS, ICMP, and TLS-certificate Checks with typed Conditions and
            threshold-based Health.
          </p>
        </div>
        <Button variant="primary" size="sm" onClick={handleOpenCreate}>
          <Plus size={15} strokeWidth={1.5} />
          New Check
        </Button>
      </div>

      <div className="flex items-center gap-6 border-b border-hairline" role="tablist">
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "checks"}
          onClick={() => setActiveTab("checks")}
          className={`pb-2.5 text-[13px] font-medium transition-colors ${
            activeTab === "checks"
              ? "border-b-2 border-accent text-ink"
              : "text-ink-muted hover:text-ink"
          }`}
        >
          Checks
          <span className="ml-1.5 font-mono text-[11px] tabular-nums text-ink-faint">
            ({checksQuery.data?.total ?? items.length})
          </span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "suggestions"}
          onClick={() => setActiveTab("suggestions")}
          className={`pb-2.5 text-[13px] font-medium transition-colors ${
            activeTab === "suggestions"
              ? "border-b-2 border-accent text-ink"
              : "text-ink-muted hover:text-ink"
          }`}
        >
          Suggested Checks
          <span className="ml-1.5 font-mono text-[11px] tabular-nums text-ink-faint">
            ({suggestions.length})
          </span>
        </button>
      </div>

      {activeTab === "suggestions" ? (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-[13px] text-ink-muted">
              {showIgnored
                ? "Ignored Suggestions hidden from active review lists. Restore any Suggestion to bring it back."
                : "Recommended Checks derived from your inventory. Suggestions are never created automatically and disappear once any Check covers their target."}
            </p>
            <div className="inline-flex items-center gap-2 text-[13px] text-ink-muted">
              <label htmlFor="show-ignored-suggestions" className="cursor-pointer">
                Show ignored
              </label>
              <Switch
                id="show-ignored-suggestions"
                aria-label="Show ignored"
                checked={showIgnored}
                onCheckedChange={setShowIgnored}
              />
            </div>
          </div>
          {displayedSuggestionsLoading ? (
            <div className="space-y-2">
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          ) : displayedSuggestions.length === 0 ? (
            <div className="bg-surface px-6 py-10 text-center space-y-2">
              <p className="text-[14px] font-medium text-ink">
                {showIgnored ? "No ignored Suggestions" : "No suggested Checks"}
              </p>
              <p className="text-[13px] text-ink-muted">
                {showIgnored
                  ? "Ignored Suggestions will appear here so you can review or restore them."
                  : "All eligible Nodes, Services, DNS Records, and Proxy Routes are already covered."}
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[13px]">
                <thead>
                  <tr className="sticky top-0 border-b border-hairline bg-surface text-[12px] font-medium text-ink-muted">
                    <th className="px-3 py-2.5">Entity</th>
                    <th className="px-3 py-2.5">Suggested Check</th>
                    <th className="px-3 py-2.5">Type</th>
                    <th className="px-3 py-2.5">Target</th>
                    <th className="px-3 py-2.5">Conditions</th>
                    <th className="px-3 py-2.5 text-right">Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-hairline/60">
                  {displayedSuggestions.map((sug) => {
                    const key = suggestionKeyOf(sug);
                    const isPending = pendingSuggestionKey === key;
                    return (
                      <tr key={key} className="hover:bg-surface/70">
                        <td className="px-3 py-2.5">
                          <div className="font-medium text-ink">{sug.entity_label}</div>
                          <div className="font-mono text-[11px] text-ink-faint">
                            {sug.entity_type}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 font-medium text-ink">{sug.name}</td>
                        <td className="whitespace-nowrap px-3 py-2.5 font-mono text-[12px] text-ink-muted">
                          {formatCheckType(sug.type)}
                        </td>
                        <td className="max-w-xs truncate px-3 py-2.5 font-mono text-[12px] text-ink-muted">
                          {sug.target}
                        </td>
                        <td className="px-3 py-2.5 font-mono text-[12px] text-ink-muted">
                          {(sug.conditions ?? []).map(formatConditionSummary).join(" AND ")}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 text-right">
                          <div className="inline-flex items-center justify-end gap-1.5">
                            {showIgnored ? (
                              <Button
                                variant="secondary"
                                size="sm"
                                disabled={isPending}
                                onClick={() => restoreSuggestionMutation.mutate(sug)}
                              >
                                <RotateCcw size={13} strokeWidth={1.5} />
                                Restore
                              </Button>
                            ) : (
                              <>
                                <Button
                                  variant="secondary"
                                  size="sm"
                                  onClick={() => handleOpenCreateFromSuggestion(sug)}
                                >
                                  <Plus size={13} strokeWidth={1.5} />
                                  Create
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  disabled={isPending}
                                  onClick={() => ignoreSuggestionMutation.mutate(sug)}
                                >
                                  <EyeOff size={13} strokeWidth={1.5} />
                                  Ignore
                                </Button>
                              </>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <div className="relative min-w-[220px] flex-1 max-w-sm">
              <Search
                size={15}
                strokeWidth={1.5}
                className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-ink-faint"
              />
              <Input
                aria-label="Search checks"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter by name, target, or notes..."
                className="pl-9"
              />
            </div>

            <Select
              aria-label="Filter by check type"
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value as "" | CheckType)}
              className="w-36"
            >
              <option value="">All types</option>
              <option value="http">HTTP(S)</option>
              <option value="tcp">TCP</option>
              <option value="dns">DNS</option>
              <option value="icmp">ICMP</option>
              <option value="tls">TLS</option>
            </Select>

            <Select
              aria-label="Filter by health"
              value={healthFilter}
              onChange={(e) =>
                setHealthFilter(
                  e.target.value as "" | "unknown" | "healthy" | "unhealthy" | "paused",
                )
              }
              className="w-40"
            >
              <option value="">All health</option>
              <option value="healthy">Healthy</option>
              <option value="unhealthy">Unhealthy</option>
              <option value="paused">Paused</option>
              <option value="unknown">Unknown</option>
            </Select>
          </div>

          {checksQuery.isError && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
            >
              {checksQuery.error instanceof Error
                ? checksQuery.error.message
                : "Failed to load checks."}
            </div>
          )}

          {checksQuery.isLoading ? (
            <div className="space-y-2">
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          ) : items.length === 0 ? (
            <div className="bg-surface px-6 py-10 text-center space-y-3">
              <p className="text-[14px] font-medium text-ink">No Checks configured</p>
              <p className="text-[13px] text-ink-muted">
                Create an HTTP(S), TCP, DNS, ICMP, or TLS Check to start monitoring targets and
                tracking Health.
              </p>
              <div className="pt-1">
                <Button variant="primary" size="sm" onClick={handleOpenCreate}>
                  <Plus size={15} strokeWidth={1.5} />
                  New Check
                </Button>
              </div>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[13px]">
                <thead>
                  <tr className="sticky top-0 border-b border-hairline bg-surface text-[12px] font-medium text-ink-muted">
                    <th className="px-3 py-2.5">Health</th>
                    <th className="px-3 py-2.5">Name</th>
                    <th className="px-3 py-2.5">Type</th>
                    <th className="px-3 py-2.5">Target</th>
                    <th className="px-3 py-2.5">Interval</th>
                    <th className="px-3 py-2.5">Uptime (24h / 7d / 30d)</th>
                    <th className="px-3 py-2.5">Latency</th>
                    <th className="px-3 py-2.5">Last Result</th>
                    <th className="px-3 py-2.5 text-right">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-hairline/60">
                  {items.map((check) => {
                    const health = resolveCheckHealth(check.health);
                    const paused = isCheckPaused(check);
                    const isRunning = runningId === check.id;
                    const isToggling = togglingId === check.id;
                    return (
                      <tr key={check.id} className="hover:bg-surface/70">
                        <td className="whitespace-nowrap px-3 py-2.5">
                          <div className="space-y-0.5">
                            <StatusIndicator tone={health.tone} label={health.label} />
                            {check.snooze_until && (
                              <p className="font-mono text-[11px] tabular-nums text-ink-faint">
                                Until {formatUTCTimestamp(check.snooze_until)}
                              </p>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 font-medium text-ink">
                          <div className="space-y-0.5">
                            <div className="flex flex-wrap items-center gap-2">
                              <Link
                                to="/checks/$checkId"
                                params={{ checkId: check.id }}
                                className="hover:text-accent hover:underline"
                              >
                                {check.name}
                              </Link>
                              {check.orphaned && (
                                <span className="bg-surface px-1.5 py-0.5 text-[11px] font-medium text-status-warn">
                                  Orphaned
                                </span>
                              )}
                              {check.drift && (
                                <span
                                  title={`Linked Entity target is now ${check.drift.expected_target}`}
                                  className="inline-flex items-center gap-1 bg-surface px-1.5 py-0.5 text-[11px] font-medium text-status-warn"
                                >
                                  <AlertTriangle size={11} strokeWidth={1.5} />
                                  Drift
                                </span>
                              )}
                            </div>
                            {check.entity_label && (
                              <p className="text-[11px] font-normal text-ink-faint">
                                {check.entity_label}
                              </p>
                            )}
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 font-mono text-[12px] text-ink-muted">
                          {formatCheckType(check.type)}
                        </td>
                        <td className="max-w-xs truncate px-3 py-2.5 font-mono text-[12px] text-ink-muted">
                          {check.target}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 font-mono text-[12px] tabular-nums text-ink-muted">
                          {formatIntervalSeconds(check.interval_seconds)}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 font-mono text-[12px] tabular-nums">
                          {check.uptime ? (
                            <div className="flex items-center gap-1.5">
                              <span
                                title="24h uptime"
                                className={uptimeToneClass(check.uptime.uptime_24h)}
                              >
                                {formatUptimePercent(check.uptime.uptime_24h)}
                              </span>
                              <span className="text-ink-faint">/</span>
                              <span
                                title="7d uptime"
                                className={uptimeToneClass(check.uptime.uptime_7d)}
                              >
                                {formatUptimePercent(check.uptime.uptime_7d)}
                              </span>
                              <span className="text-ink-faint">/</span>
                              <span
                                title="30d uptime"
                                className={uptimeToneClass(check.uptime.uptime_30d)}
                              >
                                {formatUptimePercent(check.uptime.uptime_30d)}
                              </span>
                            </div>
                          ) : (
                            <span className="text-ink-faint">—</span>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5">
                          <LatencySparkline
                            points={(check.sparkline ?? []).map((pt) => ({
                              timestamp: pt.timestamp,
                              valueMs: pt.response_time_ms,
                              passed: pt.passed,
                            }))}
                            width={96}
                            height={22}
                            ariaLabel={`${check.name} response time sparkline`}
                          />
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 text-[12px] tabular-nums text-ink-muted">
                          {check.last_run_at ? (
                            <div className="flex items-center gap-2">
                              <StatusIndicator
                                tone={check.last_passed ? "ok" : "err"}
                                label={check.last_passed ? "Pass" : "Fail"}
                              />
                              {check.last_response_time_ms !== undefined && (
                                <span className="font-mono text-ink-faint">
                                  {check.last_response_time_ms}ms
                                </span>
                              )}
                              <span className="text-ink-faint">
                                {formatUTCTimestamp(check.last_run_at)}
                              </span>
                            </div>
                          ) : (
                            <span className="text-ink-faint">Never run</span>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2.5 text-right">
                          <div className="inline-flex items-center gap-1">
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={isToggling}
                              onClick={() => togglePauseMutation.mutate(check)}
                              aria-label={paused ? `Resume ${check.name}` : `Pause ${check.name}`}
                            >
                              {paused ? (
                                <Play size={13} strokeWidth={1.5} />
                              ) : (
                                <Pause size={13} strokeWidth={1.5} />
                              )}
                              {paused ? "Resume" : "Pause"}
                            </Button>
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={isRunning || paused}
                              title={paused ? "Paused Checks do not run" : undefined}
                              onClick={() => runNowMutation.mutate(check.id)}
                              aria-label={`Run ${check.name} now`}
                            >
                              <Play size={13} strokeWidth={1.5} />
                              {isRunning ? "Running..." : "Run now"}
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              onClick={() => handleOpenEdit(check)}
                              aria-label={`Edit ${check.name}`}
                            >
                              <Pencil size={14} strokeWidth={1.5} />
                            </Button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}

      <CheckFormDrawer
        open={drawerOpen}
        editingCheck={editingCheck}
        initialSuggestion={initialSuggestion}
        vaultConfigured={checksQuery.data?.vault_configured ?? true}
        vaultError={checksQuery.data?.vault_error}
        onClose={() => {
          setDrawerOpen(false);
          setInitialSuggestion(null);
        }}
      />
    </div>
  );
}
