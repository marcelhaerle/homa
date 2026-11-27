import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type InventoryDNSRecord,
  type InventoryDNSZone,
  acknowledgeDNSRecord,
  deleteDNSRecord,
  listDNSRecords,
} from "@/lib/api/client";
import { type DNSRecordTypeValue, DNS_RECORD_TYPES, formatTTL } from "@/lib/dns";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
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
  Check,
  Link2,
  Pencil,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn =
  | "name"
  | "fqdn"
  | "zone_name"
  | "record_type"
  | "resolved_value"
  | "ttl"
  | "managed"
  | "updated_at";

const dnsRecordsTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

interface DNSRecordsTableProps {
  fixedZoneId?: string;
  initialSearch?: string;
  initialIPChangedOnly?: boolean;
  zones?: InventoryDNSZone[];
  onEdit: (record: InventoryDNSRecord) => void;
}

export function DNSRecordsTable({
  fixedZoneId,
  initialSearch = "",
  initialIPChangedOnly = false,
  zones = [],
  onEdit,
}: DNSRecordsTableProps) {
  const queryClient = useQueryClient();

  const [search, setSearch] = useState(initialSearch);
  const [zoneFilter, setZoneFilter] = useState("");
  const [recordType, setRecordType] = useState<"" | DNSRecordTypeValue>("");
  const [managedFilter, setManagedFilter] = useState<"" | "true" | "false">("");
  const [ipChangedFilter, setIpChangedFilter] = useState<"" | "true" | "false">(
    initialIPChangedOnly ? "true" : "",
  );
  const [sortBy, setSortBy] = useState<SortColumn>(fixedZoneId ? "name" : "fqdn");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);
  const [recordToDelete, setRecordToDelete] = useState<InventoryDNSRecord | null>(null);

  useEffect(() => {
    if (initialSearch) {
      setSearch(initialSearch);
      setPage(1);
    }
  }, [initialSearch]);

  useEffect(() => {
    if (initialIPChangedOnly) {
      setIpChangedFilter("true");
      setPage(1);
    }
  }, [initialIPChangedOnly]);

  const effectiveZoneId = fixedZoneId ?? zoneFilter;

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const deleteMutation = useMutation({
    mutationFn: deleteDNSRecord,
    onSuccess: async () => {
      setRecordToDelete(null);
      await invalidateAll();
    },
  });

  const acknowledgeMutation = useMutation({
    mutationFn: acknowledgeDNSRecord,
    onSuccess: async () => {
      await invalidateAll();
    },
  });

  const recordsQuery = useQuery({
    queryKey: [
      "inventory",
      "dns",
      "records",
      "list",
      {
        zoneId: effectiveZoneId,
        search,
        recordType,
        managedFilter,
        ipChangedFilter,
        sortBy,
        sortDir,
        page,
        pageSize,
      },
    ],
    queryFn: () =>
      listDNSRecords({
        zone_id: effectiveZoneId || undefined,
        search: search.trim() || undefined,
        record_type: recordType || undefined,
        managed: managedFilter || undefined,
        ip_changed: ipChangedFilter || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const hasActiveFilters =
    search.trim() !== "" ||
    (!fixedZoneId && zoneFilter !== "") ||
    recordType !== "" ||
    managedFilter !== "" ||
    ipChangedFilter !== "";

  const resetFilters = () => {
    setSearch("");
    if (!fixedZoneId) {
      setZoneFilter("");
    }
    setRecordType("");
    setManagedFilter("");
    setIpChangedFilter("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof dnsRecordsTableFeatures, InventoryDNSRecord, unknown>[]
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

    const cols: ColumnDef<typeof dnsRecordsTableFeatures, InventoryDNSRecord, unknown>[] = [
      {
        id: "record_type",
        accessorKey: "record_type",
        header: () => renderSortHeader("Type", "record_type"),
        cell: ({ row }) => (
          <span className="bg-surface px-2 py-0.5 font-mono text-[11px] font-medium uppercase text-ink">
            {row.original.record_type}
          </span>
        ),
      },
      {
        id: fixedZoneId ? "name" : "fqdn",
        accessorKey: fixedZoneId ? "name" : "fqdn",
        header: () =>
          fixedZoneId ? renderSortHeader("Name", "name") : renderSortHeader("FQDN", "fqdn"),
        cell: ({ row }) => {
          const rec = row.original;
          return (
            <div className="space-y-0.5 py-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono text-[13px] font-medium text-ink">
                  {fixedZoneId ? rec.name : rec.fqdn}
                </span>
                {rec.ip_changed && (
                  <StatusIndicator tone="warn" label="IP Changed" className="text-[11px]" />
                )}
              </div>
              {!fixedZoneId && (
                <Link
                  to="/dns/$zoneId"
                  params={{ zoneId: rec.zone_id }}
                  className="font-mono text-[11px] text-ink-subtle transition-colors duration-150 hover:text-accent"
                >
                  {rec.zone_name}
                </Link>
              )}
              {rec.notes.trim() !== "" && (
                <p className="max-w-[260px] truncate text-[12px] text-ink-muted">{rec.notes}</p>
              )}
            </div>
          );
        },
      },
      {
        id: "resolved_value",
        accessorKey: "resolved_value",
        header: () => renderSortHeader("Desired Value", "resolved_value"),
        cell: ({ row }) => {
          const rec = row.original;
          return (
            <div className="space-y-0.5 py-1">
              {rec.ip_changed && rec.last_resolved_value ? (
                <div className="flex flex-wrap items-center gap-1.5 font-mono text-[12px] tabular-nums">
                  <span className="text-ink-subtle line-through">{rec.last_resolved_value}</span>
                  <span className="text-status-warn">→</span>
                  <span className="font-medium text-status-warn">
                    {rec.resolved_value || "Unresolved"}
                  </span>
                </div>
              ) : (
                <span className="font-mono text-[13px] tabular-nums text-ink">
                  {rec.resolved_value || <span className="text-status-warn">Unresolved</span>}
                </span>
              )}
              {rec.resolution_warning && (
                <p className="text-[11px] text-status-warn">{rec.resolution_warning}</p>
              )}
            </div>
          );
        },
      },
      {
        id: "link",
        header: "Dynamic Link",
        cell: ({ row }) => {
          const rec = row.original;
          if (rec.service_id) {
            return (
              <div className="flex items-center gap-1.5 text-[12px]">
                <Link2 size={16} strokeWidth={1.5} className="shrink-0 text-accent" />
                <Link
                  to="/services/$serviceId"
                  params={{ serviceId: rec.service_id }}
                  className="font-medium text-ink transition-colors duration-150 hover:text-accent"
                >
                  {rec.service_name || "Service"}
                </Link>
              </div>
            );
          }
          if (rec.ip_allocation_id) {
            return (
              <div className="flex items-center gap-1.5 text-[12px]">
                <Link2 size={16} strokeWidth={1.5} className="shrink-0 text-accent" />
                <Link
                  to="/ip-allocations/$allocationId"
                  params={{ allocationId: rec.ip_allocation_id }}
                  className="font-mono tabular-nums text-ink transition-colors duration-150 hover:text-accent"
                >
                  {rec.ip_address || "IP Allocation"}
                </Link>
              </div>
            );
          }
          return <span className="text-[12px] text-ink-subtle">Static</span>;
        },
      },
      {
        id: "ttl",
        accessorKey: "effective_ttl",
        header: () => renderSortHeader("TTL", "ttl"),
        cell: ({ row }) => (
          <span className="font-mono text-[12px] tabular-nums text-ink-muted">
            {formatTTL(row.original.effective_ttl)}
            {row.original.ttl === undefined && (
              <span className="ml-1 text-[11px] text-ink-subtle">(default)</span>
            )}
          </span>
        ),
      },
      {
        id: "managed",
        accessorKey: "managed",
        header: () => renderSortHeader("Ownership", "managed"),
        cell: ({ row }) =>
          row.original.managed ? (
            <StatusIndicator tone="ok" label="Managed" className="text-[12px]" />
          ) : (
            <StatusIndicator tone="neutral" label="Unmanaged" className="text-[12px]" />
          ),
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        cell: ({ row }) => {
          const rec = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              {rec.ip_changed && rec.resolved_value && (
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={`Acknowledge IP change for ${rec.fqdn}`}
                  disabled={acknowledgeMutation.isPending}
                  onClick={() => acknowledgeMutation.mutate(rec.id)}
                >
                  <Check size={16} strokeWidth={1.5} />
                  <span>Ack</span>
                </Button>
              )}
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${rec.fqdn}`}
                onClick={() => onEdit(rec)}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${rec.fqdn}`}
                onClick={() => setRecordToDelete(rec)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];

    return cols;
  }, [acknowledgeMutation, fixedZoneId, onEdit, sortBy, sortDir]);

  const data = recordsQuery.data?.items ?? [];
  const total = recordsQuery.data?.total ?? 0;
  const totalPages = recordsQuery.data?.total_pages ?? 0;

  const table = useTable({
    features: dnsRecordsTableFeatures,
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
    <div className="space-y-4">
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
            aria-label="Search DNS records"
            placeholder="Search name, FQDN, IP, service, or notes..."
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
            className="pl-9"
          />
        </div>

        {!fixedZoneId && (
          <Select
            aria-label="Filter by zone"
            value={zoneFilter}
            onChange={(e) => {
              setZoneFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">All zones</option>
            {zones.map((z) => (
              <option key={z.id} value={z.id}>
                {z.name}
              </option>
            ))}
          </Select>
        )}

        <Select
          aria-label="Filter by record type"
          value={recordType}
          onChange={(e) => {
            setRecordType(e.target.value as "" | DNSRecordTypeValue);
            setPage(1);
          }}
        >
          <option value="">All types</option>
          {DNS_RECORD_TYPES.map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </Select>

        <Select
          aria-label="Filter by ownership"
          value={managedFilter}
          onChange={(e) => {
            setManagedFilter(e.target.value as "" | "true" | "false");
            setPage(1);
          }}
        >
          <option value="">All ownership</option>
          <option value="true">Managed</option>
          <option value="false">Unmanaged</option>
        </Select>

        <Select
          aria-label="Filter by IP change status"
          value={ipChangedFilter}
          onChange={(e) => {
            setIpChangedFilter(e.target.value as "" | "true" | "false");
            setPage(1);
          }}
        >
          <option value="">All sync states</option>
          <option value="true">IP Changed (Impacted)</option>
          <option value="false">In Sync</option>
        </Select>

        {hasActiveFilters && (
          <Button variant="ghost" size="sm" onClick={resetFilters}>
            <X size={16} strokeWidth={1.5} />
            <span>Clear filters</span>
          </Button>
        )}
      </div>

      {recordsQuery.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {recordsQuery.error instanceof Error
            ? recordsQuery.error.message
            : "Failed to load DNS records."}
        </div>
      )}

      {recordsQuery.isLoading ? (
        <div aria-label="Loading DNS records" className="space-y-2">
          <div className="h-9 w-full animate-pulse bg-surface" />
          <div className="h-10 w-full animate-pulse bg-surface" />
          <div className="h-10 w-full animate-pulse bg-surface" />
        </div>
      ) : data.length === 0 ? (
        <div className="bg-surface px-6 py-10 text-center">
          <p className="text-[14px] font-medium text-ink">
            {hasActiveFilters ? "No DNS records match the active filters" : "No DNS records yet"}
          </p>
          <p className="mt-1 text-[13px] text-ink-muted">
            {hasActiveFilters
              ? "Adjust or clear filters to inspect records."
              : "Create static records or link A/AAAA records directly to IP allocations or services."}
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
                  <tr
                    key={row.id}
                    className={
                      row.original.ip_changed
                        ? "border-l-2 border-l-status-warn bg-status-warn/5 transition-colors duration-100 hover:bg-status-warn/10"
                        : "transition-colors duration-100 hover:bg-surface/80"
                    }
                  >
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
              {Math.min(page * pageSize, total)} of {total} {total === 1 ? "record" : "records"}
            </div>
            <div className="flex items-center gap-3">
              <div className="inline-flex items-center gap-2">
                <span>Rows</span>
                <Select
                  aria-label="Records per page"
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

      <Modal
        open={Boolean(recordToDelete)}
        title="Delete DNS Record"
        description={
          recordToDelete
            ? `Delete ${recordToDelete.record_type} record "${recordToDelete.fqdn}"?`
            : undefined
        }
        onClose={() => setRecordToDelete(null)}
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
            <Button variant="secondary" size="sm" onClick={() => setRecordToDelete(null)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (recordToDelete) {
                  deleteMutation.mutate(recordToDelete.id);
                }
              }}
              className="bg-status-err text-white hover:bg-status-err/90"
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Record"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
