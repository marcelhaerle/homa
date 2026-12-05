import { DNSRecordFormDrawer } from "@/components/dns/DNSRecordFormDrawer";
import { DNSRecordsTable } from "@/components/dns/DNSRecordsTable";
import { DNSZoneFormDrawer } from "@/components/dns/DNSZoneFormDrawer";
import { TagsDrawer } from "@/components/inventory/TagsDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryDNSRecord,
  type InventoryDNSZone,
  deleteDNSZone,
  getDNSRecord,
  listDNSZones,
  listTags,
} from "@/lib/api/client";
import { formatTTL } from "@/lib/dns";
import { useDeepLinkEntity } from "@/lib/use-deep-link-entity";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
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
  Globe,
  ListTree,
  Pencil,
  Plus,
  Search,
  Tags,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type ViewTab = "zones" | "records";
type SortColumn = "name" | "default_ttl" | "target_id" | "updated_at";

const zonesTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function DNSPage() {
  const queryClient = useQueryClient();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialParams = useMemo(() => new URLSearchParams(searchStr), [searchStr]);

  const [activeTab, setActiveTab] = useState<ViewTab>(
    initialParams.get("tab") === "records" || initialParams.get("record") ? "records" : "zones",
  );
  const [reviewImpactedOnly, setReviewImpactedOnly] = useState(
    initialParams.get("ip_changed") === "true",
  );

  const [search, setSearch] = useState("");
  const [targetFilter, setTargetFilter] = useState("");
  const [tagId, setTagId] = useState(initialParams.get("tag_id") ?? "");
  const [sortBy, setSortBy] = useState<SortColumn>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const [tagsDrawerOpen, setTagsDrawerOpen] = useState(false);
  const [zoneDrawerOpen, setZoneDrawerOpen] = useState(false);
  const [editingZone, setEditingZone] = useState<InventoryDNSZone | null>(null);
  const [zoneToDelete, setZoneToDelete] = useState<InventoryDNSZone | null>(null);

  const [recordDrawerOpen, setRecordDrawerOpen] = useState(false);
  const [editingRecord, setEditingRecord] = useState<InventoryDNSRecord | null>(null);

  const { clearParam: clearRecordParam } = useDeepLinkEntity({
    paramName: "record",
    basePath: "/dns",
    queryKeyPrefix: ["inventory", "dns", "records", "detail"],
    fetcher: getDNSRecord,
    onOpen: (rec) => {
      setActiveTab("records");
      setEditingRecord(rec);
      setRecordDrawerOpen(true);
    },
  });

  useEffect(() => {
    const params = new URLSearchParams(searchStr);
    const nextTag = params.get("tag_id");
    if (nextTag !== null) {
      setActiveTab("zones");
      setTagId(nextTag);
      setPage(1);
    }
    if (params.get("tab") === "records" || params.get("record")) {
      setActiveTab("records");
    }
  }, [searchStr]);

  const deleteMutation = useMutation({
    mutationFn: deleteDNSZone,
    onSuccess: async () => {
      setZoneToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
    },
  });

  const tagsQuery = useQuery({
    queryKey: ["inventory", "tags"],
    queryFn: listTags,
    retry: false,
  });

  const zonesQuery = useQuery({
    queryKey: [
      "inventory",
      "dns",
      "zones",
      "list",
      { search, targetFilter, tagId, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listDNSZones({
        search: search.trim() || undefined,
        target_id: targetFilter.trim() || undefined,
        tag_id: tagId || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const allZonesQuery = useQuery({
    queryKey: ["inventory", "dns", "zones", "all"],
    queryFn: () => listDNSZones({ page: 1, page_size: 100 }),
    retry: false,
  });

  const hasActiveFilters = search.trim() !== "" || targetFilter.trim() !== "" || tagId !== "";

  const resetFilters = () => {
    setSearch("");
    setTargetFilter("");
    setTagId("");
    setPage(1);
  };

  const columns = useMemo<ColumnDef<typeof zonesTableFeatures, InventoryDNSZone, unknown>[]>(() => {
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
        header: () => renderSortHeader("Zone", "name"),
        cell: ({ row }) => {
          const zone = row.original;
          return (
            <div className="flex flex-wrap items-center gap-2 py-1">
              <Link
                to="/dns/$zoneId"
                params={{ zoneId: zone.id }}
                className="font-mono text-[13px] font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {zone.name}
              </Link>
              {zone.impacted_record_count > 0 && (
                <StatusIndicator
                  tone="warn"
                  label={`${zone.impacted_record_count} IP changed`}
                  className="text-[11px]"
                />
              )}
            </div>
          );
        },
      },
      {
        id: "records",
        header: "Records",
        cell: ({ row }) => (
          <span className="font-mono text-[12px] tabular-nums text-ink">
            {row.original.record_count}
          </span>
        ),
      },
      {
        id: "default_ttl",
        accessorKey: "default_ttl",
        header: () => renderSortHeader("Default TTL", "default_ttl"),
        cell: ({ row }) => (
          <span className="font-mono text-[12px] tabular-nums text-ink-muted">
            {formatTTL(row.original.default_ttl)}
          </span>
        ),
      },
      {
        id: "target_id",
        accessorKey: "target_id",
        header: () => renderSortHeader("Target", "target_id"),
        cell: ({ row }) =>
          row.original.target_id ? (
            <span className="bg-surface px-2 py-0.5 font-mono text-[12px] text-ink-muted">
              {row.original.target_id}
            </span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "tags",
        header: "Tags",
        cell: ({ row }) => {
          const zoneTags = row.original.tags ?? [];
          if (zoneTags.length === 0) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <div className="flex flex-wrap gap-1.5">
              {zoneTags.map((tag) => (
                <TagChip key={tag.id} tag={tag} />
              ))}
            </div>
          );
        },
      },
      {
        id: "actions",
        header: () => <span className="sr-only">Actions</span>,
        cell: ({ row }) => {
          const zone = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${zone.name}`}
                onClick={() => {
                  setEditingZone(zone);
                  setZoneDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${zone.name}`}
                onClick={() => setZoneToDelete(zone)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir]);

  const data = zonesQuery.data?.items ?? [];
  const total = zonesQuery.data?.total ?? 0;
  const totalPages = zonesQuery.data?.total_pages ?? 0;

  const table = useTable({
    features: zonesTableFeatures,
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

  const totalImpactedRecords = (allZonesQuery.data?.items ?? []).reduce(
    (sum, z) => sum + z.impacted_record_count,
    0,
  );

  return (
    <div className="space-y-6">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <h2 className="text-2xl font-semibold tracking-tight text-ink">DNS Zones & Records</h2>
          <p className="text-[13px] text-ink-muted">
            Authoritative DNS zones and records dynamically linked to IP allocations and services.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" size="sm" onClick={() => setTagsDrawerOpen(true)}>
            <Tags size={16} strokeWidth={1.5} />
            <span>Manage Tags</span>
          </Button>
          {activeTab === "zones" ? (
            <Button
              variant="primary"
              size="sm"
              onClick={() => {
                setEditingZone(null);
                setZoneDrawerOpen(true);
              }}
            >
              <Plus size={16} strokeWidth={1.5} />
              <span>New Zone</span>
            </Button>
          ) : (
            <Button
              variant="primary"
              size="sm"
              disabled={(allZonesQuery.data?.items ?? []).length === 0}
              onClick={() => {
                setEditingRecord(null);
                setRecordDrawerOpen(true);
              }}
            >
              <Plus size={16} strokeWidth={1.5} />
              <span>New Record</span>
            </Button>
          )}
        </div>
      </section>

      {totalImpactedRecords > 0 && (
        <section className="flex flex-wrap items-center justify-between gap-3 border-l-2 border-status-warn bg-surface px-4 py-3">
          <div className="flex items-center gap-2.5 text-[13px] text-ink">
            <StatusIndicator
              tone="warn"
              label={`${totalImpactedRecords} DNS ${totalImpactedRecords === 1 ? "record" : "records"} impacted by underlying IP changes`}
            />
          </div>
          {activeTab !== "records" && (
            <Button
              variant="secondary"
              size="sm"
              onClick={() => {
                setReviewImpactedOnly(true);
                setActiveTab("records");
              }}
            >
              Review Impacted Records
            </Button>
          )}
        </section>
      )}

      <div className="flex items-center gap-2 border-b border-hairline">
        <button
          type="button"
          onClick={() => setActiveTab("zones")}
          className={cn(
            "inline-flex h-9 cursor-pointer items-center gap-2 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "zones"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <Globe size={16} strokeWidth={1.5} />
          <span>Zones</span>
        </button>
        <button
          type="button"
          onClick={() => setActiveTab("records")}
          className={cn(
            "inline-flex h-9 cursor-pointer items-center gap-2 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "records"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <ListTree size={16} strokeWidth={1.5} />
          <span>All Records</span>
        </button>
      </div>

      {activeTab === "zones" ? (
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
                aria-label="Search DNS zones"
                placeholder="Search zone name, target, or notes..."
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                className="pl-9"
              />
            </div>

            <Input
              type="text"
              aria-label="Filter by target"
              placeholder="Target ID..."
              value={targetFilter}
              onChange={(e) => {
                setTargetFilter(e.target.value);
                setPage(1);
              }}
              className="w-44 font-mono"
            />

            <Select
              aria-label="Filter by tag"
              value={tagId}
              onChange={(e) => {
                setTagId(e.target.value);
                setPage(1);
              }}
            >
              <option value="">All tags</option>
              {(tagsQuery.data ?? []).map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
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

          {zonesQuery.isError && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
            >
              {zonesQuery.error instanceof Error
                ? zonesQuery.error.message
                : "Failed to load DNS zones."}
            </div>
          )}

          {zonesQuery.isLoading ? (
            <div aria-label="Loading DNS zones" className="space-y-2">
              <div className="h-9 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          ) : data.length === 0 ? (
            <div className="bg-surface px-6 py-12 text-center">
              <p className="text-[14px] font-medium text-ink">
                {hasActiveFilters ? "No DNS zones match the active filters" : "No DNS zones yet"}
              </p>
              <p className="mt-1 text-[13px] text-ink-muted">
                {hasActiveFilters
                  ? "Adjust or clear filters to inspect DNS zones."
                  : "Create your first authoritative zone to start tracking DNS records."}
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
                        className="transition-colors duration-100 hover:bg-surface/80"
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
                  {Math.min(page * pageSize, total)} of {total} {total === 1 ? "zone" : "zones"}
                </div>
                <div className="flex items-center gap-3">
                  <div className="inline-flex items-center gap-2">
                    <span>Rows</span>
                    <Select
                      aria-label="Zones per page"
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
      ) : (
        <section>
          <DNSRecordsTable
            zones={allZonesQuery.data?.items ?? []}
            initialSearch={initialParams.get("search") ?? ""}
            initialIPChangedOnly={reviewImpactedOnly}
            onEdit={(rec) => {
              setEditingRecord(rec);
              setRecordDrawerOpen(true);
            }}
          />
        </section>
      )}

      <TagsDrawer
        open={tagsDrawerOpen}
        tags={tagsQuery.data ?? []}
        onClose={() => setTagsDrawerOpen(false)}
      />

      <DNSZoneFormDrawer
        open={zoneDrawerOpen}
        zone={editingZone}
        tags={tagsQuery.data ?? []}
        onClose={() => {
          setZoneDrawerOpen(false);
          setEditingZone(null);
        }}
      />

      <DNSRecordFormDrawer
        open={recordDrawerOpen}
        record={editingRecord}
        zones={allZonesQuery.data?.items ?? []}
        onClose={() => {
          setRecordDrawerOpen(false);
          setEditingRecord(null);
          clearRecordParam();
        }}
      />

      <Modal
        open={Boolean(zoneToDelete)}
        title="Delete DNS Zone"
        description={
          zoneToDelete
            ? `Delete "${zoneToDelete.name}" and all ${zoneToDelete.record_count} DNS records inside it?`
            : undefined
        }
        onClose={() => setZoneToDelete(null)}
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
            <Button variant="secondary" size="sm" onClick={() => setZoneToDelete(null)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (zoneToDelete) {
                  deleteMutation.mutate(zoneToDelete.id);
                }
              }}
              className="bg-status-err text-white hover:bg-status-err/90"
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Zone"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
