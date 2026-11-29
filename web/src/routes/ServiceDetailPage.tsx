import { DNSRecordFormDrawer } from "@/components/dns/DNSRecordFormDrawer";
import { LinkedDNSRecordsSection } from "@/components/dns/LinkedDNSRecordsSection";
import { LinkedProxyRoutesSection } from "@/components/proxy/LinkedProxyRoutesSection";
import { ProxyRouteFormDrawer } from "@/components/proxy/ProxyRouteFormDrawer";
import { ServiceFormDrawer } from "@/components/services/ServiceFormDrawer";
import { Button } from "@/components/ui/button";
import { MarkdownView } from "@/components/ui/markdown";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import {
  acknowledgeDNSRecord,
  deleteService,
  getNodesTree,
  getServiceDetail,
  listDNSZones,
  listTags,
  updateService,
} from "@/lib/api/client";
import { isIPv6Address } from "@/lib/dns";
import { formatUTCTimestamp } from "@/lib/inventory";
import {
  formatServiceEndpoint,
  formatServiceProtocol,
  resolveServiceLaunchURL,
  resolveServiceStatus,
} from "@/lib/services";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { ChevronRight, ExternalLink, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

export function ServiceDetailPage() {
  const { serviceId } = useParams({ strict: false }) as { serviceId: string };
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [dnsDrawerOpen, setDnsDrawerOpen] = useState(false);
  const [proxyDrawerOpen, setProxyDrawerOpen] = useState(false);

  const [editingNotes, setEditingNotes] = useState(false);
  const [notesDraft, setNotesDraft] = useState("");
  const [notesTab, setNotesTab] = useState<"write" | "preview">("write");

  const detailQuery = useQuery({
    queryKey: ["inventory", "services", "detail", serviceId],
    queryFn: () => getServiceDetail(serviceId),
    retry: false,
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

  const zonesQuery = useQuery({
    queryKey: ["inventory", "dns", "zones", "all"],
    queryFn: () => listDNSZones({ page: 1, page_size: 100 }),
    retry: false,
  });

  const acknowledgeDNSMutation = useMutation({
    mutationFn: acknowledgeDNSRecord,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    },
  });

  const saveNotesMutation = useMutation({
    mutationFn: (notes: string) => updateService(serviceId, { notes }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "services", "detail", serviceId], updated);
      setEditingNotes(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const removeTagMutation = useMutation({
    mutationFn: (tagIds: string[]) => updateService(serviceId, { tag_ids: tagIds }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "services", "detail", serviceId], updated);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteService(serviceId),
    onSuccess: async () => {
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
      await navigate({ to: "/services" });
    },
  });

  const resetSaveNotes = saveNotesMutation.reset;
  const resetDelete = deleteMutation.reset;

  useEffect(() => {
    void serviceId;
    setEditingNotes(false);
    setNotesDraft("");
    setNotesTab("write");
    setEditDrawerOpen(false);
    setDeleteModalOpen(false);
    resetSaveNotes();
    resetDelete();
  }, [serviceId, resetDelete, resetSaveNotes]);

  if (detailQuery.isLoading) {
    return (
      <div aria-label="Loading service details" className="space-y-4">
        <div className="h-6 w-48 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-40 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (detailQuery.isError || !detailQuery.data) {
    return (
      <section className="max-w-xl space-y-3 border-l-2 border-status-err bg-surface p-6">
        <StatusIndicator tone="err" label="Service unavailable" className="font-medium" />
        <p className="text-[13px] text-ink-muted">
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "The requested service could not be loaded."}
        </p>
        <div>
          <Link
            to="/services"
            className="text-[13px] font-medium text-accent underline underline-offset-2"
          >
            Back to Services
          </Link>
        </div>
      </section>
    );
  }

  const service = detailQuery.data;
  const status = resolveServiceStatus(service.status);
  const endpoint = formatServiceEndpoint(service.ip_address, service.port);
  const launchURL = resolveServiceLaunchURL(service);
  const assignedTags = service.tags ?? [];
  const linkedDNS = service.dns_records ?? [];
  const linkedRoutes = service.proxy_routes ?? [];

  const startEditingNotes = () => {
    setNotesDraft(service.notes ?? "");
    setNotesTab("write");
    setEditingNotes(true);
  };

  return (
    <div className="space-y-8">
      <nav
        aria-label="Service breadcrumb"
        className="flex flex-wrap items-center gap-1.5 text-[12px]"
      >
        <Link
          to="/services"
          className="text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          Services
        </Link>
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <span className="font-medium text-ink">{service.name}</span>
      </nav>

      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-2xl font-semibold tracking-tight text-ink">{service.name}</h2>
            <StatusIndicator tone={status.tone} label={status.label} className="text-[13px]" />
            {service.online !== undefined && (
              <StatusIndicator
                tone={service.online ? "ok" : "err"}
                label={service.online ? "Scan: Online" : "Scan: Offline"}
                className="text-[12px]"
              />
            )}
            <span className="bg-surface px-2 py-0.5 font-mono text-[12px] uppercase text-ink-muted">
              {formatServiceProtocol(service.protocol)}
            </span>
          </div>
          {(service.app_type || service.last_seen_at) && (
            <p className="font-mono text-[12px] text-ink-muted">
              {service.app_type}
              {service.app_type && service.last_seen_at ? " · " : ""}
              {service.last_seen_at
                ? `Last seen ${new Date(service.last_seen_at).toLocaleString()}`
                : ""}
            </p>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {launchURL && (
            <a
              href={launchURL}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex h-8 items-center gap-2 bg-accent px-3 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-accent-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <ExternalLink size={16} strokeWidth={1.5} />
              <span>Open Service</span>
            </a>
          )}
          <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
            <Pencil size={16} strokeWidth={1.5} />
            <span>Edit Service</span>
          </Button>
          <Button variant="destructive" size="sm" onClick={() => setDeleteModalOpen(true)}>
            <Trash2 size={16} strokeWidth={1.5} />
            <span>Delete</span>
          </Button>
        </div>
      </section>

      <section className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-4">
        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Hosting Node
          </div>
          <div className="text-[14px] text-ink">
            <Link
              to="/nodes/$nodeId"
              params={{ nodeId: service.node_id }}
              className="font-medium text-accent hover:text-accent-hover"
            >
              {service.node_name}
            </Link>
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Endpoint
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {service.ip_allocation_id && endpoint ? (
              <Link
                to="/ip-allocations/$allocationId"
                params={{ allocationId: service.ip_allocation_id }}
                className="text-accent hover:text-accent-hover"
              >
                {endpoint}
              </Link>
            ) : (
              endpoint || <span className="font-sans text-[13px] text-ink-muted">Not set</span>
            )}
          </div>
          {service.subnet_id && service.subnet_name && (
            <div className="text-[12px]">
              <Link
                to="/networks/$subnetId"
                params={{ subnetId: service.subnet_id }}
                className="text-ink-muted transition-colors duration-150 hover:text-accent"
              >
                {service.subnet_name}
              </Link>
            </div>
          )}
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            URL / Path
          </div>
          <div className="truncate font-mono text-[13px] text-ink">
            {launchURL ? (
              <a
                href={launchURL}
                target="_blank"
                rel="noopener noreferrer"
                className="text-accent hover:text-accent-hover"
              >
                {service.url}
              </a>
            ) : service.url ? (
              service.url
            ) : (
              <span className="font-sans text-ink-muted">None</span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Last Updated
          </div>
          <div className="font-mono text-[13px] tabular-nums text-ink-muted">
            {formatUTCTimestamp(service.updated_at)}
          </div>
        </div>
      </section>

      <section className="space-y-3">
        <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">Tags</h3>
        {assignedTags.length === 0 ? (
          <p className="text-[13px] text-ink-muted">No tags assigned.</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {assignedTags.map((tag) => (
              <TagChip
                key={tag.id}
                tag={tag}
                onRemove={() =>
                  removeTagMutation.mutate(
                    assignedTags.filter((t) => t.id !== tag.id).map((t) => t.id),
                  )
                }
              />
            ))}
          </div>
        )}
      </section>

      <LinkedDNSRecordsSection
        records={linkedDNS}
        emptyMessage={`No DNS records linked to ${service.name} yet.`}
        directSource="service"
        directLabel="Direct Service Link"
        indirectLabel="Via IP Allocation"
        isAcknowledging={acknowledgeDNSMutation.isPending}
        onAcknowledge={(id) => acknowledgeDNSMutation.mutate(id)}
        headerAction={
          service.ip_allocation_id && (zonesQuery.data?.items ?? []).length > 0 ? (
            <Button variant="secondary" size="sm" onClick={() => setDnsDrawerOpen(true)}>
              <Plus size={16} strokeWidth={1.5} />
              <span>Add DNS Record</span>
            </Button>
          ) : undefined
        }
      />

      <LinkedProxyRoutesSection
        routes={linkedRoutes}
        emptyMessage={`No reverse proxy routes expose ${service.name} yet.`}
        showTarget
        headerAction={
          <Button variant="secondary" size="sm" onClick={() => setProxyDrawerOpen(true)}>
            <Plus size={16} strokeWidth={1.5} />
            <span>Add Proxy Route</span>
          </Button>
        }
      />

      <section className="max-w-3xl space-y-4">
        <div className="flex items-center justify-between gap-4">
          <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
            Markdown Notes
          </h3>
          {!editingNotes && (
            <Button variant="secondary" size="sm" onClick={startEditingNotes}>
              <Pencil size={16} strokeWidth={1.5} />
              <span>Edit Notes</span>
            </Button>
          )}
        </div>

        {editingNotes ? (
          <div className="space-y-4 bg-surface p-5">
            {saveNotesMutation.error instanceof Error && (
              <div
                role="alert"
                className="border-l-2 border-status-err bg-canvas px-3.5 py-2.5 text-[13px] text-ink"
              >
                {saveNotesMutation.error.message}
              </div>
            )}

            <div className="flex items-center gap-2 border-b border-hairline">
              <button
                type="button"
                onClick={() => setNotesTab("write")}
                className={cn(
                  "h-8 cursor-pointer border-b-2 px-3 text-[12px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  notesTab === "write"
                    ? "border-accent text-ink"
                    : "border-transparent text-ink-muted hover:text-ink",
                )}
              >
                Write
              </button>
              <button
                type="button"
                onClick={() => setNotesTab("preview")}
                className={cn(
                  "h-8 cursor-pointer border-b-2 px-3 text-[12px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  notesTab === "preview"
                    ? "border-accent text-ink"
                    : "border-transparent text-ink-muted hover:text-ink",
                )}
              >
                Preview
              </button>
            </div>

            {notesTab === "write" ? (
              <textarea
                aria-label="Markdown notes editor"
                rows={8}
                value={notesDraft}
                onChange={(e) => setNotesDraft(e.target.value)}
                className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              />
            ) : (
              <div className="min-h-[160px] bg-canvas p-4">
                {notesDraft.trim() ? (
                  <MarkdownView content={notesDraft} />
                ) : (
                  <p className="text-[13px] text-ink-subtle">Nothing to preview.</p>
                )}
              </div>
            )}

            <div className="flex items-center gap-3">
              <Button
                variant="primary"
                size="sm"
                disabled={saveNotesMutation.isPending}
                onClick={() => saveNotesMutation.mutate(notesDraft)}
              >
                {saveNotesMutation.isPending ? "Saving..." : "Save Notes"}
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setEditingNotes(false)}>
                Cancel
              </Button>
            </div>
          </div>
        ) : service.notes.trim() ? (
          <div className="bg-surface p-6">
            <MarkdownView content={service.notes} />
          </div>
        ) : (
          <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
            No Markdown notes recorded for {service.name} yet.
          </p>
        )}
      </section>

      <ServiceFormDrawer
        open={editDrawerOpen}
        service={service}
        treeRoots={treeQuery.data ?? []}
        tags={tagsQuery.data ?? []}
        onClose={() => setEditDrawerOpen(false)}
      />

      <DNSRecordFormDrawer
        open={dnsDrawerOpen}
        zones={zonesQuery.data?.items ?? []}
        defaultServiceId={service.id}
        defaultRecordType={service.ip_address && isIPv6Address(service.ip_address) ? "AAAA" : "A"}
        onClose={() => setDnsDrawerOpen(false)}
      />

      <ProxyRouteFormDrawer
        open={proxyDrawerOpen}
        tags={tagsQuery.data ?? []}
        defaultServiceId={service.id}
        onClose={() => setProxyDrawerOpen(false)}
      />

      <Modal
        open={deleteModalOpen}
        title="Delete Service"
        description={`Delete "${service.name}" from the services directory?`}
        onClose={() => setDeleteModalOpen(false)}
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
            <Button variant="secondary" size="sm" onClick={() => setDeleteModalOpen(false)}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={deleteMutation.isPending}
              onClick={() => deleteMutation.mutate()}
              className="bg-status-err text-white hover:bg-status-err/90"
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Service"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
