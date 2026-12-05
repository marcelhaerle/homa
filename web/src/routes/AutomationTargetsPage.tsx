import { PlanApplyDrawer } from "@/components/automation/PlanApplyDrawer";
import { TargetFormDrawer } from "@/components/automation/TargetFormDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { Switch } from "@/components/ui/switch";
import {
  type AutomationTarget,
  type ConnectionTestResult,
  deleteAutomationTarget,
  getAutomationTarget,
  listAutomationProviders,
  listAutomationTargets,
  testAutomationTargetConnection,
  updateAutomationTarget,
} from "@/lib/api/client";
import {
  PROVIDER_OPTIONS,
  type ProviderTypeValue,
  formatDeliveryMode,
  formatShortTimestamp,
  formatTargetEndpoint,
  syncStatusLabel,
  syncStatusTone,
  testStatusLabel,
  testStatusTone,
} from "@/lib/automation";
import { useDeepLinkEntity } from "@/lib/use-deep-link-entity";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  type ColumnDef,
  rowPaginationFeature,
  rowSortingFeature,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  GitCompare,
  KeyRound,
  Pencil,
  PlugZap,
  Plus,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { useMemo, useState } from "react";

type SortColumn =
  | "name"
  | "provider_type"
  | "enabled"
  | "auto_sync"
  | "last_test_status"
  | "updated_at";

const targetsTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

interface ActiveTestFeedback {
  targetId: string;
  targetName: string;
  result?: ConnectionTestResult;
  error?: string;
}

export function AutomationTargetsPage() {
  const queryClient = useQueryClient();

  const [search, setSearch] = useState("");
  const [providerFilter, setProviderFilter] = useState<"" | ProviderTypeValue>("");
  const [enabledFilter, setEnabledFilter] = useState<"" | "true" | "false">("");
  const [autoSyncFilter, setAutoSyncFilter] = useState<"" | "true" | "false">("");
  const [sortBy, setSortBy] = useState<SortColumn>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingTarget, setEditingTarget] = useState<AutomationTarget | null>(null);
  const [planTarget, setPlanTarget] = useState<AutomationTarget | null>(null);
  const [targetToDelete, setTargetToDelete] = useState<AutomationTarget | null>(null);
  const [testingTargetId, setTestingTargetId] = useState<string | null>(null);
  const [testFeedback, setTestFeedback] = useState<ActiveTestFeedback | null>(null);

  const { clearParam: clearTargetParam } = useDeepLinkEntity({
    paramName: "target",
    basePath: "/targets",
    queryKeyPrefix: ["automation", "targets", "detail"],
    fetcher: getAutomationTarget,
    onOpen: (target) => {
      setEditingTarget(target);
      setDrawerOpen(true);
    },
  });

  const invalidateTargets = async () => {
    await queryClient.invalidateQueries({ queryKey: ["automation", "targets"] });
  };

  const providersQuery = useQuery({
    queryKey: ["automation", "providers"],
    queryFn: listAutomationProviders,
    retry: false,
  });

  const targetsQuery = useQuery({
    queryKey: [
      "automation",
      "targets",
      "list",
      { search, providerFilter, enabledFilter, autoSyncFilter, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listAutomationTargets({
        search: search.trim() || undefined,
        provider_type: providerFilter || undefined,
        enabled: enabledFilter || undefined,
        auto_sync: autoSyncFilter || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const toggleMutation = useMutation({
    mutationFn: ({
      id,
      payload,
    }: {
      id: string;
      payload: { enabled?: boolean; auto_sync?: boolean };
    }) => updateAutomationTarget(id, payload),
    onSuccess: async () => {
      await invalidateTargets();
    },
  });

  const testMutation = useMutation({
    mutationFn: async (target: AutomationTarget) => {
      setTestingTargetId(target.id);
      const result = await testAutomationTargetConnection(target.id);
      return { target, result };
    },
    onSuccess: async ({ target, result }) => {
      setTestingTargetId(null);
      setTestFeedback({
        targetId: target.id,
        targetName: target.name,
        result,
      });
      await invalidateTargets();
    },
    onError: (err, target) => {
      setTestingTargetId(null);
      setTestFeedback({
        targetId: target.id,
        targetName: target.name,
        error: err instanceof Error ? err.message : "Connection test failed.",
      });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteAutomationTarget,
    onSuccess: async () => {
      if (targetToDelete && testFeedback?.targetId === targetToDelete.id) {
        setTestFeedback(null);
      }
      setTargetToDelete(null);
      await invalidateTargets();
    },
  });

  const hasActiveFilters =
    search.trim() !== "" || providerFilter !== "" || enabledFilter !== "" || autoSyncFilter !== "";

  const resetFilters = () => {
    setSearch("");
    setProviderFilter("");
    setEnabledFilter("");
    setAutoSyncFilter("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof targetsTableFeatures, AutomationTarget, unknown>[]
  >(() => {
    const toggleSort = (column: SortColumn) => {
      if (sortBy === column) {
        setSortDir((prev) => (prev === "asc" ? "desc" : "asc"));
      } else {
        setSortBy(column);
        setSortDir("asc");
      }
      setPage(1);
    };

    const renderSortHeader = (label: string, column: SortColumn) => {
      const active = sortBy === column;
      return (
        <button
          type="button"
          onClick={() => toggleSort(column)}
          aria-label={`Sort by ${label}`}
          className="inline-flex cursor-pointer items-center gap-1.5 uppercase tracking-wider text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          <span>{label}</span>
          {active ? (
            sortDir === "asc" ? (
              <ArrowUp size={16} strokeWidth={1.5} className="text-accent" />
            ) : (
              <ArrowDown size={16} strokeWidth={1.5} className="text-accent" />
            )
          ) : (
            <ArrowUpDown size={16} strokeWidth={1.5} className="opacity-50" />
          )}
        </button>
      );
    };

    return [
      {
        id: "name",
        accessorKey: "name",
        header: () => renderSortHeader("Target", "name"),
        cell: ({ row }) => {
          const target = row.original;
          return (
            <div className="space-y-0.5 py-1">
              <div className="font-mono text-[13px] font-medium text-ink">{target.name}</div>
              <div className="max-w-[320px] truncate font-mono text-[12px] text-ink-muted">
                {formatTargetEndpoint(target)}
              </div>
              {target.notes.trim() !== "" && (
                <p className="max-w-[320px] truncate text-[12px] text-ink-subtle">{target.notes}</p>
              )}
            </div>
          );
        },
      },
      {
        id: "provider_type",
        accessorKey: "provider_type",
        header: () => renderSortHeader("Provider", "provider_type"),
        cell: ({ row }) => {
          const target = row.original;
          const deliveryMode =
            target.provider_type === "caddy" ? target.config?.delivery_mode : undefined;
          return (
            <div className="space-y-1 py-1">
              <div className="text-[13px] font-medium text-ink">{target.provider_display_name}</div>
              {deliveryMode ? (
                <span className="inline-block bg-surface px-2 py-0.5 font-mono text-[11px] text-ink-muted">
                  {formatDeliveryMode(deliveryMode)}
                </span>
              ) : (
                <span className="inline-block bg-surface px-2 py-0.5 font-mono text-[11px] text-ink-muted">
                  HTTP REST API
                </span>
              )}
            </div>
          );
        },
      },
      {
        id: "last_test_status",
        accessorKey: "last_test_status",
        header: () => renderSortHeader("Connection", "last_test_status"),
        cell: ({ row }) => {
          const target = row.original;
          const testedLabel = formatShortTimestamp(target.last_tested_at);
          return (
            <div className="space-y-0.5 py-1">
              <StatusIndicator
                tone={testStatusTone(target.last_test_status)}
                label={testStatusLabel(target.last_test_status)}
              />
              {target.last_test_message && (
                <p
                  title={target.last_test_message}
                  className="max-w-[240px] truncate text-[12px] text-ink-muted"
                >
                  {target.last_test_message}
                </p>
              )}
              {testedLabel && (
                <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                  {testedLabel}
                </div>
              )}
            </div>
          );
        },
      },
      {
        id: "last_sync_status",
        accessorKey: "last_sync_status",
        header: "Sync",
        cell: ({ row }) => {
          const target = row.original;
          const syncedLabel = formatShortTimestamp(target.last_synced_at);
          return (
            <div className="space-y-0.5 py-1">
              <StatusIndicator
                tone={syncStatusTone(target.last_sync_status)}
                label={syncStatusLabel(target.last_sync_status)}
              />
              {syncedLabel && (
                <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                  {syncedLabel}
                </div>
              )}
            </div>
          );
        },
      },
      {
        id: "secrets",
        header: "Credentials",
        cell: ({ row }) => {
          const configuredSecrets = (row.original.secrets ?? []).filter((s) => s.configured);
          if (configuredSecrets.length === 0) {
            return <span className="text-[12px] text-ink-subtle">None</span>;
          }
          return (
            <div className="inline-flex items-center gap-1.5 bg-surface px-2 py-1">
              <KeyRound size={16} strokeWidth={1.5} className="text-ink-subtle" />
              <span className="font-mono text-[12px] text-ink">
                {configuredSecrets[0]?.masked_value ?? "••••••••"}
              </span>
              <span className="text-[11px] text-ink-subtle">({configuredSecrets.length})</span>
            </div>
          );
        },
      },
      {
        id: "auto_sync",
        accessorKey: "auto_sync",
        header: () => renderSortHeader("Auto-Sync", "auto_sync"),
        cell: ({ row }) => {
          const target = row.original;
          return (
            <Switch
              aria-label={`Toggle auto-sync for ${target.name}`}
              checked={target.auto_sync}
              disabled={toggleMutation.isPending}
              onCheckedChange={(checked) =>
                toggleMutation.mutate({ id: target.id, payload: { auto_sync: checked } })
              }
            />
          );
        },
      },
      {
        id: "enabled",
        accessorKey: "enabled",
        header: () => renderSortHeader("Enabled", "enabled"),
        cell: ({ row }) => {
          const target = row.original;
          return (
            <Switch
              aria-label={`Toggle enabled for ${target.name}`}
              checked={target.enabled}
              disabled={toggleMutation.isPending}
              onCheckedChange={(checked) =>
                toggleMutation.mutate({ id: target.id, payload: { enabled: checked } })
              }
            />
          );
        },
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        cell: ({ row }) => {
          const target = row.original;
          const isTesting = testingTargetId === target.id;
          return (
            <div className="flex items-center justify-end gap-1.5">
              <Button
                variant="secondary"
                size="sm"
                aria-label={`Plan and apply ${target.name}`}
                disabled={!target.enabled}
                onClick={() => setPlanTarget(target)}
              >
                <GitCompare size={16} strokeWidth={1.5} />
                <span>Plan</span>
              </Button>
              <Button
                variant="secondary"
                size="sm"
                aria-label={`Test connection for ${target.name}`}
                disabled={isTesting}
                onClick={() => testMutation.mutate(target)}
              >
                <PlugZap size={16} strokeWidth={1.5} />
                <span>{isTesting ? "Testing..." : "Test Connection"}</span>
              </Button>
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${target.name}`}
                onClick={() => {
                  setEditingTarget(target);
                  setDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${target.name}`}
                onClick={() => setTargetToDelete(target)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir, testMutation, testingTargetId, toggleMutation]);

  const data = targetsQuery.data?.items ?? [];
  const total = targetsQuery.data?.total ?? 0;
  const totalPages = targetsQuery.data?.total_pages ?? 0;
  const vaultConfigured = providersQuery.data?.vault_configured ?? true;
  const vaultError = providersQuery.data?.vault_error;
  const providerOptions = useMemo(() => {
    const remote = providersQuery.data?.providers ?? [];
    if (remote.length === 0) {
      return PROVIDER_OPTIONS;
    }
    return remote.map((p) => ({
      value: p.type as ProviderTypeValue,
      label: p.display_name,
    }));
  }, [providersQuery.data?.providers]);

  const table = useTable({
    features: targetsTableFeatures,
    data,
    columns,
    manualSorting: true,
    manualPagination: true,
    pageCount: totalPages,
    state: {
      sorting: [{ id: sortBy, desc: sortDir === "desc" }],
      pagination: { pageIndex: page - 1, pageSize },
    },
  });

  return (
    <div className="space-y-6">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <h2 className="text-2xl font-semibold tracking-tight text-ink">Automation Targets</h2>
          <p className="text-[13px] text-ink-muted">
            Configure Technitium DNS and Caddy target instances with AES-256-GCM encrypted
            credentials, per-target Auto-Sync, and non-mutating connectivity checks.
          </p>
        </div>

        <Button
          variant="primary"
          size="sm"
          onClick={() => {
            setEditingTarget(null);
            setDrawerOpen(true);
          }}
        >
          <Plus size={16} strokeWidth={1.5} />
          <span>New Target</span>
        </Button>
      </section>

      {providersQuery.data && !vaultConfigured && (
        <section
          role="alert"
          className="border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px] text-ink"
        >
          <div className="flex items-start justify-between gap-4">
            <div className="space-y-1">
              <StatusIndicator tone="warn" label="Secrets vault is not configured" />
              <p className="text-ink-muted">
                {vaultError ||
                  "Set HOMA_MASTER_KEY to a 32-byte key (e.g. openssl rand -base64 32) to store or decrypt provider credentials."}
              </p>
            </div>
          </div>
        </section>
      )}

      {testFeedback && (
        <output
          aria-live="polite"
          className={`block border-l-2 bg-surface px-4 py-3 text-[13px] text-ink ${
            testFeedback.result?.ok ? "border-status-ok" : "border-status-err"
          }`}
        >
          <div className="flex items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-3">
                <StatusIndicator
                  tone={testFeedback.result?.ok ? "ok" : "err"}
                  label={
                    testFeedback.result?.ok
                      ? `Connection succeeded · ${testFeedback.targetName}`
                      : `Connection failed · ${testFeedback.targetName}`
                  }
                />
                {testFeedback.result && (
                  <span className="font-mono text-[11px] tabular-nums text-ink-subtle">
                    {testFeedback.result.latency_ms} ms
                  </span>
                )}
              </div>
              <p className="text-ink-muted">{testFeedback.error ?? testFeedback.result?.message}</p>
              {testFeedback.result?.details &&
                Object.keys(testFeedback.result.details).length > 0 && (
                  <div className="flex flex-wrap gap-2 pt-1">
                    {Object.entries(testFeedback.result.details).map(([k, v]) => (
                      <span
                        key={k}
                        className="bg-canvas px-2 py-0.5 font-mono text-[11px] text-ink-muted"
                      >
                        {k}={v}
                      </span>
                    ))}
                  </div>
                )}
            </div>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Dismiss connection test result"
              onClick={() => setTestFeedback(null)}
            >
              <X size={16} strokeWidth={1.5} />
            </Button>
          </div>
        </output>
      )}

      <section className="space-y-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="relative min-w-[220px] flex-1">
            <Search
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-subtle"
            />
            <Input
              type="search"
              aria-label="Search automation targets"
              placeholder="Search target name, provider, endpoint, or notes..."
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              className="pl-9"
            />
          </div>

          <Select
            aria-label="Filter by provider"
            value={providerFilter}
            onChange={(e) => {
              setProviderFilter(e.target.value as "" | ProviderTypeValue);
              setPage(1);
            }}
          >
            <option value="">All providers</option>
            {providerOptions.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </Select>

          <Select
            aria-label="Filter by enabled state"
            value={enabledFilter}
            onChange={(e) => {
              setEnabledFilter(e.target.value as "" | "true" | "false");
              setPage(1);
            }}
          >
            <option value="">All states</option>
            <option value="true">Enabled</option>
            <option value="false">Disabled</option>
          </Select>

          <Select
            aria-label="Filter by Auto-Sync"
            value={autoSyncFilter}
            onChange={(e) => {
              setAutoSyncFilter(e.target.value as "" | "true" | "false");
              setPage(1);
            }}
          >
            <option value="">All Auto-Sync</option>
            <option value="true">Auto-Sync on</option>
            <option value="false">Manual Plan &amp; Apply</option>
          </Select>

          {hasActiveFilters && (
            <Button variant="ghost" size="sm" onClick={resetFilters}>
              <X size={16} strokeWidth={1.5} />
              <span>Clear filters</span>
            </Button>
          )}
        </div>

        {toggleMutation.error instanceof Error && (
          <div
            role="alert"
            className="flex items-center justify-between gap-3 border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            <span>{toggleMutation.error.message}</span>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Dismiss toggle error"
              onClick={() => toggleMutation.reset()}
            >
              <X size={16} strokeWidth={1.5} />
            </Button>
          </div>
        )}

        {targetsQuery.isError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {targetsQuery.error instanceof Error
              ? targetsQuery.error.message
              : "Failed to load automation targets."}
          </div>
        )}

        {targetsQuery.isLoading ? (
          <div aria-label="Loading automation targets" className="space-y-2">
            <div className="h-9 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        ) : data.length === 0 ? (
          <div className="bg-surface px-6 py-12 text-center">
            <p className="text-[14px] font-medium text-ink">
              {hasActiveFilters
                ? "No automation targets match the active filters"
                : "No automation targets yet"}
            </p>
            <p className="mt-1 text-[13px] text-ink-muted">
              {hasActiveFilters
                ? "Adjust or clear filters to inspect configured targets."
                : "Add a Technitium DNS or Caddy target to enable Plan & Apply automation."}
            </p>
          </div>
        ) : (
          <>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[13px]">
                <thead className="sticky top-0 bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  {table.getHeaderGroups().map((headerGroup) => (
                    <tr key={headerGroup.id} className="border-b border-hairline">
                      {headerGroup.headers.map((header) => (
                        <th key={header.id} className="h-9 px-3 font-medium whitespace-nowrap">
                          {header.isPlaceholder
                            ? null
                            : typeof header.column.columnDef.header === "function"
                              ? header.column.columnDef.header(header.getContext())
                              : header.column.columnDef.header}
                        </th>
                      ))}
                    </tr>
                  ))}
                </thead>
                <tbody className="divide-y divide-hairline">
                  {table.getRowModel().rows.map((row) => (
                    <tr key={row.id} className="transition-colors duration-100 hover:bg-surface/80">
                      {row.getAllCells().map((cell) => (
                        <td key={cell.id} className="min-h-10 px-3 py-2 align-middle">
                          {typeof cell.column.columnDef.cell === "function"
                            ? cell.column.columnDef.cell(cell.getContext())
                            : String(cell.getValue() ?? "")}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-hairline pt-3 text-[12px] text-ink-muted">
              <div className="font-mono tabular-nums">
                Showing {total === 0 ? 0 : (page - 1) * pageSize + 1}–
                {Math.min(page * pageSize, total)} of {total} {total === 1 ? "target" : "targets"}
              </div>
              <div className="flex items-center gap-3">
                <div className="inline-flex items-center gap-2">
                  <span>Rows</span>
                  <Select
                    aria-label="Targets per page"
                    value={String(pageSize)}
                    onChange={(e) => {
                      setPageSize(Number(e.target.value));
                      setPage(1);
                    }}
                  >
                    <option value="10">10</option>
                    <option value="25">25</option>
                    <option value="50">50</option>
                  </Select>
                </div>
                <div className="flex items-center gap-1.5">
                  <Button
                    variant="secondary"
                    size="sm"
                    disabled={page <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                  >
                    Previous
                  </Button>
                  <span className="px-2 font-mono tabular-nums text-ink">
                    {page} / {Math.max(1, totalPages)}
                  </span>
                  <Button
                    variant="secondary"
                    size="sm"
                    disabled={totalPages === 0 || page >= totalPages}
                    onClick={() => setPage((p) => p + 1)}
                  >
                    Next
                  </Button>
                </div>
              </div>
            </div>
          </>
        )}
      </section>

      <PlanApplyDrawer
        open={Boolean(planTarget)}
        target={planTarget}
        onClose={() => setPlanTarget(null)}
      />

      <TargetFormDrawer
        open={drawerOpen}
        target={editingTarget}
        providers={providersQuery.data?.providers ?? []}
        vaultConfigured={vaultConfigured}
        vaultError={vaultError}
        onClose={() => {
          setDrawerOpen(false);
          setEditingTarget(null);
          clearTargetParam();
        }}
      />

      <Modal
        open={Boolean(targetToDelete)}
        title="Delete Automation Target"
        description={
          targetToDelete
            ? `Delete automation target "${targetToDelete.name}" and permanently remove all encrypted credentials stored for it?`
            : undefined
        }
        onClose={() => setTargetToDelete(null)}
      >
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
            <Button variant="secondary" size="sm" onClick={() => setTargetToDelete(null)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (targetToDelete) {
                  deleteMutation.mutate(targetToDelete.id);
                }
              }}
              className="bg-status-err text-white hover:bg-status-err/90"
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Target"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
