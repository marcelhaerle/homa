import { NodeFormDrawer } from "@/components/inventory/NodeFormDrawer";
import { Button } from "@/components/ui/button";
import { MarkdownView } from "@/components/ui/markdown";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import { deleteNode, getNodeDetail, getNodesTree, listTags, updateNode } from "@/lib/api/client";
import { formatNodeType, formatUTCTimestamp, resolveNodeStatus } from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { ChevronRight, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

export function NodeDetailPage() {
  const { nodeId } = useParams({ strict: false }) as { nodeId: string };
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const [editDrawerOpen, setEditDrawerOpen] = useState(false);
  const [addChildDrawerOpen, setAddChildDrawerOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);

  const [editingNotes, setEditingNotes] = useState(false);
  const [notesDraft, setNotesDraft] = useState("");
  const [notesTab, setNotesTab] = useState<"write" | "preview">("write");

  const detailQuery = useQuery({
    queryKey: ["inventory", "nodes", "detail", nodeId],
    queryFn: () => getNodeDetail(nodeId),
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

  const saveNotesMutation = useMutation({
    mutationFn: (notes: string) => updateNode(nodeId, { notes }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "nodes", "detail", nodeId], updated);
      setEditingNotes(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const removeTagMutation = useMutation({
    mutationFn: (tagIds: string[]) => updateNode(nodeId, { tag_ids: tagIds }),
    onSuccess: async (updated) => {
      queryClient.setQueryData(["inventory", "nodes", "detail", nodeId], updated);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteNode(nodeId),
    onSuccess: async () => {
      setDeleteModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
      await navigate({ to: "/nodes" });
    },
  });

  const resetSaveNotes = saveNotesMutation.reset;
  const resetDelete = deleteMutation.reset;

  useEffect(() => {
    void nodeId;
    setEditingNotes(false);
    setNotesDraft("");
    setNotesTab("write");
    setEditDrawerOpen(false);
    setAddChildDrawerOpen(false);
    setDeleteModalOpen(false);
    resetSaveNotes();
    resetDelete();
  }, [nodeId, resetSaveNotes, resetDelete]);

  if (detailQuery.isLoading) {
    return (
      <div aria-label="Loading node details" className="space-y-4">
        <div className="h-6 w-48 animate-pulse bg-surface" />
        <div className="h-24 w-full animate-pulse bg-surface" />
        <div className="h-40 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (detailQuery.isError || !detailQuery.data) {
    return (
      <section className="max-w-xl space-y-3 border-l-2 border-status-err bg-surface p-6">
        <StatusIndicator tone="err" label="Node unavailable" className="font-medium" />
        <p className="text-[13px] text-ink-muted">
          {detailQuery.error instanceof Error
            ? detailQuery.error.message
            : "The requested node could not be loaded."}
        </p>
        <div>
          <Link
            to="/nodes"
            className="text-[13px] font-medium text-accent underline underline-offset-2"
          >
            Back to Nodes
          </Link>
        </div>
      </section>
    );
  }

  const node = detailQuery.data;
  const status = resolveNodeStatus(node.status);
  const ancestors = node.ancestors ?? [];
  const children = node.children ?? [];
  const assignedTags = node.tags ?? [];

  const startEditingNotes = () => {
    setNotesDraft(node.notes ?? "");
    setNotesTab("write");
    setEditingNotes(true);
  };

  return (
    <div className="space-y-8">
      <nav aria-label="Node lineage" className="flex flex-wrap items-center gap-1.5 text-[12px]">
        <Link
          to="/nodes"
          className="text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          Nodes
        </Link>
        {ancestors.map((ancestor) => (
          <span key={ancestor.id} className="inline-flex items-center gap-1.5">
            <ChevronRight
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
              className="text-ink-subtle"
            />
            <Link
              to="/nodes/$nodeId"
              params={{ nodeId: ancestor.id }}
              className="text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              {ancestor.name}
            </Link>
          </span>
        ))}
        <ChevronRight size={16} strokeWidth={1.5} aria-hidden="true" className="text-ink-subtle" />
        <span className="font-medium text-ink">{node.name}</span>
      </nav>

      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-2xl font-semibold tracking-tight text-ink">{node.name}</h2>
            <StatusIndicator tone={status.tone} label={status.label} className="text-[13px]" />
          </div>
          <p className="font-mono text-[12px] text-ink-muted">{formatNodeType(node.node_type)}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" size="sm" onClick={() => setAddChildDrawerOpen(true)}>
            <Plus size={16} strokeWidth={1.5} />
            <span>Add Child</span>
          </Button>
          <Button variant="secondary" size="sm" onClick={() => setEditDrawerOpen(true)}>
            <Pencil size={16} strokeWidth={1.5} />
            <span>Edit Node</span>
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
            Parent Node
          </div>
          <div className="text-[14px] text-ink">
            {node.parent_node_id && node.parent_name ? (
              <Link
                to="/nodes/$nodeId"
                params={{ nodeId: node.parent_node_id }}
                className="font-medium text-accent hover:text-accent-hover"
              >
                {node.parent_name}
              </Link>
            ) : (
              <span className="text-ink-muted">Top-level</span>
            )}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Direct Children
          </div>
          <div className="font-mono text-[14px] tabular-nums text-ink">{children.length}</div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Created
          </div>
          <div className="font-mono text-[13px] tabular-nums text-ink-muted">
            {formatUTCTimestamp(node.created_at)}
          </div>
        </div>

        <div className="space-y-1.5 bg-surface px-4 py-4">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Last Updated
          </div>
          <div className="font-mono text-[13px] tabular-nums text-ink-muted">
            {formatUTCTimestamp(node.updated_at)}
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
          Child Nodes ({children.length})
        </h3>
        {children.length === 0 ? (
          <p className="bg-surface px-4 py-4 text-[13px] text-ink-muted">
            No child nodes attached to {node.name}.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead className="sticky top-0 z-10">
                <tr className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle">
                  <th className="h-9 px-3 font-medium">Name</th>
                  <th className="h-9 px-3 font-medium">Type</th>
                  <th className="h-9 px-3 font-medium">Status</th>
                </tr>
              </thead>
              <tbody>
                {children.map((child) => {
                  const childStatus = resolveNodeStatus(child.status);
                  return (
                    <tr
                      key={child.id}
                      className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface"
                    >
                      <td className="px-3">
                        <Link
                          to="/nodes/$nodeId"
                          params={{ nodeId: child.id }}
                          className="font-medium text-ink transition-colors duration-150 hover:text-accent"
                        >
                          {child.name}
                        </Link>
                      </td>
                      <td className="px-3 font-mono text-[12px] text-ink-muted">
                        {formatNodeType(child.node_type)}
                      </td>
                      <td className="px-3">
                        <StatusIndicator tone={childStatus.tone} label={childStatus.label} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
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
        ) : node.notes.trim() ? (
          <div className="bg-surface p-6">
            <MarkdownView content={node.notes} />
          </div>
        ) : (
          <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
            No Markdown notes recorded for {node.name} yet.
          </p>
        )}
      </section>

      <NodeFormDrawer
        open={editDrawerOpen}
        node={node}
        treeRoots={treeQuery.data ?? []}
        tags={tagsQuery.data ?? []}
        onClose={() => setEditDrawerOpen(false)}
      />

      <NodeFormDrawer
        open={addChildDrawerOpen}
        defaultParentId={node.id}
        treeRoots={treeQuery.data ?? []}
        tags={tagsQuery.data ?? []}
        onClose={() => setAddChildDrawerOpen(false)}
      />

      <Modal
        open={deleteModalOpen}
        title="Delete Node"
        description={`Delete "${node.name}" from inventory? Direct child nodes will remain in inventory as top-level nodes.`}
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
              {deleteMutation.isPending ? "Deleting..." : "Delete Node"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
