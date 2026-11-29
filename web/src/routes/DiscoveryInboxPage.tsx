import { InboxMergeDrawer } from "@/components/discovery/InboxMergeDrawer";
import { InboxPromoteDrawer } from "@/components/discovery/InboxPromoteDrawer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type InboxItem,
  ignoreDiscoveryInboxItem,
  listDiscoveryInbox,
  listNodes,
  listServices,
  listSubnets,
  unignoreDiscoveryInboxItem,
} from "@/lib/api/client";
import { formatTimestamp } from "@/lib/jobs";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight, EyeOff, GitMerge, PlusCircle, RotateCcw, Search } from "lucide-react";
import { useState } from "react";

type InboxTab = "pending" | "ignored" | "promoted" | "merged" | "all";

const INBOX_TABS: { id: InboxTab; label: string }[] = [
  { id: "pending", label: "Pending" },
  { id: "ignored", label: "Ignored" },
  { id: "promoted", label: "Promoted" },
  { id: "merged", label: "Merged" },
  { id: "all", label: "All" },
];

export function DiscoveryInboxPage() {
  const queryClient = useQueryClient();

  const [statusTab, setStatusTab] = useState<InboxTab>("pending");
  const [itemTypeFilter, setItemTypeFilter] = useState<"" | "host" | "service">("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [actionError, setActionError] = useState<string | null>(null);

  const [promoteItem, setPromoteItem] = useState<InboxItem | null>(null);
  const [mergeItem, setMergeItem] = useState<InboxItem | null>(null);

  const inboxQuery = useQuery({
    queryKey: ["discovery", "inbox", "list", { statusTab, itemTypeFilter, search, page }],
    queryFn: () =>
      listDiscoveryInbox({
        status: statusTab,
        item_type: itemTypeFilter || undefined,
        search: search.trim() || undefined,
        page,
        page_size: 25,
      }),
    retry: false,
  });

  const nodesQuery = useQuery({
    queryKey: ["nodes", "list", "for-inbox"],
    queryFn: () => listNodes({ page: 1, page_size: 100 }),
    retry: false,
  });

  const subnetsQuery = useQuery({
    queryKey: ["ipam", "subnets", "for-inbox"],
    queryFn: () => listSubnets({ page: 1, page_size: 100 }),
    retry: false,
  });

  const servicesQuery = useQuery({
    queryKey: ["services", "list", "for-inbox"],
    queryFn: () => listServices({ page: 1, page_size: 100 }),
    retry: false,
  });

  const ignoreMutation = useMutation({
    mutationFn: (id: string) => ignoreDiscoveryInboxItem(id),
    onSuccess: async () => {
      setActionError(null);
      await queryClient.invalidateQueries({ queryKey: ["discovery", "inbox"] });
    },
    onError: (err) => {
      setActionError(err instanceof Error ? err.message : "Failed to ignore finding.");
    },
  });

  const unignoreMutation = useMutation({
    mutationFn: (id: string) => unignoreDiscoveryInboxItem(id),
    onSuccess: async () => {
      setActionError(null);
      await queryClient.invalidateQueries({ queryKey: ["discovery", "inbox"] });
    },
    onError: (err) => {
      setActionError(err instanceof Error ? err.message : "Failed to restore finding.");
    },
  });

  const items = inboxQuery.data?.items ?? [];
  const totalPages = inboxQuery.data?.total_pages ?? 0;
  const totalItems = inboxQuery.data?.total ?? items.length;
  const counts = inboxQuery.data?.counts ?? {
    pending: 0,
    ignored: 0,
    promoted: 0,
    merged: 0,
    total: 0,
  };

  const countForTab = (tab: InboxTab): number => {
    switch (tab) {
      case "pending":
        return counts.pending;
      case "ignored":
        return counts.ignored;
      case "promoted":
        return counts.promoted;
      case "merged":
        return counts.merged;
      default:
        return counts.total;
    }
  };

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-xl font-semibold tracking-tight text-ink">Discovery Inbox</h1>
          <p className="text-[13px] text-ink-muted">
            Review newly discovered devices, IPs, ports, and applications before promoting or
            merging them into your inventory.
          </p>
        </div>
        <Link to="/scans">
          <Button variant="secondary" size="md">
            View Scans
          </Button>
        </Link>
      </header>

      {actionError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {actionError}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-hairline">
        <div role="tablist" aria-label="Discovery Inbox status filter" className="flex gap-1">
          {INBOX_TABS.map((tab) => {
            const active = statusTab === tab.id;
            const count = countForTab(tab.id);
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => {
                  setStatusTab(tab.id);
                  setPage(1);
                }}
                className={cn(
                  "inline-flex cursor-pointer items-center gap-2 border-b px-3 py-2 text-[13px] font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  active
                    ? "border-accent text-ink"
                    : "border-transparent text-ink-muted hover:text-ink",
                )}
              >
                <span>{tab.label}</span>
                <span className="font-mono text-[11px] tabular-nums text-ink-subtle">{count}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2 pb-2">
          <div className="relative">
            <Search
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
              className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-ink-subtle"
            />
            <Input
              aria-label="Search Discovery Inbox"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
              placeholder="Search IP, MAC, hostname, app..."
              className="w-60 pl-8"
            />
          </div>

          <Select
            aria-label="Filter inbox by type"
            value={itemTypeFilter}
            onChange={(e) => {
              setItemTypeFilter(e.target.value as "" | "host" | "service");
              setPage(1);
            }}
            className="w-36"
          >
            <option value="">All types</option>
            <option value="host">Hosts</option>
            <option value="service">Services</option>
          </Select>
        </div>
      </div>

      {inboxQuery.isLoading ? (
        <div aria-label="Loading Discovery Inbox" className="space-y-2">
          <div className="h-12 w-full animate-pulse bg-surface" />
          <div className="h-12 w-full animate-pulse bg-surface" />
        </div>
      ) : inboxQuery.isError ? (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {inboxQuery.error instanceof Error
            ? inboxQuery.error.message
            : "Failed to load Discovery Inbox."}
        </div>
      ) : items.length === 0 ? (
        <div className="bg-surface px-6 py-8">
          <div className="max-w-md space-y-3">
            <div className="text-[14px] font-medium text-ink">
              {statusTab === "pending" ? "Discovery Inbox is clear" : `No ${statusTab} findings`}
            </div>
            <p className="text-[13px] leading-relaxed text-ink-muted">
              {statusTab === "pending"
                ? "All discovered devices and applications have been reconciled with your inventory or triaged."
                : "Findings matching this triage status will appear here."}
            </p>
            {statusTab === "pending" && (
              <div>
                <Link to="/scans">
                  <Button variant="primary" size="sm">
                    Run a Network Scan
                  </Button>
                </Link>
              </div>
            )}
          </div>
        </div>
      ) : (
        <div className="space-y-4">
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead>
                <tr className="sticky top-0 border-b border-hairline bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  <th className="px-3 py-2.5">Type</th>
                  <th className="px-3 py-2.5">Discovered Asset</th>
                  <th className="px-3 py-2.5">Ports &amp; Application</th>
                  <th className="px-3 py-2.5">Seen</th>
                  <th className="px-3 py-2.5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr
                    key={item.id}
                    className="border-b border-hairline align-top transition-colors hover:bg-surface/60"
                  >
                    <td className="px-3 py-2.5">
                      <StatusIndicator
                        tone={
                          item.status === "pending"
                            ? "warn"
                            : item.status === "promoted" || item.status === "merged"
                              ? "ok"
                              : "neutral"
                        }
                        label={item.item_type === "service" ? "Service" : "Host"}
                      />
                      {statusTab === "all" && (
                        <div className="mt-1 font-mono text-[11px] uppercase text-ink-subtle">
                          {item.status}
                        </div>
                      )}
                    </td>

                    <td className="px-3 py-2.5">
                      <div className="font-mono text-[13px] font-medium tabular-nums text-ink">
                        {item.ip_address}
                        {item.item_type === "service" && item.port ? `:${item.port}` : ""}
                      </div>
                      {item.hostname && (
                        <div className="mt-0.5 font-mono text-[12px] text-ink-muted">
                          {item.hostname}
                        </div>
                      )}
                      {item.mac_address && (
                        <div className="mt-0.5 font-mono text-[11px] text-ink-subtle">
                          {item.mac_address}
                        </div>
                      )}
                      {item.subnet_name && (
                        <div className="mt-0.5 text-[11px] text-ink-subtle">
                          Subnet: {item.subnet_name}{" "}
                          <span className="font-mono">({item.subnet_cidr})</span>
                        </div>
                      )}
                      {item.matched_node_name && (
                        <div className="mt-0.5 text-[11px] text-ink-muted">
                          Matched Node:{" "}
                          <span className="font-medium">{item.matched_node_name}</span>
                        </div>
                      )}
                    </td>

                    <td className="px-3 py-2.5">
                      {item.app_name || item.app_type ? (
                        <div className="font-medium text-ink">
                          {item.app_name || item.app_type}
                          {item.port && (
                            <span className="ml-2 bg-surface px-1.5 py-0.5 font-mono text-[11px] font-normal tabular-nums text-ink-muted">
                              {item.port}/{item.protocol || "tcp"}
                            </span>
                          )}
                        </div>
                      ) : item.fingerprint_summary ? (
                        <div className="font-mono text-[12px] text-ink-muted">
                          {item.fingerprint_summary}
                        </div>
                      ) : (
                        <span className="text-[12px] text-ink-subtle">—</span>
                      )}
                      {item.url && (
                        <div className="mt-0.5 font-mono text-[11px] text-ink-subtle">
                          {item.url}
                        </div>
                      )}
                      {item.tls_sans && item.tls_sans.length > 0 && (
                        <div className="mt-0.5 font-mono text-[11px] text-ink-subtle">
                          SANs: {item.tls_sans.join(", ")}
                        </div>
                      )}
                      {item.resolution_note && (
                        <div className="mt-1 text-[11px] text-ink-muted">
                          Note: {item.resolution_note}
                        </div>
                      )}
                    </td>

                    <td className="px-3 py-2.5 font-mono text-[12px] tabular-nums text-ink-muted">
                      <div>{item.seen_count}x</div>
                      <div className="text-[11px] text-ink-subtle">
                        {formatTimestamp(item.last_seen_at)}
                      </div>
                    </td>

                    <td className="px-3 py-2.5 text-right">
                      {item.status === "pending" ? (
                        <div className="inline-flex items-center justify-end gap-1">
                          <Button
                            size="sm"
                            variant="secondary"
                            onClick={() => setPromoteItem(item)}
                          >
                            <PlusCircle size={16} strokeWidth={1.5} aria-hidden="true" />
                            Promote
                          </Button>
                          <Button size="sm" variant="secondary" onClick={() => setMergeItem(item)}>
                            <GitMerge size={16} strokeWidth={1.5} aria-hidden="true" />
                            Merge
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={ignoreMutation.isPending}
                            onClick={() => ignoreMutation.mutate(item.id)}
                          >
                            <EyeOff size={16} strokeWidth={1.5} aria-hidden="true" />
                            Ignore
                          </Button>
                        </div>
                      ) : item.status === "ignored" ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={unignoreMutation.isPending}
                          onClick={() => unignoreMutation.mutate(item.id)}
                        >
                          <RotateCcw size={16} strokeWidth={1.5} aria-hidden="true" />
                          Restore
                        </Button>
                      ) : (
                        <div className="inline-flex flex-wrap items-center justify-end gap-2 text-[12px]">
                          {item.resolved_node_id && (
                            <Link
                              to="/nodes/$nodeId"
                              params={{ nodeId: item.resolved_node_id }}
                              className="inline-flex items-center gap-1 text-accent hover:underline"
                            >
                              <span>{item.resolved_node_name || "Node"}</span>
                              <ArrowUpRight size={16} strokeWidth={1.5} aria-hidden="true" />
                            </Link>
                          )}
                          {item.resolved_service_id && (
                            <Link
                              to="/services/$serviceId"
                              params={{ serviceId: item.resolved_service_id }}
                              className="inline-flex items-center gap-1 text-accent hover:underline"
                            >
                              <span>{item.resolved_service_name || "Service"}</span>
                              <ArrowUpRight size={16} strokeWidth={1.5} aria-hidden="true" />
                            </Link>
                          )}
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {totalPages > 1 && (
            <div className="flex items-center justify-between pt-2 text-[12px] text-ink-muted">
              <span className="font-mono tabular-nums">
                Page {page} of {totalPages} · {totalItems} findings
              </span>
              <div className="flex items-center gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  Previous
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  Next
                </Button>
              </div>
            </div>
          )}
        </div>
      )}

      <InboxPromoteDrawer
        item={promoteItem}
        nodes={nodesQuery.data?.items ?? []}
        subnets={subnetsQuery.data?.items ?? []}
        onClose={() => setPromoteItem(null)}
      />

      <InboxMergeDrawer
        item={mergeItem}
        nodes={nodesQuery.data?.items ?? []}
        services={servicesQuery.data?.items ?? []}
        subnets={subnetsQuery.data?.items ?? []}
        onClose={() => setMergeItem(null)}
      />
    </div>
  );
}
