import { CheckFormDrawer } from "@/components/checks/CheckFormDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type Check, listChecks, runCheckNow, updateCheck } from "@/lib/api/client";
import {
  type CheckType,
  formatCheckType,
  formatIntervalSeconds,
  isCheckPaused,
  resolveCheckHealth,
} from "@/lib/checks";
import { formatUTCTimestamp } from "@/lib/inventory";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Pause, Pencil, Play, Plus, Search } from "lucide-react";
import { useState } from "react";

export function ChecksPage() {
  const queryClient = useQueryClient();

  const [search, setSearch] = useState("");
  const [typeFilter, setTypeFilter] = useState<"" | CheckType>("");
  const [healthFilter, setHealthFilter] = useState<
    "" | "unknown" | "healthy" | "unhealthy" | "paused"
  >("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingCheck, setEditingCheck] = useState<Check | null>(null);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [togglingId, setTogglingId] = useState<string | null>(null);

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

  const handleOpenCreate = () => {
    setEditingCheck(null);
    setDrawerOpen(true);
  };

  const handleOpenEdit = (check: Check) => {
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
            setHealthFilter(e.target.value as "" | "unknown" | "healthy" | "unhealthy" | "paused")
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
            Create an HTTP(S), TCP, DNS, ICMP, or TLS Check to start monitoring targets and tracking
            Health.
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
                      <Link
                        to="/checks/$checkId"
                        params={{ checkId: check.id }}
                        className="hover:text-accent hover:underline"
                      >
                        {check.name}
                      </Link>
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

      <CheckFormDrawer
        open={drawerOpen}
        editingCheck={editingCheck}
        vaultConfigured={checksQuery.data?.vault_configured ?? true}
        vaultError={checksQuery.data?.vault_error}
        onClose={() => setDrawerOpen(false)}
      />
    </div>
  );
}
