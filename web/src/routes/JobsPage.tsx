import { JobDetailDrawer } from "@/components/jobs/JobDetailDrawer";
import { JobProgressBar } from "@/components/jobs/JobProgressBar";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type JobRun, listJobs } from "@/lib/api/client";
import {
  JOB_STATUS_OPTIONS,
  type JobStatusValue,
  formatJobDuration,
  formatJobStatus,
  formatJobTriggerActor,
  formatJobType,
  formatTimestamp,
  formatTriggerSource,
  jobStatusTone,
} from "@/lib/jobs";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  type ColumnDef,
  rowPaginationFeature,
  rowSortingFeature,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { ArrowDown, ArrowUp, ArrowUpDown, Search, Terminal, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn = "created_at" | "started_at" | "finished_at" | "status" | "job_type";

const jobsTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function JobsPage() {
  const queryClient = useQueryClient();

  const [search, setSearch] = useState("");
  const [jobTypeFilter, setJobTypeFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState<"" | JobStatusValue>("");
  const [sortBy, setSortBy] = useState<SortColumn>("created_at");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("desc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);
  const [selectedRun, setSelectedRun] = useState<JobRun | null>(null);
  const [liveConnected, setLiveConnected] = useState(false);

  // Subscribe to global job SSE stream so Job History updates live as runs transition.
  useEffect(() => {
    if (typeof EventSource === "undefined") {
      return;
    }
    const source = new EventSource("/api/v1/jobs/events");
    setLiveConnected(true);

    const refresh = () => {
      void queryClient.invalidateQueries({ queryKey: ["jobs", "list"] });
      void queryClient.invalidateQueries({ queryKey: ["jobs", "active"] });
    };
    source.addEventListener("status", refresh);
    source.addEventListener("progress", refresh);
    source.onopen = () => {
      setLiveConnected(true);
    };
    source.onerror = () => {
      setLiveConnected(false);
    };

    return () => {
      setLiveConnected(false);
      source.close();
    };
  }, [queryClient]);

  const jobsQuery = useQuery({
    queryKey: [
      "jobs",
      "list",
      { search, jobTypeFilter, statusFilter, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listJobs({
        search: search.trim() || undefined,
        job_type: jobTypeFilter || undefined,
        status: statusFilter || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const hasActiveFilters = search.trim() !== "" || jobTypeFilter !== "" || statusFilter !== "";

  const resetFilters = () => {
    setSearch("");
    setJobTypeFilter("");
    setStatusFilter("");
    setPage(1);
  };

  const columns = useMemo<ColumnDef<typeof jobsTableFeatures, JobRun, unknown>[]>(() => {
    const toggleSort = (column: SortColumn) => {
      if (sortBy === column) {
        setSortDir((prev) => (prev === "asc" ? "desc" : "asc"));
      } else {
        setSortBy(column);
        setSortDir(column === "created_at" ? "desc" : "asc");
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
        id: "job_type",
        accessorKey: "job_type",
        header: () => renderSortHeader("Job / Target", "job_type"),
        cell: ({ row }) => {
          const run = row.original;
          const inspectLabel = run.target_name || run.id;
          return (
            <div className="space-y-0.5 py-1">
              <button
                type="button"
                aria-label={`Inspect run ${inspectLabel}`}
                onClick={() => setSelectedRun(run)}
                className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium text-ink hover:text-accent">
                    {formatJobType(run.job_type)}
                  </span>
                  {run.target_name && (
                    <span className="font-mono text-[12px] text-ink-muted">{run.target_name}</span>
                  )}
                </div>
              </button>
              {run.error_message && (
                <p className="max-w-[360px] truncate text-[12px] text-status-err">
                  {run.error_message}
                </p>
              )}
            </div>
          );
        },
      },
      {
        id: "status",
        accessorKey: "status",
        header: () => renderSortHeader("Status", "status"),
        cell: ({ row }) => (
          <StatusIndicator
            tone={jobStatusTone(row.original.status)}
            label={formatJobStatus(row.original.status)}
          />
        ),
      },
      {
        id: "progress",
        header: "Progress",
        cell: ({ row }) => {
          const run = row.original;
          if (run.progress_total <= 0) {
            return <span className="font-mono text-[12px] text-ink-subtle">—</span>;
          }
          const pct = Math.min(
            100,
            Math.round((run.progress_completed / run.progress_total) * 100),
          );
          return (
            <div className="w-32 space-y-1">
              <div className="font-mono text-[11px] tabular-nums text-ink-muted">
                {run.progress_completed} / {run.progress_total} · {pct}%
              </div>
              <JobProgressBar
                completed={run.progress_completed}
                total={run.progress_total}
                status={run.status}
              />
            </div>
          );
        },
      },
      {
        id: "trigger",
        header: "Trigger",
        cell: ({ row }) => {
          const run = row.original;
          return (
            <div className="space-y-0.5 py-1">
              <div className="text-[13px] text-ink">{formatJobTriggerActor(run)}</div>
              <div className="font-mono text-[11px] text-ink-subtle">
                {formatTriggerSource(run.trigger_source)}
              </div>
            </div>
          );
        },
      },
      {
        id: "created_at",
        accessorKey: "created_at",
        header: () => renderSortHeader("Started", "created_at"),
        cell: ({ row }) => {
          const run = row.original;
          return (
            <div className="space-y-0.5 py-1 font-mono text-[12px] tabular-nums">
              <div className="text-ink">{formatTimestamp(run.started_at ?? run.queued_at)}</div>
              <div className="text-[11px] text-ink-subtle">
                {formatJobDuration(run.started_at, run.finished_at)}
              </div>
            </div>
          );
        },
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Logs</span>,
        cell: ({ row }) => {
          const run = row.original;
          return (
            <div className="flex justify-end">
              <Button variant="secondary" size="sm" onClick={() => setSelectedRun(run)}>
                <Terminal size={16} strokeWidth={1.5} />
                <span>Logs</span>
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir]);

  const data = jobsQuery.data?.items ?? [];
  const total = jobsQuery.data?.total ?? 0;
  const totalPages = jobsQuery.data?.total_pages ?? 0;
  const availableJobTypes = useMemo(() => {
    const defaults = ["automation_plan", "automation_apply", "network_scan"];
    const set = new Set([...defaults, ...(jobsQuery.data?.job_types ?? [])]);
    return Array.from(set).sort();
  }, [jobsQuery.data?.job_types]);

  const table = useTable({
    features: jobsTableFeatures,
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
          <h2 className="text-2xl font-semibold tracking-tight text-ink">Job History</h2>
          <p className="text-[13px] text-ink-muted">
            Persistent audit trail for automation runs, scheduled jobs, and network scans with live
            SSE log tailing.
          </p>
        </div>

        {liveConnected && (
          <StatusIndicator tone="ok" label="Live" className="text-[12px] text-ink-muted" />
        )}
      </section>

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
              aria-label="Search job history"
              placeholder="Search target, actor, schedule, job type, or error..."
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              className="pl-9"
            />
          </div>

          <Select
            aria-label="Filter by job type"
            value={jobTypeFilter}
            onChange={(e) => {
              setJobTypeFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">All types</option>
            {availableJobTypes.map((jt) => (
              <option key={jt} value={jt}>
                {formatJobType(jt)}
              </option>
            ))}
          </Select>

          <Select
            aria-label="Filter by status"
            value={statusFilter}
            onChange={(e) => {
              setStatusFilter(e.target.value as "" | JobStatusValue);
              setPage(1);
            }}
          >
            <option value="">All statuses</option>
            {JOB_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </Select>

          {hasActiveFilters && (
            <Button variant="ghost" size="sm" onClick={resetFilters}>
              <X size={16} strokeWidth={1.5} />
              <span>Clear filters</span>
            </Button>
          )}
        </div>

        {jobsQuery.isError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {jobsQuery.error instanceof Error
              ? jobsQuery.error.message
              : "Failed to load job history."}
          </div>
        )}

        {jobsQuery.isLoading ? (
          <div aria-label="Loading job history" className="space-y-2">
            <div className="h-9 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        ) : data.length === 0 ? (
          <div className="bg-surface px-6 py-12 text-center">
            <p className="text-[14px] font-medium text-ink">
              {hasActiveFilters ? "No job runs match the active filters" : "No job runs yet"}
            </p>
            <p className="mt-1 text-[13px] text-ink-muted">
              {hasActiveFilters
                ? "Adjust or clear filters to view persisted runs."
                : "Automation Plans, Applies, scheduled jobs, and network scans will appear here with full audit logs."}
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
                {Math.min(page * pageSize, total)} of {total} {total === 1 ? "run" : "runs"}
              </div>
              <div className="flex items-center gap-3">
                <div className="inline-flex items-center gap-2">
                  <span>Rows</span>
                  <Select
                    aria-label="Runs per page"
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

      <JobDetailDrawer
        runId={selectedRun?.id ?? null}
        initialRun={selectedRun}
        onClose={() => setSelectedRun(null)}
      />
    </div>
  );
}
