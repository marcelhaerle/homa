import { DNSRecordFormDrawer } from "@/components/dns/DNSRecordFormDrawer";
import { LinkedDNSRecordsSection } from "@/components/dns/LinkedDNSRecordsSection";
import { IPAllocationFormDrawer } from "@/components/ipam/IPAllocationFormDrawer";
import { LinkedProxyRoutesSection } from "@/components/proxy/LinkedProxyRoutesSection";
import { Button } from "@/components/ui/button";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  acknowledgeDNSRecord,
  deleteIPAllocation,
  getIPAllocationDetail,
  getNodesTree,
  listDNSZones,
} from "@/lib/api/client";
import { isIPv6Address } from "@/lib/dns";
import { formatAllocationType, resolveAllocationStatus } from "@/lib/ipam";
import { formatServiceProtocol, resolveServiceStatus } from "@/lib/services";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { ChevronRight, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

export function IPAllocationDetailPage() {
  const { allocationId } = useParams({ strict: false }) as { allocationId: string };
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [dnsDrawerOpen, setDnsDrawerOpen] = useState(false);

  const detailQuery = useQuery({
    queryKey: ["inventory", "ip-allocations", "detail", allocationId],
    queryFn: () => getIPAllocationDetail(allocationId),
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

  const acknowledgeMutation = useMutation({
    mutationFn: acknowledgeDNSRecord,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteIPAllocation(allocationId),
    onSuccess: async () => {
      const subnetId = detailQuery.data?.subnet_id;
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
      if (subnetId) {
        await navigate({ to: "/networks/$subnetId", params: { subnetId } });
      } else {
        await navigate({ to: "/networks" });
      }
    },
  });

  const resetDelete = deleteMutation.reset;
  useEffect(() => {
    void allocationId;
    setEditDrawerOpen(false);
    setDeleteModalOpen(false);
    setDnsDrawerOpen(false);
    resetDelete();
  }, [allocationId, resetDelete]);

  if (detailQuery.isLoading) {
    return (
      <div aria-label="Loading IP allocation details" className="space-y-4">
        <div className="h-6 w-48 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-40 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (detailQuery.isError || !detailQuery.data) {
    return (
      <section className="max-w-xl space-y-3 border-l-2 border-status-err bg-surface p-6">
        <StatusIndicator tone="err" label="IP allocation unavailable" className="font-medium" />
        <p className="text-[13px] text-ink-muted">
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "The requested IP allocation could not be loaded."}
        </p>
        <div>
          <Link
            to="/networks"
            className="text-[13px] font-medium text-accent underline underline-offset-2"
          >
            Back to Networks & IPAM
          </Link>
        </div>
      </section>
    );
  }

  const alloc = detailQuery.data;
  const status = resolveAllocationStatus(alloc.status);
  const linkedServices = alloc.services ?? [];
  const linkedDNS = alloc.dns_records ?? [];
  const linkedRoutes = alloc.proxy_routes ?? [];
  const impactedDNS = linkedDNS.filter((r) => r.ip_changed);

  return (
    <div className="space-y-8">
      <nav
        aria-label="IP allocation breadcrumb"
        className="flex flex-wrap items-center gap-1.5 text-[12px]"
      >
        <Link
          to="/networks"
          className="text-ink-muted transition-colors duration-150 hover:text-ink"
        >
          Networks & IPAM
        </Link>
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <Link
          to="/networks/$subnetId"
          params={{ subnetId: alloc.subnet_id }}
          className="text-ink-muted transition-colors duration-150 hover:text-ink"
        >
          {alloc.subnet_name}
        </Link>
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <span className="font-mono font-medium text-ink">{alloc.address}</span>
      </nav>

      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="font-mono text-2xl font-semibold tracking-tight tabular-nums text-ink">
              {alloc.address}
            </h2>
            <StatusIndicator tone={status.tone} label={status.label} className="text-[13px]" />
            <span className="bg-surface px-2 py-0.5 font-mono text-[12px] uppercase text-ink-muted">
              {formatAllocationType(alloc.allocation_type)}
            </span>
            {alloc.in_dhcp_range && (
              <span className="bg-elevated px-2 py-0.5 font-mono text-[11px] text-ink-muted">
                DHCP Pool
              </span>
            )}
          </div>
          {alloc.notes && <p className="text-[13px] text-ink-muted">{alloc.notes}</p>}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="primary"
            size="sm"
            disabled={(zonesQuery.data?.items ?? []).length === 0}
            onClick={() => setDnsDrawerOpen(true)}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>Add DNS Record</span>
          </Button>
          <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
            <Pencil size={16} strokeWidth={1.5} />
            <span>Edit IP</span>
          </Button>
          <Button variant="destructive" size="sm" onClick={() => setDeleteModalOpen(true)}>
            <Trash2 size={16} strokeWidth={1.5} />
            <span>Delete</span>
          </Button>
        </div>
      </section>

      {impactedDNS.length > 0 && (
        <output className="block space-y-1.5 border-l-2 border-status-warn bg-surface px-4 py-3">
          <StatusIndicator
            tone="warn"
            label={`${impactedDNS.length} linked DNS ${impactedDNS.length === 1 ? "record" : "records"} impacted by an IP address change`}
            className="font-medium"
          />
          <p className="text-[12px] text-ink-muted">
            Review the updated resolved values below and acknowledge once verified or synced.
          </p>
        </output>
      )}

      <section className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-4">
        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Subnet
          </div>
          <div className="text-[14px]">
            <Link
              to="/networks/$subnetId"
              params={{ subnetId: alloc.subnet_id }}
              className="font-medium text-accent hover:text-accent-hover"
            >
              {alloc.subnet_name}
            </Link>
          </div>
          <div className="font-mono text-[12px] tabular-nums text-ink-muted">
            {alloc.subnet_cidr}
            {alloc.subnet_vlan_id !== undefined ? ` · VLAN ${alloc.subnet_vlan_id}` : ""}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Linked Node
          </div>
          <div className="text-[14px] text-ink">
            {alloc.node_id && alloc.node_name ? (
              <Link
                to="/nodes/$nodeId"
                params={{ nodeId: alloc.node_id }}
                className="font-medium text-accent hover:text-accent-hover"
              >
                {alloc.node_name}
              </Link>
            ) : (
              <span className="text-[13px] text-ink-muted">Unassigned</span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            MAC Address
          </div>
          <div className="font-mono text-[14px] text-ink">
            {alloc.mac_address || (
              <span className="font-sans text-[13px] text-ink-muted">None</span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Linked DNS Records
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {linkedDNS.length}
            {impactedDNS.length > 0 && (
              <span className="ml-2 text-[12px] text-status-warn">
                ({impactedDNS.length} impacted)
              </span>
            )}
          </div>
        </div>
      </section>

      <LinkedDNSRecordsSection
        records={linkedDNS}
        emptyMessage={`No DNS records linked to ${alloc.address} yet.`}
        directSource="ip_allocation"
        directLabel="Direct IP Link"
        indirectLabel="Via Service"
        isAcknowledging={acknowledgeMutation.isPending}
        onAcknowledge={(id) => acknowledgeMutation.mutate(id)}
      />

      <section className="space-y-3">
        <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
          Bound Services ({linkedServices.length})
        </h3>
        {linkedServices.length === 0 ? (
          <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
            No services are bound to {alloc.address}.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead className="bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                <tr className="border-b border-hairline">
                  <th className="h-9 px-3 font-medium">Service</th>
                  <th className="h-9 px-3 font-medium">Node</th>
                  <th className="h-9 px-3 font-medium">Port / Protocol</th>
                  <th className="h-9 px-3 font-medium">Status</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-hairline">
                {linkedServices.map((svc) => {
                  const st = resolveServiceStatus(svc.status);
                  return (
                    <tr key={svc.id} className="hover:bg-surface/80">
                      <td className="px-3 py-2">
                        <Link
                          to="/services/$serviceId"
                          params={{ serviceId: svc.id }}
                          className="font-medium text-accent hover:text-accent-hover"
                        >
                          {svc.name}
                        </Link>
                      </td>
                      <td className="px-3 py-2">
                        <Link
                          to="/nodes/$nodeId"
                          params={{ nodeId: svc.node_id }}
                          className="text-ink-muted hover:text-accent"
                        >
                          {svc.node_name}
                        </Link>
                      </td>
                      <td className="px-3 py-2 font-mono text-[12px] tabular-nums text-ink-muted">
                        {formatServiceProtocol(svc.protocol)}
                        {svc.port ? ` :${svc.port}` : ""}
                      </td>
                      <td className="px-3 py-2">
                        <StatusIndicator tone={st.tone} label={st.label} className="text-[12px]" />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <LinkedProxyRoutesSection
        routes={linkedRoutes}
        emptyMessage={`No reverse proxy routes target services on ${alloc.address}.`}
      />

      <IPAllocationFormDrawer
        open={editDrawerOpen}
        allocation={alloc}
        treeRoots={treeQuery.data ?? []}
        onClose={() => setEditDrawerOpen(false)}
      />

      <DNSRecordFormDrawer
        open={dnsDrawerOpen}
        zones={zonesQuery.data?.items ?? []}
        defaultIPAllocationId={alloc.id}
        defaultRecordType={isIPv6Address(alloc.address) ? "AAAA" : "A"}
        onClose={() => setDnsDrawerOpen(false)}
      />

      <Modal
        open={deleteModalOpen}
        title="Delete IP Allocation"
        description={`Delete IP allocation ${alloc.address}? Linked DNS records will be flagged as unresolved.`}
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
              {deleteMutation.isPending ? "Deleting..." : "Delete IP"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
