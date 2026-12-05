import { TagsDrawer } from "@/components/inventory/TagsDrawer";
import { ProxyRouteFormDrawer } from "@/components/proxy/ProxyRouteFormDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryProxyRoute,
  deleteProxyRoute,
  getProxyRoute,
  listProxyRoutes,
  listTags,
  updateProxyRoute,
} from "@/lib/api/client";
import { PROXY_TLS_MODE_OPTIONS, type ProxyTLSModeValue, formatTLSMode } from "@/lib/proxy-routes";
import { useDeepLinkEntity } from "@/lib/use-deep-link-entity";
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
  FileCode2,
  Pencil,
  Plus,
  Search,
  Tags,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";

type SortColumn = "hostname" | "service_name" | "target_id" | "tls_mode" | "enabled" | "updated_at";

const proxyRoutesTableFeatures = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
});

export function ProxyRoutesPage() {
  const queryClient = useQueryClient();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialParams = useMemo(() => new URLSearchParams(searchStr), [searchStr]);

  const [search, setSearch] = useState(initialParams.get("search") ?? "");
  const [targetFilter, setTargetFilter] = useState("");
  const [tlsMode, setTlsMode] = useState<"" | ProxyTLSModeValue>("");
  const [enabledFilter, setEnabledFilter] = useState<"" | "true" | "false">("");
  const [tagId, setTagId] = useState(initialParams.get("tag_id") ?? "");
  const [sortBy, setSortBy] = useState<SortColumn>("hostname");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const [tagsDrawerOpen, setTagsDrawerOpen] = useState(false);
  const [routeDrawerOpen, setRouteDrawerOpen] = useState(false);
  const [editingRoute, setEditingRoute] = useState<InventoryProxyRoute | null>(null);
  const [routeToDelete, setRouteToDelete] = useState<InventoryProxyRoute | null>(null);

  const { clearParam: clearRouteParam } = useDeepLinkEntity({
    paramName: "route",
    basePath: "/proxy-routes",
    queryKeyPrefix: ["inventory", "proxy-routes", "detail"],
    fetcher: getProxyRoute,
    onOpen: (route) => {
      setEditingRoute(route);
      setRouteDrawerOpen(true);
    },
  });

  useEffect(() => {
    const params = new URLSearchParams(searchStr);
    const nextTag = params.get("tag_id");
    if (nextTag !== null) {
      setTagId(nextTag);
      setPage(1);
    }
    const nextSearch = params.get("search");
    if (nextSearch !== null) {
      setSearch(nextSearch);
      setPage(1);
    }
  }, [searchStr]);

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "proxy-routes"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const toggleEnabledMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      updateProxyRoute(id, { enabled }),
    onSuccess: async () => {
      await invalidateAll();
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteProxyRoute,
    onSuccess: async () => {
      setRouteToDelete(null);
      await invalidateAll();
    },
  });

  const tagsQuery = useQuery({
    queryKey: ["inventory", "tags"],
    queryFn: listTags,
    retry: false,
  });

  const routesQuery = useQuery({
    queryKey: [
      "inventory",
      "proxy-routes",
      "list",
      { search, targetFilter, tlsMode, enabledFilter, tagId, sortBy, sortDir, page, pageSize },
    ],
    queryFn: () =>
      listProxyRoutes({
        search: search.trim() || undefined,
        target_id: targetFilter.trim() || undefined,
        tls_mode: tlsMode || undefined,
        enabled: enabledFilter || undefined,
        tag_id: tagId || undefined,
        sort_by: sortBy,
        sort_dir: sortDir,
        page,
        page_size: pageSize,
      }),
    retry: false,
  });

  const hasActiveFilters =
    search.trim() !== "" ||
    targetFilter.trim() !== "" ||
    tlsMode !== "" ||
    enabledFilter !== "" ||
    tagId !== "";

  const resetFilters = () => {
    setSearch("");
    setTargetFilter("");
    setTlsMode("");
    setEnabledFilter("");
    setTagId("");
    setPage(1);
  };

  const columns = useMemo<
    ColumnDef<typeof proxyRoutesTableFeatures, InventoryProxyRoute, unknown>[]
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
        id: "hostname",
        accessorKey: "hostname",
        header: () => renderSortHeader("Hostname", "hostname"),
        cell: ({ row }) => {
          const route = row.original;
          return (
            <div className="space-y-0.5 py-1">
              <div className="flex items-center gap-2">
                <span className="font-mono text-[13px] font-medium text-ink">{route.hostname}</span>
                {route.custom_directives.trim() !== "" && (
                  <span
                    title="Has custom Caddy directives"
                    className="inline-flex items-center gap-1 bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-ink-muted"
                  >
                    <FileCode2 size={16} strokeWidth={1.5} />
                    <span>Snippet</span>
                  </span>
                )}
              </div>
              {route.notes.trim() !== "" && (
                <p className="max-w-[260px] truncate text-[12px] text-ink-muted">{route.notes}</p>
              )}
            </div>
          );
        },
      },
      {
        id: "upstream",
        accessorKey: "service_name",
        header: () => renderSortHeader("Upstream", "service_name"),
        cell: ({ row }) => {
          const route = row.original;
          return (
            <div className="space-y-0.5 py-1">
              {route.service_id ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  <Link
                    to="/services/$serviceId"
                    params={{ serviceId: route.service_id }}
                    className="font-medium text-accent hover:text-accent-hover"
                  >
                    {route.service_name || "Service"}
                  </Link>
                  {route.service_node_name && (
                    <span className="text-[11px] text-ink-subtle">({route.service_node_name})</span>
                  )}
                </div>
              ) : (
                <span className="text-[11px] uppercase tracking-wider text-ink-subtle">
                  Explicit URL
                </span>
              )}
              <div className="font-mono text-[12px] tabular-nums text-ink-muted">
                {route.resolved_upstream || "—"}
              </div>
            </div>
          );
        },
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
            <span className="text-ink-subtle">Default</span>
          ),
      },
      {
        id: "tls_mode",
        accessorKey: "tls_mode",
        header: () => renderSortHeader("TLS", "tls_mode"),
        cell: ({ row }) => (
          <span className="bg-surface px-2 py-0.5 font-mono text-[11px] uppercase text-ink">
            {formatTLSMode(row.original.tls_mode)}
          </span>
        ),
      },
      {
        id: "enabled",
        accessorKey: "enabled",
        header: () => renderSortHeader("Enabled", "enabled"),
        cell: ({ row }) => {
          const route = row.original;
          return (
            <Switch
              aria-label={`Toggle ${route.hostname}`}
              checked={route.enabled}
              disabled={toggleEnabledMutation.isPending}
              onCheckedChange={(checked) =>
                toggleEnabledMutation.mutate({ id: route.id, enabled: checked })
              }
            />
          );
        },
      },
      {
        id: "tags",
        header: "Tags",
        cell: ({ row }) => {
          const routeTags = row.original.tags ?? [];
          if (routeTags.length === 0) {
            return <span className="text-ink-subtle">—</span>;
          }
          return (
            <div className="flex flex-wrap gap-1.5">
              {routeTags.map((tag) => (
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
          const route = row.original;
          return (
            <div className="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Edit ${route.hostname}`}
                onClick={() => {
                  setEditingRoute(route);
                  setRouteDrawerOpen(true);
                }}
              >
                <Pencil size={16} strokeWidth={1.5} />
              </Button>
              <Button
                variant="destructive"
                size="icon"
                aria-label={`Delete ${route.hostname}`}
                onClick={() => setRouteToDelete(route)}
              >
                <Trash2 size={16} strokeWidth={1.5} />
              </Button>
            </div>
          );
        },
      },
    ];
  }, [sortBy, sortDir, toggleEnabledMutation]);

  const data = routesQuery.data?.items ?? [];
  const total = routesQuery.data?.total ?? 0;
  const totalPages = routesQuery.data?.total_pages ?? 0;

  const table = useTable({
    features: proxyRoutesTableFeatures,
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
          <h2 className="text-2xl font-semibold tracking-tight text-ink">Reverse Proxy Routes</h2>
          <p className="text-[13px] text-ink-muted">
            Map external and internal domains to upstream Services or explicit URLs with Caddy TLS
            and directive snippets.
          </p>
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
              setEditingRoute(null);
              setRouteDrawerOpen(true);
            }}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>New Route</span>
          </Button>
        </div>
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
              aria-label="Search reverse proxy routes"
              placeholder="Search hostname, upstream, service, target, or snippet..."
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
            className="w-40 font-mono"
          />

          <Select
            aria-label="Filter by TLS mode"
            value={tlsMode}
            onChange={(e) => {
              setTlsMode(e.target.value as "" | ProxyTLSModeValue);
              setPage(1);
            }}
          >
            <option value="">All TLS modes</option>
            {PROXY_TLS_MODE_OPTIONS.map((opt) => (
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

        {routesQuery.isError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {routesQuery.error instanceof Error
              ? routesQuery.error.message
              : "Failed to load reverse proxy routes."}
          </div>
        )}

        {routesQuery.isLoading ? (
          <div aria-label="Loading reverse proxy routes" className="space-y-2">
            <div className="h-9 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        ) : data.length === 0 ? (
          <div className="bg-surface px-6 py-12 text-center">
            <p className="text-[14px] font-medium text-ink">
              {hasActiveFilters
                ? "No reverse proxy routes match the active filters"
                : "No reverse proxy routes yet"}
            </p>
            <p className="mt-1 text-[13px] text-ink-muted">
              {hasActiveFilters
                ? "Adjust or clear filters to inspect routes."
                : "Define your first route to tie a domain to an upstream Service or URL."}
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
                {Math.min(page * pageSize, total)} of {total} {total === 1 ? "route" : "routes"}
              </div>
              <div className="flex items-center gap-3">
                <div className="inline-flex items-center gap-2">
                  <span>Rows</span>
                  <Select
                    aria-label="Routes per page"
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

      <TagsDrawer
        open={tagsDrawerOpen}
        tags={tagsQuery.data ?? []}
        onClose={() => setTagsDrawerOpen(false)}
      />

      <ProxyRouteFormDrawer
        open={routeDrawerOpen}
        route={editingRoute}
        tags={tagsQuery.data ?? []}
        onClose={() => {
          setRouteDrawerOpen(false);
          setEditingRoute(null);
          clearRouteParam();
        }}
      />

      <Modal
        open={Boolean(routeToDelete)}
        title="Delete Reverse Proxy Route"
        description={
          routeToDelete ? `Delete reverse proxy route for "${routeToDelete.hostname}"?` : undefined
        }
        onClose={() => setRouteToDelete(null)}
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
            <Button variant="secondary" size="sm" onClick={() => setRouteToDelete(null)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (routeToDelete) {
                  deleteMutation.mutate(routeToDelete.id);
                }
              }}
              className="bg-status-err text-white hover:bg-status-err/90"
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Route"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
