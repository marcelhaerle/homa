import { EntityChecksPauseSection } from "@/components/checks/EntityChecksPauseSection";
import { IPAllocationFormDrawer } from "@/components/ipam/IPAllocationFormDrawer";
import { IPAllocationsTable } from "@/components/ipam/IPAllocationsTable";
import { SubnetFormDrawer } from "@/components/ipam/SubnetFormDrawer";
import { UtilizationBar } from "@/components/ipam/UtilizationBar";
import { Button } from "@/components/ui/button";
import { MarkdownView } from "@/components/ui/markdown";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import { EntityDeleteModal } from "@/components/wiki/EntityDeleteModal";
import { EntityWikiSection } from "@/components/wiki/EntityWikiSection";
import {
  type InventoryIPAllocation,
  deleteSubnet,
  getNextAvailableIP,
  getNodesTree,
  getSubnetDetail,
  listTags,
  updateSubnet,
} from "@/lib/api/client";
import { formatCapacityCount } from "@/lib/ipam";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useRouterState } from "@tanstack/react-router";
import { ChevronRight, Pencil, Plus, Sparkles, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

export function SubnetDetailPage() {
  const { subnetId } = useParams({ strict: false }) as { subnetId: string };
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialSearch = new URLSearchParams(searchStr).get("search") ?? "";
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);

  const [allocDrawerOpen, setAllocDrawerOpen] = useState(false);
  const [editingAllocation, setEditingAllocation] = useState<InventoryIPAllocation | null>(null);
  const [prefilledAddress, setPrefilledAddress] = useState<string | undefined>(undefined);
  const [prefilledInDhcp, setPrefilledInDhcp] = useState<boolean | undefined>(undefined);

  const [editingNotes, setEditingNotes] = useState(false);
  const [notesDraft, setNotesDraft] = useState("");
  const [notesTab, setNotesTab] = useState<"write" | "preview">("write");

  const detailQuery = useQuery({
    queryKey: ["inventory", "subnets", "detail", subnetId],
    queryFn: () => getSubnetDetail(subnetId),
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

  const nextIPMutation = useMutation({
    mutationFn: () => getNextAvailableIP(subnetId),
    onSuccess: (res) => {
      setEditingAllocation(null);
      setPrefilledAddress(res.address);
      setPrefilledInDhcp(res.in_dhcp_range);
      setAllocDrawerOpen(true);
    },
  });

  const saveNotesMutation = useMutation({
    mutationFn: (notes: string) => updateSubnet(subnetId, { notes }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "subnets", "detail", subnetId], updated);
      setEditingNotes(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
    },
  });

  const removeTagMutation = useMutation({
    mutationFn: (tagIds: string[]) => updateSubnet(subnetId, { tag_ids: tagIds }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "subnets", "detail", subnetId], updated);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteSubnet(subnetId),
    onSuccess: async () => {
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
      await navigate({ to: "/networks" });
    },
  });

  const resetNextIP = nextIPMutation.reset;
  const resetSaveNotes = saveNotesMutation.reset;
  const resetDelete = deleteMutation.reset;

  useEffect(() => {
    void subnetId;
    setEditingNotes(false);
    setNotesDraft("");
    setNotesTab("write");
    setEditDrawerOpen(false);
    setDeleteModalOpen(false);
    setAllocDrawerOpen(false);
    setEditingAllocation(null);
    setPrefilledAddress(undefined);
    setPrefilledInDhcp(undefined);
    resetNextIP();
    resetSaveNotes();
    resetDelete();
  }, [subnetId, resetDelete, resetNextIP, resetSaveNotes]);

  if (detailQuery.isLoading) {
    return (
      <div aria-label="Loading subnet details" className="space-y-4">
        <div className="h-6 w-48 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-40 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (detailQuery.isError || !detailQuery.data) {
    return (
      <section className="max-w-xl space-y-3 border-l-2 border-status-err bg-surface p-6">
        <StatusIndicator tone="err" label="Subnet unavailable" className="font-medium" />
        <p className="text-[13px] text-ink-muted">
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "The requested subnet could not be loaded."}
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

  const subnet = detailQuery.data;
  const assignedTags = subnet.tags ?? [];

  const startEditingNotes = () => {
    setNotesDraft(subnet.notes ?? "");
    setNotesTab("write");
    setEditingNotes(true);
  };

  return (
    <div className="space-y-8">
      <nav
        aria-label="Subnet breadcrumb"
        className="flex flex-wrap items-center gap-1.5 text-[12px]"
      >
        <Link
          to="/networks"
          className="text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          Networks & IPAM
        </Link>
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <span className="font-medium text-ink">{subnet.name}</span>
      </nav>

      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-2xl font-semibold tracking-tight text-ink">{subnet.name}</h2>
            <span className="bg-surface px-2 py-0.5 font-mono text-[13px] text-ink">
              {subnet.cidr}
            </span>
            {subnet.vlan_id !== undefined && (
              <span className="bg-elevated px-2 py-0.5 font-mono text-[12px] tabular-nums text-ink-muted">
                VLAN {subnet.vlan_id}
              </span>
            )}
            <span className="bg-surface px-1.5 py-0.5 font-mono text-[11px] uppercase text-ink-subtle">
              IPv{subnet.ip_version}
            </span>
          </div>
          {subnet.description && <p className="text-[13px] text-ink-muted">{subnet.description}</p>}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant={editingNotes ? "secondary" : "primary"}
            size="sm"
            disabled={nextIPMutation.isPending}
            onClick={() => nextIPMutation.mutate()}
          >
            <Sparkles size={16} strokeWidth={1.5} />
            <span>{nextIPMutation.isPending ? "Finding..." : "Next Available IP"}</span>
          </Button>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              setEditingAllocation(null);
              setPrefilledAddress(undefined);
              setPrefilledInDhcp(undefined);
              setAllocDrawerOpen(true);
            }}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>Allocate IP</span>
          </Button>
          <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
            <Pencil size={16} strokeWidth={1.5} />
            <span>Edit Subnet</span>
          </Button>
          <Button variant="destructive" size="sm" onClick={() => setDeleteModalOpen(true)}>
            <Trash2 size={16} strokeWidth={1.5} />
            <span>Delete</span>
          </Button>
        </div>
      </section>

      {nextIPMutation.error instanceof Error && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {nextIPMutation.error.message}
        </div>
      )}

      <section className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-4">
        <div className="space-y-2 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Utilization
          </div>
          <UtilizationBar utilization={subnet.utilization} />
          <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
            {formatCapacityCount(subnet.utilization.available_count)} available
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Gateway
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {subnet.gateway || <span className="font-sans text-[13px] text-ink-muted">None</span>}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            DHCP Pool
          </div>
          {subnet.dhcp_start && subnet.dhcp_end ? (
            <div className="space-y-1">
              <div className="font-mono text-[13px] tabular-nums text-ink">
                {subnet.dhcp_start} – {subnet.dhcp_end}
              </div>
              {subnet.utilization.dhcp_pool_size && (
                <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                  {subnet.utilization.dhcp_allocated_count} /{" "}
                  {formatCapacityCount(subnet.utilization.dhcp_pool_size)} allocated in pool
                </div>
              )}
              {subnet.count_dhcp_pool && (
                <div className="pt-0.5">
                  <span className="inline-block bg-elevated px-1.5 py-0.5 text-[11px] font-medium text-ink-muted">
                    Counted in utilization
                  </span>
                </div>
              )}
            </div>
          ) : (
            <div className="text-[13px] text-ink-muted">No DHCP pool configured</div>
          )}
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            VLAN Scope
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {subnet.vlan_id !== undefined ? (
              `VLAN ${subnet.vlan_id}`
            ) : (
              <span className="font-sans text-[13px] text-ink-muted">Untagged / Default</span>
            )}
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

      <section className="space-y-3">
        <div className="flex items-center justify-between gap-4">
          <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
            IP Allocations ({subnet.utilization.allocated_count})
          </h3>
        </div>
        <IPAllocationsTable
          fixedSubnetId={subnet.id}
          initialSearch={initialSearch}
          onEdit={(alloc) => {
            setEditingAllocation(alloc);
            setPrefilledAddress(undefined);
            setPrefilledInDhcp(undefined);
            setAllocDrawerOpen(true);
          }}
        />
      </section>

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
        ) : subnet.notes.trim() ? (
          <div className="bg-surface p-6">
            <MarkdownView content={subnet.notes} />
          </div>
        ) : (
          <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
            No Markdown notes recorded for {subnet.name} yet.
          </p>
        )}
      </section>

      <EntityChecksPauseSection
        entityType="subnet"
        entityId={subnet.id}
        entityLabel={subnet.name || subnet.cidr}
      />

      <EntityWikiSection
        entityType="subnet"
        entityId={subnet.id}
        entityLabel={subnet.name || subnet.cidr}
      />

      <SubnetFormDrawer
        open={editDrawerOpen}
        subnet={subnet}
        tags={tagsQuery.data ?? []}
        onClose={() => setEditDrawerOpen(false)}
      />

      <IPAllocationFormDrawer
        open={allocDrawerOpen}
        allocation={editingAllocation}
        fixedSubnet={subnet}
        initialAddress={prefilledAddress}
        initialInDhcpRange={prefilledInDhcp}
        treeRoots={treeQuery.data ?? []}
        onClose={() => {
          setAllocDrawerOpen(false);
          setEditingAllocation(null);
          setPrefilledAddress(undefined);
          setPrefilledInDhcp(undefined);
        }}
      />

      <EntityDeleteModal
        open={deleteModalOpen}
        entityType="subnet"
        entityId={subnet.id}
        title="Delete Subnet"
        description={`Delete "${subnet.name}" (${subnet.cidr})? All IP allocations belonging to this subnet will also be removed.`}
        confirmLabel="Delete Subnet"
        pending={deleteMutation.isPending}
        error={deleteMutation.error}
        onConfirm={() => deleteMutation.mutate()}
        onClose={() => setDeleteModalOpen(false)}
      />
    </div>
  );
}
