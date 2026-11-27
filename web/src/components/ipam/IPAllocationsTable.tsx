import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type InventoryIPAllocation,
  type InventorySubnet,
  deleteIPAllocation,
  listIPAllocations,
} from "@/lib/api/client";
import {
  ALLOCATION_STATUS_OPTIONS,
  ALLOCATION_TYPE_OPTIONS,
  type AllocationStatusValue,
  type AllocationTypeValue,
  formatAllocationType,
  resolveAllocationStatus,
} from "@/lib/ipam";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  type ColumnDef,
  rowPaginationFeature,
  rowSortingFeature,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import { ArrowDown, ArrowUp, ArrowUpDown, Pencil, Search, Trash2, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn = "address" | "allocation_type" | "status" | "mac_address" | "updated_at";

const allocationsTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

interface IPAllocationsTableProps {
  fixedSubnetId?: string;
  initialSearch?: string;
  subnets?: InventorySubnet[];
  onEdit: (allocation: InventoryIPAllocation) => void;
}

export function IPAllocationsTable({
  fixedSubnetId,
  initialSearch = "",
  subnets = [],
  onEdit,
}: IPAllocationsTableProps) {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState(initialSearch);
  const [subnetFilter, setSubnetFilter] = useState("");
  const [allocationType, setAllocationType] = useState<"" | AllocationTypeValue>("");
  const [status, setStatus] = useState<"" | AllocationStatusValue>("");
  const [sortBy, setSortBy] = useState<SortColumn>("address");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);
  const [allocToDelete, setAllocToDelete] = useState<InventoryIPAllocation | null>(null);

  useEffect(() => {
    if (initialSearch) {
      setSearch(initialSearch);
      setPage(1);
    }
  }, [initialSearch]);

  const effectiveSubnetId = fixedSubnetId ?? subnetFilter;

  const deleteMutation = useMutation({
    mutationFn: deleteIPAllocation,
    onSuccess: async () => {
      setAllocToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const allocationsQuery = useQuery({
    queryKey: [
      "inventory",
      "ip-allocations",
      "list",
      {
        subnetId: effectiveSubnetId,
        search,
        allocationType,
        status,
        sortBy,
        sortDir,
        page,
        pageSize,
      },
    ],
    queryFn: () =>
      listIPAllocations({
        subnet_id: effectiveSubnetId || undefined,
        search: search.trim() || undefined,
        allocation_type: allocationType || undefined,
        status: status || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const hasActiveFilters =
    search.trim() !== "" ||
    (!fixedSubnetId && subnetFilter !== "") ||
    allocationType !== "" ||
    status !== "";

  const resetFilters = () => {
    setSearch("");
    if (!fixedSubnetId) {
      setSubnetFilter("");
    }
    setAllocationType("");
    setStatus("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof allocationsTableFeatures, InventoryIPAllocation, unknown>[]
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

    const cols: ColumnDef<typeof allocationsTableFeatures, InventoryIPAllocation, unknown>[] = [
      {
        id: "address",
        accessorKey: "address",
        header: () => renderSortHeader("IP Address", "address"),
        cell: ({ row }) => {
          const item = row.original;
          return (
            <div className="flex flex-wrap items-center gap-2">
              <Link
                to="/ip-allocations/$allocationId"
                params={{ allocationId: item.id }}
                className="font-mono text-[13px] font-medium tabular-nums text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {item.address}
              </Link>
              {item.in_dhcp_range && (
                <span className="bg-elevated px-1.5 py-0.5 font-mono text-[11px] text-ink-muted">
                  DHCP Pool
                </span>
              )}
              {(item.impacted_dns_count ?? 0) > 0 ? (
                <StatusIndicator
                  tone="warn"
                  label={`${item.impacted_dns_count} DNS impacted`}
                  className="text-[11px]"
                />
              ) : (item.dns_record_count ?? 0) > 0 ? (
                <span className="bg-surface px-1.5 py-0.5 font-mono text-[11px] text-ink-muted">
                  {item.dns_record_count} DNS
                </span>
              ) : null}
            </div>
          );
        },
      },
    ];

    if (!fixedSubnetId) {
      cols.push({
        id: "subnet",
        header: "Subnet",
        cell: ({ row }) => {
          const item = row.original;
          return (
            <div className="flex items-center gap-2">
              <Link
                to="/networks/$subnetId"
                params={{ subnetId: item.subnet_id }}
                className="font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {item.subnet_name}
              </Link>
              <span className="font-mono text-[11px] tabular-nums text-ink-subtle">
                {item.subnet_cidr}
              </span>
            </div>
          );
        },
      });
    }

    cols.push(
      {
        id: "mac_address",
        accessorKey: "mac_address",
        header: () => renderSortHeader("MAC", "mac_address"),
        cell: ({ row }) =>
          row.original.mac_address ? (
            <span className="font-mono text-[12px] text-ink-muted">{row.original.mac_address}</span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "allocation_type",
        accessorKey: "allocation_type",
        header: () => renderSortHeader("Type", "allocation_type"),
        cell: ({ row }) => (
          <span className="bg-surface px-2 py-0.5 font-mono text-[11px] uppercase text-ink-muted">
            {formatAllocationType(row.original.allocation_type)}
          </span>
        ),
      },
      {
        id: "node",
        header: "Linked Node",
        cell: ({ row }) => {
          const item = row.original;
          if (!item.node_id || !item.node_name) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <Link
              to="/nodes/$nodeId"
              params={{ nodeId: item.node_id }}
              className="text-[13px] font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              {item.node_name}
            </Link>
          );
        },
      },
      {
        id: "status",
        accessorKey: "status",
        header: () => renderSortHeader("Status", "status"),
        cell: ({ row }) => {
          const resolved = resolveAllocationStatus(row.original.status);
          return <StatusIndicator tone={resolved.tone} label={resolved.label} />;
        },
      },
      {
        id: "notes",
        header: "Notes",
        cell: ({ row }) =>
          row.original.notes ? (
            <span className="block max-w-[220px] truncate text-[12px] text-ink-muted">
              {row.original.notes}
            </span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "actions",
        header: () => <span className="block text-right">Actions</span>,
        cell: ({ row }) => {
          const item = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${item.address}`}
                onClick={() => onEdit(item)}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${item.address}`}
                onClick={() => setAllocToDelete(item)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    );

    return cols;
  }, [fixedSubnetId, onEdit, sortBy, sortDir]);

  const items = allocationsQuery.data?.items ?? [];
  const total = allocationsQuery.data?.total ?? 0;
  const totalPages = allocationsQuery.data?.total_pages ?? 0;

  useEffect(() => {
    if (totalPages > 0 && page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  const table = useTable({
    features: allocationsTableFeatures,
    data: items,
    columns,
    manualSorting: true,
    manualPagination: true,
    pageCount: totalPages,
    state: {
      sorting: [{ id: sortBy, desc: sortDir === "desc" }],
      pagination: { pageIndex: page - 1, pageSize },
    },
    onSortingChange: (updater) => {
      const current = [{ id: sortBy, desc: sortDir === "desc" }];
      const next = typeof updater === "function" ? updater(current) : updater;
      const first = next[0];
      if (first) {
        setSortBy(first.id as SortColumn);
        setSortDir(first.desc ? "desc" : "asc");
      } else {
        setSortBy("address");
        setSortDir("asc");
      }
      setPage(1);
    },
    onPaginationChange: (updater) => {
      const current = { pageIndex: page - 1, pageSize };
      const next = typeof updater === "function" ? updater(current) : updater;
      setPage(next.pageIndex + 1);
      setPageSize(next.pageSize);
    },
  });

  const startIndex = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const endIndex = Math.min(page * pageSize, total);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3 bg-surface p-3">
        <div className="relative min-w-[200px] flex-1">
          <Search
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-subtle"
          />
          <Input
            type="search"
            aria-label="Search IP or MAC"
            placeholder="Search IP, MAC, node, or notes..."
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
            className="pl-9 font-mono"
          />
        </div>

        {!fixedSubnetId && (
          <Select
            aria-label="Filter by subnet"
            value={subnetFilter}
            onChange={(e) => {
              setSubnetFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">All subnets</option>
            {subnets.map((sub) => (
              <option key={sub.id} value={sub.id}>
                {sub.name} ({sub.cidr})
              </option>
            ))}
          </Select>
        )}

        <Select
          aria-label="Filter by allocation type"
          value={allocationType}
          onChange={(e) => {
            setAllocationType(e.target.value as "" | AllocationTypeValue);
            setPage(1);
          }}
        >
          <option value="">All types</option>
          {ALLOCATION_TYPE_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </Select>

        <Select
          aria-label="Filter by status"
          value={status}
          onChange={(e) => {
            setStatus(e.target.value as "" | AllocationStatusValue);
            setPage(1);
          }}
        >
          <option value="">All statuses</option>
          {ALLOCATION_STATUS_OPTIONS.map((opt) => (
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

      {allocationsQuery.isLoading && (
        <div aria-label="Loading IP allocations" className="space-y-2">
          <div className="h-10 w-full animate-pulse bg-surface" />
          <div className="h-10 w-full animate-pulse bg-surface" />
          <div className="h-10 w-full animate-pulse bg-surface" />
        </div>
      )}

      {allocationsQuery.isError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink-muted"
        >
          {allocationsQuery.error instanceof Error
            ? allocationsQuery.error.message
            : "Failed to load IP allocations."}
        </div>
      )}

      {!allocationsQuery.isLoading && !allocationsQuery.isError && items.length === 0 && (
        <div className="space-y-2 bg-surface px-6 py-8">
          <p className="text-[14px] font-medium text-ink">
            {hasActiveFilters
              ? "No IP allocations match the active filters"
              : "No IP allocations yet"}
          </p>
          <p className="text-[13px] text-ink-muted">
            {hasActiveFilters
              ? "Adjust or clear your filters to view other IP addresses."
              : "Allocate static, DHCP, reserved, or VIP addresses inside your subnets."}
          </p>
        </div>
      )}

      {!allocationsQuery.isLoading && !allocationsQuery.isError && items.length > 0 && (
        <div className="space-y-4">
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead className="sticky top-0 z-10">
                {table.getHeaderGroups().map((headerGroup) => (
                  <tr
                    key={headerGroup.id}
                    className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle"
                  >
                    {headerGroup.headers.map((header) => (
                      <th key={header.id} className="h-9 px-3 font-medium">
                        {header.isPlaceholder ? null : <table.FlexRender header={header} />}
                      </th>
                    ))}
                  </tr>
                ))}
              </thead>
              <tbody>
                {table.getRowModel().rows.map((row) => (
                  <tr
                    key={row.id}
                    className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface"
                  >
                    {row.getAllCells().map((cell) => (
                      <td key={cell.id} className="px-3">
                        <table.FlexRender cell={cell} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 text-[12px] text-ink-muted">
            <div className="font-mono tabular-nums">
              Showing {startIndex}–{endIndex} of {total} allocations
            </div>

            <div className="flex items-center gap-3">
              <Select
                aria-label="Rows per page"
                value={String(pageSize)}
                onChange={(e) => {
                  table.setPageSize(Number(e.target.value));
                  table.setPageIndex(0);
                }}
                className="h-8 text-[12px]"
              >
                <option value="10">10 / page</option>
                <option value="25">25 / page</option>
                <option value="50">50 / page</option>
              </Select>

              <span className="font-mono tabular-nums">
                Page {page} of {Math.max(1, totalPages)}
              </span>

              <div className="flex items-center gap-1">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={!table.getCanPreviousPage()}
                  onClick={() => table.previousPage()}
                >
                  Previous
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={!table.getCanNextPage()}
                  onClick={() => table.nextPage()}
                >
                  Next
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}

      <Modal
        open={allocToDelete !== null}
        title="Delete IP Allocation"
        description={
          allocToDelete
            ? `Release ${allocToDelete.address} from ${allocToDelete.subnet_name}? The address will immediately become available for reassignment.`
            : undefined
        }
        onClose={() => setAllocToDelete(null)}
      >
        {allocToDelete && (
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
              <Button variant="secondary" size="sm" onClick={() => setAllocToDelete(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(allocToDelete.id)}
                className="bg-status-err text-white hover:bg-status-err/90"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete Allocation"}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
