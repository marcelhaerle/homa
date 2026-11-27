import { TagsDrawer } from "@/components/inventory/TagsDrawer";
import { IPAllocationFormDrawer } from "@/components/ipam/IPAllocationFormDrawer";
import { IPAllocationsTable } from "@/components/ipam/IPAllocationsTable";
import { SubnetFormDrawer } from "@/components/ipam/SubnetFormDrawer";
import { UtilizationBar } from "@/components/ipam/UtilizationBar";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryIPAllocation,
  type InventorySubnet,
  deleteSubnet,
  getNodesTree,
  listSubnets,
  listTags,
} from "@/lib/api/client";
import { formatCapacityCount } from "@/lib/ipam";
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
  Layers,
  Network,
  Pencil,
  Plus,
  Search,
  Tags,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type ViewTab = "subnets" | "allocations";
type SortColumn = "name" | "cidr" | "vlan_id" | "updated_at";

const subnetsTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function NetworksPage() {
  const queryClient = useQueryClient();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialTagId = useMemo(
    () => new URLSearchParams(searchStr).get("tag_id") ?? "",
    [searchStr],
  );
  const [activeTab, setActiveTab] = useState<ViewTab>("subnets");

  const [search, setSearch] = useState("");
  const [ipVersion, setIpVersion] = useState<"" | "4" | "6">("");
  const [tagId, setTagId] = useState(initialTagId);
  const [sortBy, setSortBy] = useState<SortColumn>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  useEffect(() => {
    const nextTag = new URLSearchParams(searchStr).get("tag_id");
    if (nextTag !== null) {
      setActiveTab("subnets");
      setTagId(nextTag);
      setPage(1);
    }
  }, [searchStr]);

  const [tagsDrawerOpen, setTagsDrawerOpen] = useState(false);
  const [subnetDrawerOpen, setSubnetDrawerOpen] = useState(false);
  const [editingSubnet, setEditingSubnet] = useState<InventorySubnet | null>(null);
  const [subnetToDelete, setSubnetToDelete] = useState<InventorySubnet | null>(null);

  const [allocDrawerOpen, setAllocDrawerOpen] = useState(false);
  const [editingAllocation, setEditingAllocation] = useState<InventoryIPAllocation | null>(null);

  const deleteMutation = useMutation({
    mutationFn: deleteSubnet,
    onSuccess: async () => {
      setSubnetToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const tagsQuery = useQuery({
    queryKey: ["inventory", "tags"],
    queryFn: listTags,
    retry: false,
  });

  const treeQuery = useQuery({
    queryKey: ["inventory", "nodes", "tree"],
    queryFn: getNodesTree,
    retry: false,
  });

  const subnetsQuery = useQuery({
    queryKey: [
      "inventory",
      "subnets",
      "list",
      { search, ipVersion, tagId, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listSubnets({
        search: search.trim() || undefined,
        ip_version: ipVersion ? Number(ipVersion) : undefined,
        tag_id: tagId || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const allSubnetsQuery = useQuery({
    queryKey: ["inventory", "subnets", "all"],
    queryFn: () => listSubnets({ page: 1, page_size: 100 }),
    retry: false,
  });

  const hasActiveFilters = search.trim() !== "" || ipVersion !== "" || tagId !== "";

  const resetFilters = () => {
    setSearch("");
    setIpVersion("");
    setTagId("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof subnetsTableFeatures, InventorySubnet, unknown>[]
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
        header: () => renderSortHeader("Subnet", "name"),
        cell: ({ row }) => {
          const subnet = row.original;
          return (
            <div className="space-y-0.5 py-1">
              <Link
                to="/networks/$subnetId"
                params={{ subnetId: subnet.id }}
                className="font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {subnet.name}
              </Link>
              {subnet.description && (
                <p className="max-w-[260px] truncate text-[12px] text-ink-muted">
                  {subnet.description}
                </p>
              )}
            </div>
          );
        },
      },
      {
        id: "vlan_id",
        accessorKey: "vlan_id",
        header: () => renderSortHeader("VLAN", "vlan_id"),
        cell: ({ row }) =>
          row.original.vlan_id !== undefined ? (
            <span className="bg-surface px-1.5 py-0.5 font-mono text-[12px] tabular-nums text-ink">
              VLAN {row.original.vlan_id}
            </span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "cidr",
        accessorKey: "cidr",
        header: () => renderSortHeader("CIDR", "cidr"),
        cell: ({ row }) => (
          <div className="flex items-center gap-2">
            <span className="font-mono text-[12px] tabular-nums text-ink">{row.original.cidr}</span>
            <span className="bg-elevated px-1.5 py-0.5 font-mono text-[10px] uppercase text-ink-subtle">
              v{row.original.ip_version}
            </span>
          </div>
        ),
      },
      {
        id: "gateway",
        header: "Gateway",
        cell: ({ row }) =>
          row.original.gateway ? (
            <span className="font-mono text-[12px] tabular-nums text-ink-muted">
              {row.original.gateway}
            </span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "dhcp",
        header: "DHCP Pool",
        cell: ({ row }) => {
          const sub = row.original;
          if (!sub.dhcp_start || !sub.dhcp_end) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <div className="space-y-0.5 font-mono text-[12px] tabular-nums text-ink-muted">
              <div>
                {sub.dhcp_start} – {sub.dhcp_end}
              </div>
              {sub.utilization.dhcp_pool_size && (
                <div className="text-[11px] text-ink-subtle">
                  {sub.utilization.dhcp_allocated_count} /{" "}
                  {formatCapacityCount(sub.utilization.dhcp_pool_size)} used
                </div>
              )}
            </div>
          );
        },
      },
      {
        id: "utilization",
        header: "Utilization",
        cell: ({ row }) => <UtilizationBar utilization={row.original.utilization} />,
      },
      {
        id: "tags",
        header: "Tags",
        cell: ({ row }) => {
          const tags = row.original.tags ?? [];
          if (tags.length === 0) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <div className="flex flex-wrap gap-1.5">
              {tags.map((tag) => (
                <TagChip key={tag.id} tag={tag} />
              ))}
            </div>
          );
        },
      },
      {
        id: "actions",
        header: () => <span className="block text-right">Actions</span>,
        cell: ({ row }) => {
          const subnet = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${subnet.name}`}
                onClick={() => {
                  setEditingSubnet(subnet);
                  setSubnetDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${subnet.name}`}
                onClick={() => setSubnetToDelete(subnet)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir]);

  const items = subnetsQuery.data?.items ?? [];
  const total = subnetsQuery.data?.total ?? 0;
  const totalPages = subnetsQuery.data?.total_pages ?? 0;

  useEffect(() => {
    if (totalPages > 0 && page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  const table = useTable({
    features: subnetsTableFeatures,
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
        setSortBy("name");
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

  const tags = tagsQuery.data ?? [];
  const treeRoots = treeQuery.data ?? [];
  const allSubnets = allSubnetsQuery.data?.items ?? items;
  const startIndex = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const endIndex = Math.min(page * pageSize, total);

  return (
    <div className="space-y-7">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Inventory
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">Networks & IPAM</h2>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="mr-2 flex items-center border-b border-hairline">
            <button
              type="button"
              onClick={() => setActiveTab("subnets")}
              className={cn(
                "inline-flex h-8 cursor-pointer items-center gap-1.5 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                activeTab === "subnets"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-muted hover:text-ink",
              )}
            >
              <Network size={16} strokeWidth={1.5} />
              <span>Subnets</span>
            </button>
            <button
              type="button"
              onClick={() => setActiveTab("allocations")}
              className={cn(
                "inline-flex h-8 cursor-pointer items-center gap-1.5 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                activeTab === "allocations"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-muted hover:text-ink",
              )}
            >
              <Layers size={16} strokeWidth={1.5} />
              <span>IP Allocations</span>
            </button>
          </div>

          <Button variant="secondary" size="sm" onClick={() => setTagsDrawerOpen(true)}>
            <Tags size={16} strokeWidth={1.5} />
            <span>Manage Tags</span>
          </Button>

          {activeTab === "subnets" ? (
            <Button
              variant="primary"
              size="sm"
              onClick={() => {
                setEditingSubnet(null);
                setSubnetDrawerOpen(true);
              }}
            >
              <Plus size={16} strokeWidth={1.5} />
              <span>New Subnet</span>
            </Button>
          ) : (
            <Button
              variant="primary"
              size="sm"
              disabled={allSubnets.length === 0}
              onClick={() => {
                setEditingAllocation(null);
                setAllocDrawerOpen(true);
              }}
            >
              <Plus size={16} strokeWidth={1.5} />
              <span>Allocate IP</span>
            </Button>
          )}
        </div>
      </section>

      {activeTab === "subnets" && (
        <section className="space-y-4">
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
                aria-label="Search subnets"
                placeholder="Search name, CIDR, gateway, or description..."
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                className="pl-9"
              />
            </div>

            <Select
              aria-label="Filter by IP version"
              value={ipVersion}
              onChange={(e) => {
                setIpVersion(e.target.value as "" | "4" | "6");
                setPage(1);
              }}
            >
              <option value="">All IP versions</option>
              <option value="4">IPv4</option>
              <option value="6">IPv6</option>
            </Select>

            <Select
              aria-label="Filter by tag"
              value={tagId}
              onChange={(e) => {
                setTagId(e.target.value);
                setPage(1);
              }}
            >
              <option value="">All tags</option>
              {tags.map((tag) => (
                <option key={tag.id} value={tag.id}>
                  {tag.name}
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

          {subnetsQuery.isLoading && (
            <div aria-label="Loading subnets" className="space-y-2">
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          )}

          {subnetsQuery.isError && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink-muted"
            >
              {subnetsQuery.error instanceof Error
                ? subnetsQuery.error.message
                : "Failed to load subnets."}
            </div>
          )}

          {!subnetsQuery.isLoading && !subnetsQuery.isError && items.length === 0 && (
            <div className="space-y-2 bg-surface px-6 py-8">
              <p className="text-[14px] font-medium text-ink">
                {hasActiveFilters
                  ? "No subnets match the active filters"
                  : "No subnets defined yet"}
              </p>
              <p className="text-[13px] text-ink-muted">
                {hasActiveFilters
                  ? "Adjust or clear your filters to view other networks."
                  : "Create your first IPv4 or IPv6 VLAN subnet to begin tracking IP allocations."}
              </p>
            </div>
          )}

          {!subnetsQuery.isLoading && !subnetsQuery.isError && items.length > 0 && (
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
                  Showing {startIndex}–{endIndex} of {total} subnets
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
        </section>
      )}

      {activeTab === "allocations" && (
        <section>
          <IPAllocationsTable
            subnets={allSubnets}
            onEdit={(alloc) => {
              setEditingAllocation(alloc);
              setAllocDrawerOpen(true);
            }}
          />
        </section>
      )}

      <TagsDrawer open={tagsDrawerOpen} tags={tags} onClose={() => setTagsDrawerOpen(false)} />

      <SubnetFormDrawer
        open={subnetDrawerOpen}
        subnet={editingSubnet}
        tags={tags}
        onClose={() => {
          setSubnetDrawerOpen(false);
          setEditingSubnet(null);
        }}
      />

      <IPAllocationFormDrawer
        open={allocDrawerOpen}
        allocation={editingAllocation}
        subnets={allSubnets}
        treeRoots={treeRoots}
        onClose={() => {
          setAllocDrawerOpen(false);
          setEditingAllocation(null);
        }}
      />

      <Modal
        open={subnetToDelete !== null}
        title="Delete Subnet"
        description={
          subnetToDelete
            ? `Delete "${subnetToDelete.name}" (${subnetToDelete.cidr})? All IP allocations belonging to this subnet will also be removed.`
            : undefined
        }
        onClose={() => setSubnetToDelete(null)}
      >
        {subnetToDelete && (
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
              <Button variant="secondary" size="sm" onClick={() => setSubnetToDelete(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(subnetToDelete.id)}
                className="bg-status-err text-white hover:bg-status-err/90"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete Subnet"}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
