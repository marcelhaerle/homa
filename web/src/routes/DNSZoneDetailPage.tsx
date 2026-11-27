import { DNSRecordFormDrawer } from "@/components/dns/DNSRecordFormDrawer";
import { DNSRecordsTable } from "@/components/dns/DNSRecordsTable";
import { DNSZoneFormDrawer } from "@/components/dns/DNSZoneFormDrawer";
import { Button } from "@/components/ui/button";
import { MarkdownView } from "@/components/ui/markdown";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import {
  type InventoryDNSRecord,
  deleteDNSZone,
  getDNSZoneDetail,
  listTags,
  updateDNSZone,
} from "@/lib/api/client";
import { formatTTL } from "@/lib/dns";
import { formatUTCTimestamp } from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useRouterState } from "@tanstack/react-router";
import { ChevronRight, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

export function DNSZoneDetailPage() {
  const { zoneId } = useParams({ strict: false }) as { zoneId: string };
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const initialSearch = new URLSearchParams(searchStr).get("search") ?? "";
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);

  const [recordDrawerOpen, setRecordDrawerOpen] = useState(false);
  const [editingRecord, setEditingRecord] = useState<InventoryDNSRecord | null>(null);

  const [editingNotes, setEditingNotes] = useState(false);
  const [notesDraft, setNotesDraft] = useState("");
  const [notesTab, setNotesTab] = useState<"write" | "preview">("write");

  const detailQuery = useQuery({
    queryKey: ["inventory", "dns", "zones", "detail", zoneId],
    queryFn: () => getDNSZoneDetail(zoneId),
    retry: false,
  });

  const tagsQuery = useQuery({
    queryKey: ["inventory", "tags"],
    queryFn: listTags,
    retry: false,
  });

  const saveNotesMutation = useMutation({
    mutationFn: (notes: string) => updateDNSZone(zoneId, { notes }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "dns", "zones", "detail", zoneId], updated);
      setEditingNotes(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    },
  });

  const removeTagMutation = useMutation({
    mutationFn: (tagIds: string[]) => updateDNSZone(zoneId, { tag_ids: tagIds }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "dns", "zones", "detail", zoneId], updated);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteDNSZone(zoneId),
    onSuccess: async () => {
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
      await navigate({ to: "/dns" });
    },
  });

  const resetSaveNotes = saveNotesMutation.reset;
  const resetDelete = deleteMutation.reset;

  useEffect(() => {
    void zoneId;
    setEditingNotes(false);
    setNotesDraft("");
    setNotesTab("write");
    setEditDrawerOpen(false);
    setDeleteModalOpen(false);
    setRecordDrawerOpen(false);
    setEditingRecord(null);
    resetSaveNotes();
    resetDelete();
  }, [zoneId, resetDelete, resetSaveNotes]);

  if (detailQuery.isLoading) {
    return (
      <div aria-label="Loading DNS zone details" className="space-y-4">
        <div className="h-6 w-48 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-40 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (detailQuery.isError || !detailQuery.data) {
    return (
      <section className="max-w-xl space-y-3 border-l-2 border-status-err bg-surface p-6">
        <StatusIndicator tone="err" label="DNS zone unavailable" className="font-medium" />
        <p className="text-[13px] text-ink-muted">
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "The requested DNS zone could not be loaded."}
        </p>
        <div>
          <Link
            to="/dns"
            className="text-[13px] font-medium text-accent underline underline-offset-2"
          >
            Back to DNS Zones
          </Link>
        </div>
      </section>
    );
  }

  const zone = detailQuery.data;
  const assignedTags = zone.tags ?? [];

  const startEditingNotes = () => {
    setNotesDraft(zone.notes ?? "");
    setNotesTab("write");
    setEditingNotes(true);
  };

  return (
    <div className="space-y-8">
      <nav
        aria-label="DNS zone breadcrumb"
        className="flex flex-wrap items-center gap-1.5 text-[12px]"
      >
        <Link
          to="/dns"
          className="text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          DNS
        </Link>
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <span className="font-mono font-medium text-ink">{zone.name}</span>
      </nav>

      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="font-mono text-2xl font-semibold tracking-tight text-ink">
              {zone.name}
            </h2>
            {zone.impacted_record_count > 0 ? (
              <StatusIndicator
                tone="warn"
                label={`${zone.impacted_record_count} IP changed`}
                className="text-[13px]"
              />
            ) : (
              <StatusIndicator tone="ok" label="In Sync" className="text-[13px]" />
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="primary"
            size="sm"
            onClick={() => {
              setEditingRecord(null);
              setRecordDrawerOpen(true);
            }}
          >
            <Plus size={16} strokeWidth={1.5} />
            <span>Add Record</span>
          </Button>
          <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
            <Pencil size={16} strokeWidth={1.5} />
            <span>Edit Zone</span>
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
            Default TTL
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {formatTTL(zone.default_ttl)}{" "}
            <span className="text-[12px] text-ink-subtle">({zone.default_ttl}s)</span>
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Automation Target
          </div>
          <div className="font-mono text-[14px] text-ink">
            {zone.target_id || (
              <span className="font-sans text-[13px] text-ink-muted">Unassigned</span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Records
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">
            {zone.record_count}
            {zone.impacted_record_count > 0 && (
              <span className="ml-2 text-[12px] text-status-warn">
                ({zone.impacted_record_count} impacted)
              </span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Last Updated
          </div>
          <div className="font-mono text-[13px] tabular-nums text-ink-muted">
            {formatUTCTimestamp(zone.updated_at)}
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
        <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
          DNS Records ({zone.record_count})
        </h3>
        <DNSRecordsTable
          fixedZoneId={zone.id}
          initialSearch={initialSearch}
          onEdit={(rec) => {
            setEditingRecord(rec);
            setRecordDrawerOpen(true);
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
        ) : zone.notes.trim() ? (
          <div className="bg-surface p-6">
            <MarkdownView content={zone.notes} />
          </div>
        ) : (
          <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
            No Markdown notes recorded for {zone.name} yet.
          </p>
        )}
      </section>

      <DNSZoneFormDrawer
        open={editDrawerOpen}
        zone={zone}
        tags={tagsQuery.data ?? []}
        onClose={() => setEditDrawerOpen(false)}
      />

      <DNSRecordFormDrawer
        open={recordDrawerOpen}
        record={editingRecord}
        fixedZone={zone}
        onClose={() => {
          setRecordDrawerOpen(false);
          setEditingRecord(null);
        }}
      />

      <Modal
        open={deleteModalOpen}
        title="Delete DNS Zone"
        description={`Delete "${zone.name}" and all ${zone.record_count} DNS records inside it?`}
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
              {deleteMutation.isPending ? "Deleting..." : "Delete Zone"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
