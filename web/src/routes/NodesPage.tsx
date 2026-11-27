import { NodeFormDrawer } from "@/components/inventory/NodeFormDrawer";
import { NodeHierarchyTree } from "@/components/inventory/NodeHierarchyTree";
import { TagsDrawer } from "@/components/inventory/TagsDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryNode,
  deleteNode,
  getNodesTree,
  listNodes,
  listTags,
} from "@/lib/api/client";
import {
  NODE_STATUS_OPTIONS,
  NODE_TYPE_OPTIONS,
  type NodeStatusValue,
  type NodeTypeValue,
  flattenNodeTree,
  formatNodeType,
  formatUTCTimestamp,
  resolveNodeStatus,
} from "@/lib/inventory";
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
  GitFork,
  List,
  Pencil,
  Plus,
  Search,
  Tags,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn = "name" | "node_type" | "status" | "updated_at";
type ViewMode = "table" | "hierarchy";

const nodesTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function NodesPage() {
  const queryClient = useQueryClient();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialTagId = useMemo(
    () => new URLSearchParams(searchStr).get("tag_id") ?? "",
    [searchStr],
  );
  const [viewMode, setViewMode] = useState<ViewMode>("table");
  const [search, setSearch] = useState("");
  const [nodeType, setNodeType] = useState<"" | NodeTypeValue>("");
  const [status, setStatus] = useState<"" | NodeStatusValue>("");
  const [tagId, setTagId] = useState(initialTagId);
  const [parentId, setParentId] = useState("");
  const [sortBy, setSortBy] = useState<SortColumn>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  useEffect(() => {
    const nextTag = new URLSearchParams(searchStr).get("tag_id");
    if (nextTag !== null) {
      setTagId(nextTag);
      setPage(1);
    }
  }, [searchStr]);

  const [tagsDrawerOpen, setTagsDrawerOpen] = useState(false);
  const [nodeDrawerOpen, setNodeDrawerOpen] = useState(false);
  const [editingNode, setEditingNode] = useState<InventoryNode | null>(null);
  const [nodeToDelete, setNodeToDelete] = useState<InventoryNode | null>(null);

  const deleteMutation = useMutation({
    mutationFn: deleteNode,
    onSuccess: async () => {
      setNodeToDelete(null);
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

  const nodesQuery = useQuery({
    queryKey: [
      "inventory",
      "nodes",
      "list",
      { search, nodeType, status, tagId, parentId, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listNodes({
        search: search.trim() || undefined,
        node_type: nodeType || undefined,
        status: status || undefined,
        tag_id: tagId || undefined,
        parent_id: parentId || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const parentOptions = useMemo(() => flattenNodeTree(treeQuery.data ?? []), [treeQuery.data]);

  const hasActiveFilters =
    search.trim() !== "" || nodeType !== "" || status !== "" || tagId !== "" || parentId !== "";

  const resetFilters = () => {
    setSearch("");
    setNodeType("");
    setStatus("");
    setTagId("");
    setParentId("");
    setPage(1);
  };

  const columns = useMemo<ColumnDef<typeof nodesTableFeatures, InventoryNode, unknown>[]>(() => {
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
        header: () => renderSortHeader("Name", "name"),
        cell: ({ row }) => {
          const node = row.original;
          return (
            <div className="flex items-center gap-2">
              <Link
                to="/nodes/$nodeId"
                params={{ nodeId: node.id }}
                className="font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {node.name}
              </Link>
              {node.child_count > 0 && (
                <span className="bg-elevated px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-ink-subtle">
                  {node.child_count}
                </span>
              )}
            </div>
          );
        },
      },
      {
        id: "node_type",
        accessorKey: "node_type",
        header: () => renderSortHeader("Type", "node_type"),
        cell: ({ row }) => (
          <span className="font-mono text-[12px] text-ink-muted">
            {formatNodeType(row.original.node_type)}
          </span>
        ),
      },
      {
        id: "status",
        accessorKey: "status",
        header: () => renderSortHeader("Status", "status"),
        cell: ({ row }) => {
          const resolved = resolveNodeStatus(row.original.status);
          return <StatusIndicator tone={resolved.tone} label={resolved.label} />;
        },
      },
      {
        id: "parent",
        header: "Parent",
        cell: ({ row }) => {
          const node = row.original;
          if (!node.parent_node_id || !node.parent_name) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <Link
              to="/nodes/$nodeId"
              params={{ nodeId: node.parent_node_id }}
              className="text-[13px] text-ink-muted transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              {node.parent_name}
            </Link>
          );
        },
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
        id: "updated_at",
        accessorKey: "updated_at",
        header: () => renderSortHeader("Updated", "updated_at"),
        cell: ({ row }) => (
          <span className="font-mono text-[12px] tabular-nums text-ink-muted">
            {formatUTCTimestamp(row.original.updated_at)}
          </span>
        ),
      },
      {
        id: "actions",
        header: () => <span className="block text-right">Actions</span>,
        cell: ({ row }) => {
          const node = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${node.name}`}
                onClick={() => {
                  setEditingNode(node);
                  setNodeDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${node.name}`}
                onClick={() => setNodeToDelete(node)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir]);

  const items = nodesQuery.data?.items ?? [];
  const total = nodesQuery.data?.total ?? 0;
  const totalPages = nodesQuery.data?.total_pages ?? 0;

  useEffect(() => {
    if (totalPages > 0 && page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  const table = useTable({
    features: nodesTableFeatures,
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
  const startIndex = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const endIndex = Math.min(page * pageSize, total);

  return (
    <div className="space-y-7">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Inventory
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">Nodes</h2>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="mr-2 flex items-center border-b border-hairline">
            <button
              type="button"
              onClick={() => setViewMode("table")}
              className={cn(
                "inline-flex h-8 cursor-pointer items-center gap-1.5 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                viewMode === "table"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-muted hover:text-ink",
              )}
            >
              <List size={16} strokeWidth={1.5} />
              <span>Table</span>
            </button>
            <button
              type="button"
              onClick={() => setViewMode("hierarchy")}
              className={cn(
                "inline-flex h-8 cursor-pointer items-center gap-1.5 border-b-2 px-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                viewMode === "hierarchy"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-muted hover:text-ink",
              )}
            >
              <GitFork size={16} strokeWidth={1.5} />
              <span>Hierarchy</span>
            </button>
          </div>

          <Button variant="secondary" size="sm" onClick={() => setTagsDrawerOpen(true)}>
            <Tags size={16} strokeWidth={1.5} />
            <span>Manage Tags</span>
          </Button>
          <Button
            variant="primary"
            size="sm"
            onClick={() => {
              setEditingNode(null);
              setNodeDrawerOpen(true);
            }}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>New Node</span>
          </Button>
        </div>
      </section>

      {viewMode === "table" && (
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
                aria-label="Search nodes"
                placeholder="Search name or notes..."
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                className="pl-9"
              />
            </div>

            <Select
              aria-label="Filter by type"
              value={nodeType}
              onChange={(e) => {
                setNodeType(e.target.value as "" | NodeTypeValue);
                setPage(1);
              }}
            >
              <option value="">All types</option>
              {NODE_TYPE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>

            <Select
              aria-label="Filter by status"
              value={status}
              onChange={(e) => {
                setStatus(e.target.value as "" | NodeStatusValue);
                setPage(1);
              }}
            >
              <option value="">All statuses</option>
              {NODE_STATUS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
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

            <Select
              aria-label="Filter by parent"
              value={parentId}
              onChange={(e) => {
                setParentId(e.target.value);
                setPage(1);
              }}
            >
              <option value="">All parents</option>
              <option value="root">Top-level only</option>
              {parentOptions.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  {"  ".repeat(opt.depth)}
                  {opt.name}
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

          {nodesQuery.isLoading && (
            <div aria-label="Loading nodes" className="space-y-2">
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          )}

          {nodesQuery.isError && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink-muted"
            >
              {nodesQuery.error instanceof Error
                ? nodesQuery.error.message
                : "Failed to load nodes."}
            </div>
          )}

          {!nodesQuery.isLoading && !nodesQuery.isError && items.length === 0 && (
            <div className="space-y-2 bg-surface px-6 py-8">
              <p className="text-[14px] font-medium text-ink">
                {hasActiveFilters ? "No nodes match the active filters" : "No nodes in inventory"}
              </p>
              <p className="text-[13px] text-ink-muted">
                {hasActiveFilters
                  ? "Adjust or clear your filters to view other nodes."
                  : "Create your first bare-metal host, hypervisor, VM, LXC, or network device."}
              </p>
            </div>
          )}

          {!nodesQuery.isLoading && !nodesQuery.isError && items.length > 0 && (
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
                  Showing {startIndex}–{endIndex} of {total} nodes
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

      {viewMode === "hierarchy" && (
        <section>
          {treeQuery.isLoading && (
            <div aria-label="Loading hierarchy" className="space-y-2">
              <div className="h-10 w-full animate-pulse bg-surface" />
              <div className="h-10 w-full animate-pulse bg-surface" />
            </div>
          )}
          {!treeQuery.isLoading && treeRoots.length === 0 && (
            <div className="bg-surface px-6 py-8">
              <p className="text-[14px] font-medium text-ink">No nodes in hierarchy yet</p>
            </div>
          )}
          {!treeQuery.isLoading && treeRoots.length > 0 && <NodeHierarchyTree roots={treeRoots} />}
        </section>
      )}

      <TagsDrawer open={tagsDrawerOpen} tags={tags} onClose={() => setTagsDrawerOpen(false)} />

      <NodeFormDrawer
        open={nodeDrawerOpen}
        node={editingNode}
        treeRoots={treeRoots}
        tags={tags}
        onClose={() => {
          setNodeDrawerOpen(false);
          setEditingNode(null);
        }}
      />

      <Modal
        open={nodeToDelete !== null}
        title="Delete Node"
        description={
          nodeToDelete
            ? `Delete "${nodeToDelete.name}" from inventory? Direct child nodes will remain in inventory as top-level nodes.`
            : undefined
        }
        onClose={() => setNodeToDelete(null)}
      >
        {nodeToDelete && (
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
              <Button variant="secondary" size="sm" onClick={() => setNodeToDelete(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(nodeToDelete.id)}
                className="bg-status-err text-white hover:bg-status-err/90"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete Node"}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
