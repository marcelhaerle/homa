import { TagsDrawer } from "@/components/inventory/TagsDrawer";
import { ServiceFormDrawer } from "@/components/services/ServiceFormDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryService,
  deleteService,
  getNodesTree,
  listServices,
  listTags,
} from "@/lib/api/client";
import { flattenNodeTree } from "@/lib/inventory";
import {
  SERVICE_PROTOCOL_OPTIONS,
  SERVICE_STATUS_OPTIONS,
  type ServiceProtocolValue,
  type ServiceStatusValue,
  formatServiceEndpoint,
  formatServiceProtocol,
  resolveServiceLaunchURL,
  resolveServiceStatus,
} from "@/lib/services";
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
  ExternalLink,
  Pencil,
  Plus,
  Search,
  Tags,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn = "name" | "node_name" | "port" | "protocol" | "app_type" | "status" | "updated_at";

const servicesTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function ServicesPage() {
  const queryClient = useQueryClient();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });

  const initialTagId = useMemo(
    () => new URLSearchParams(searchStr).get("tag_id") ?? "",
    [searchStr],
  );

  const [search, setSearch] = useState("");
  const [nodeId, setNodeId] = useState("");
  const [status, setStatus] = useState<"" | ServiceStatusValue>("");
  const [protocol, setProtocol] = useState<"" | ServiceProtocolValue>("");
  const [appType, setAppType] = useState("");
  const [tagId, setTagId] = useState(initialTagId);
  const [sortBy, setSortBy] = useState<SortColumn>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const [tagsDrawerOpen, setTagsDrawerOpen] = useState(false);
  const [serviceDrawerOpen, setServiceDrawerOpen] = useState(false);
  const [editingService, setEditingService] = useState<InventoryService | null>(null);
  const [serviceToDelete, setServiceToDelete] = useState<InventoryService | null>(null);

  useEffect(() => {
    const nextTag = new URLSearchParams(searchStr).get("tag_id");
    if (nextTag !== null) {
      setTagId(nextTag);
      setPage(1);
    }
  }, [searchStr]);

  const deleteMutation = useMutation({
    mutationFn: deleteService,
    onSuccess: async () => {
      setServiceToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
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

  const servicesQuery = useQuery({
    queryKey: [
      "inventory",
      "services",
      "list",
      { search, nodeId, status, protocol, appType, tagId, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listServices({
        search: search.trim() || undefined,
        node_id: nodeId || undefined,
        status: status || undefined,
        protocol: protocol || undefined,
        app_type: appType || undefined,
        tag_id: tagId || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const nodeOptions = useMemo(() => flattenNodeTree(treeQuery.data ?? []), [treeQuery.data]);

  const appTypeOptions = useMemo(() => {
    const types = new Set(servicesQuery.data?.app_types ?? []);
    if (appType) {
      types.add(appType);
    }
    return Array.from(types).sort((a, b) => a.localeCompare(b));
  }, [appType, servicesQuery.data?.app_types]);

  const hasActiveFilters =
    search.trim() !== "" ||
    nodeId !== "" ||
    status !== "" ||
    protocol !== "" ||
    appType !== "" ||
    tagId !== "";

  const resetFilters = () => {
    setSearch("");
    setNodeId("");
    setStatus("");
    setProtocol("");
    setAppType("");
    setTagId("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof servicesTableFeatures, InventoryService, unknown>[]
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
        header: () => renderSortHeader("Service", "name"),
        cell: ({ row }) => {
          const svc = row.original;
          const launchURL = resolveServiceLaunchURL(svc);
          return (
            <div className="flex items-center gap-2">
              <Link
                to="/services/$serviceId"
                params={{ serviceId: svc.id }}
                className="font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              >
                {svc.name}
              </Link>
              {launchURL && (
                <a
                  href={launchURL}
                  target="_blank"
                  rel="noopener noreferrer"
                  aria-label={`Open ${svc.name}`}
                  title={launchURL}
                  className="inline-flex items-center text-ink-subtle transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  <ExternalLink size={16} strokeWidth={1.5} />
                </a>
              )}
            </div>
          );
        },
      },
      {
        id: "node_name",
        accessorKey: "node_name",
        header: () => renderSortHeader("Node", "node_name"),
        cell: ({ row }) => (
          <Link
            to="/nodes/$nodeId"
            params={{ nodeId: row.original.node_id }}
            className="text-[13px] text-ink-muted transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          >
            {row.original.node_name}
          </Link>
        ),
      },
      {
        id: "port",
        accessorKey: "port",
        header: () => renderSortHeader("Port", "port"),
        cell: ({ row }) => {
          const endpoint = formatServiceEndpoint(row.original.ip_address, row.original.port);
          if (!endpoint) {
            return <span className="text-ink-subtle">—</span>;
          }
          return <span className="font-mono text-[12px] tabular-nums text-ink">{endpoint}</span>;
        },
      },
      {
        id: "protocol",
        accessorKey: "protocol",
        header: () => renderSortHeader("Protocol", "protocol"),
        cell: ({ row }) => (
          <span className="bg-surface px-2 py-0.5 font-mono text-[11px] uppercase text-ink-muted">
            {formatServiceProtocol(row.original.protocol)}
          </span>
        ),
      },
      {
        id: "app_type",
        accessorKey: "app_type",
        header: () => renderSortHeader("App Type", "app_type"),
        cell: ({ row }) =>
          row.original.app_type ? (
            <span className="font-mono text-[12px] text-ink-muted">{row.original.app_type}</span>
          ) : (
            <span className="text-ink-subtle">—</span>
          ),
      },
      {
        id: "status",
        accessorKey: "status",
        header: () => renderSortHeader("Status", "status"),
        cell: ({ row }) => {
          const resolved = resolveServiceStatus(row.original.status);
          return <StatusIndicator tone={resolved.tone} label={resolved.label} />;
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
        id: "actions",
        header: () => <span className="block text-right">Actions</span>,
        cell: ({ row }) => {
          const svc = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${svc.name}`}
                onClick={() => {
                  setEditingService(svc);
                  setServiceDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${svc.name}`}
                onClick={() => setServiceToDelete(svc)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir]);

  const items = servicesQuery.data?.items ?? [];
  const total = servicesQuery.data?.total ?? 0;
  const totalPages = servicesQuery.data?.total_pages ?? 0;

  useEffect(() => {
    if (totalPages > 0 && page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  const table = useTable({
    features: servicesTableFeatures,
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
          <h2 className="text-xl font-semibold tracking-tight text-ink">Services</h2>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" size="sm" onClick={() => setTagsDrawerOpen(true)}>
            <Tags size={16} strokeWidth={1.5} />
            <span>Manage Tags</span>
          </Button>
          <Button
            variant="primary"
            size="sm"
            onClick={() => {
              setEditingService(null);
              setServiceDrawerOpen(true);
            }}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>New Service</span>
          </Button>
        </div>
      </section>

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
              aria-label="Search services"
              placeholder="Search name, port, URL, or app..."
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              className="pl-9"
            />
          </div>

          <Select
            aria-label="Filter by node"
            value={nodeId}
            onChange={(e) => {
              setNodeId(e.target.value);
              setPage(1);
            }}
          >
            <option value="">All nodes</option>
            {nodeOptions.map((opt) => (
              <option key={opt.id} value={opt.id}>
                {"  ".repeat(opt.depth)}
                {opt.name}
              </option>
            ))}
          </Select>

          <Select
            aria-label="Filter by status"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value as "" | ServiceStatusValue);
              setPage(1);
            }}
          >
            <option value="">All statuses</option>
            {SERVICE_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </Select>

          <Select
            aria-label="Filter by protocol"
            value={protocol}
            onChange={(e) => {
              setProtocol(e.target.value as "" | ServiceProtocolValue);
              setPage(1);
            }}
          >
            <option value="">All protocols</option>
            {SERVICE_PROTOCOL_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </Select>

          <Select
            aria-label="Filter by app type"
            value={appType}
            onChange={(e) => {
              setAppType(e.target.value);
              setPage(1);
            }}
          >
            <option value="">All app types</option>
            {appTypeOptions.map((type) => (
              <option key={type} value={type}>
                {type}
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

          {hasActiveFilters && (
            <Button variant="ghost" size="sm" onClick={resetFilters}>
              <X size={16} strokeWidth={1.5} />
              <span>Clear filters</span>
            </Button>
          )}
        </div>

        {servicesQuery.isLoading && (
          <div aria-label="Loading services" className="space-y-2">
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        )}

        {servicesQuery.isError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink-muted"
          >
            {servicesQuery.error instanceof Error
              ? servicesQuery.error.message
              : "Failed to load services."}
          </div>
        )}

        {!servicesQuery.isLoading && !servicesQuery.isError && items.length === 0 && (
          <div className="space-y-2 bg-surface px-6 py-8">
            <p className="text-[14px] font-medium text-ink">
              {hasActiveFilters
                ? "No services match the active filters"
                : "No services cataloged yet"}
            </p>
            <p className="text-[13px] text-ink-muted">
              {hasActiveFilters
                ? "Adjust or clear your filters to view other services."
                : "Catalog applications, web UIs, and network endpoints running across your homelab nodes."}
            </p>
          </div>
        )}

        {!servicesQuery.isLoading && !servicesQuery.isError && items.length > 0 && (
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
                Showing {startIndex}–{endIndex} of {total} services
              </div>

              <div className="flex items-center gap-3">
                <Select
                  aria-label="Rows per page"
                  value={String(pageSize)}
                  onChange={(e) => {
                    setPageSize(Number(e.target.value));
                    setPage(1);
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

      <TagsDrawer open={tagsDrawerOpen} tags={tags} onClose={() => setTagsDrawerOpen(false)} />

      <ServiceFormDrawer
        open={serviceDrawerOpen}
        service={editingService}
        treeRoots={treeRoots}
        tags={tags}
        onClose={() => {
          setServiceDrawerOpen(false);
          setEditingService(null);
        }}
      />

      <Modal
        open={serviceToDelete !== null}
        title="Delete Service"
        description={
          serviceToDelete
            ? `Delete "${serviceToDelete.name}" from the services directory?`
            : undefined
        }
        onClose={() => setServiceToDelete(null)}
      >
        {serviceToDelete && (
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
              <Button variant="secondary" size="sm" onClick={() => setServiceToDelete(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(serviceToDelete.id)}
                className="bg-status-err text-white hover:bg-status-err/90"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete Service"}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
