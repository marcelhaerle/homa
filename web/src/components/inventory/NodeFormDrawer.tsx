import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InventoryNode,
  type InventoryNodeTreeItem,
  type InventoryTag,
  createNode,
  updateNode,
} from "@/lib/api/client";
import {
  NODE_STATUS_OPTIONS,
  NODE_TYPE_OPTIONS,
  type NodeStatusValue,
  type NodeTypeValue,
  flattenNodeTree,
} from "@/lib/inventory";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

interface NodeFormDrawerProps {
  open: boolean;
  node?: InventoryNode | null;
  defaultParentId?: string;
  treeRoots: InventoryNodeTreeItem[];
  tags: InventoryTag[];
  onClose: () => void;
}

export function NodeFormDrawer({
  open,
  node,
  defaultParentId,
  treeRoots,
  tags,
  onClose,
}: NodeFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(node);

  const nameId = useId();
  const typeId = useId();
  const statusId = useId();
  const parentIdField = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [nodeType, setNodeType] = useState<NodeTypeValue>("bare_metal");
  const [status, setStatus] = useState<NodeStatusValue>("active");
  const [parentNodeId, setParentNodeId] = useState("");
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const invalidateNodes = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
  };

  const createMutation = useMutation({
    mutationFn: createNode,
    onSuccess: async () => {
      await invalidateNodes();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: Parameters<typeof updateNode>[1] }) =>
      updateNode(id, payload),
    onSuccess: async () => {
      await invalidateNodes();
      onClose();
    },
  });

  const resetCreate = createMutation.reset;
  const resetUpdate = updateMutation.reset;

  useEffect(() => {
    if (!open) {
      return;
    }
    setValidationError(null);
    resetCreate();
    resetUpdate();
    if (node) {
      setName(node.name);
      setNodeType(node.node_type as NodeTypeValue);
      setStatus(node.status as NodeStatusValue);
      setParentNodeId(node.parent_node_id ?? "");
      setSelectedTagIds((node.tags ?? []).map((t) => t.id));
      setNotes(node.notes ?? "");
    } else {
      setName("");
      setNodeType("bare_metal");
      setStatus("active");
      setParentNodeId(defaultParentId ?? "");
      setSelectedTagIds([]);
      setNotes("");
    }
  }, [defaultParentId, node, open, resetCreate, resetUpdate]);

  const parentOptions = useMemo(() => flattenNodeTree(treeRoots, node?.id), [node?.id, treeRoots]);

  const toggleTag = (tagId: string) => {
    setSelectedTagIds((prev) =>
      prev.includes(tagId) ? prev.filter((id) => id !== tagId) : [...prev, tagId],
    );
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setValidationError("Node name is required.");
      return;
    }

    if (isEdit && node) {
      updateMutation.mutate({
        id: node.id,
        payload: {
          name: trimmedName,
          node_type: nodeType,
          status,
          parent_node_id: parentNodeId,
          tag_ids: selectedTagIds,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      node_type: nodeType,
      status,
      ...(parentNodeId ? { parent_node_id: parentNodeId } : {}),
      tag_ids: selectedTagIds,
      notes,
    });
  };

  const pending = createMutation.isPending || updateMutation.isPending;
  const activeError =
    validationError ??
    (createMutation.error instanceof Error
      ? createMutation.error.message
      : updateMutation.error instanceof Error
        ? updateMutation.error.message
        : null);

  return (
    <Drawer
      open={open}
      title={isEdit ? `Edit ${node?.name ?? "Node"}` : "New Node"}
      description={
        isEdit
          ? "Update hierarchy placement, operational status, tags, or Markdown documentation."
          : "Add a bare-metal host, VM, LXC container, network device, or appliance to inventory."
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5" noValidate>
        {activeError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
          >
            {activeError}
          </div>
        )}

        <div className="space-y-1.5">
          <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
            Node name
          </label>
          <Input
            id={nameId}
            type="text"
            placeholder="e.g. pve-01, k3s-worker-1"
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
          />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={typeId} className="block text-[12px] font-medium text-ink-muted">
              Type
            </label>
            <Select
              id={typeId}
              value={nodeType}
              onChange={(e) => setNodeType(e.target.value as NodeTypeValue)}
              className="w-full"
            >
              {NODE_TYPE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>

          <div className="space-y-1.5">
            <label htmlFor={statusId} className="block text-[12px] font-medium text-ink-muted">
              Status
            </label>
            <Select
              id={statusId}
              value={status}
              onChange={(e) => setStatus(e.target.value as NodeStatusValue)}
              className="w-full"
            >
              {NODE_STATUS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={parentIdField} className="block text-[12px] font-medium text-ink-muted">
            Parent node
          </label>
          <Select
            id={parentIdField}
            value={parentNodeId}
            onChange={(e) => setParentNodeId(e.target.value)}
            className="w-full"
          >
            <option value="">None (top-level)</option>
            {parentOptions.map((opt) => (
              <option key={opt.id} value={opt.id}>
                {"  ".repeat(opt.depth)}
                {opt.name}
              </option>
            ))}
          </Select>
        </div>

        <fieldset className="space-y-2">
          <legend className="text-[12px] font-medium text-ink-muted">Tags</legend>
          {tags.length === 0 ? (
            <p className="bg-surface px-3 py-2.5 text-[12px] text-ink-subtle">
              No shared tags yet. Create tags via Manage Tags.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              {tags.map((tag) => {
                const checkboxId = `${nameId}-tag-${tag.id}`;
                const checked = selectedTagIds.includes(tag.id);
                return (
                  <div
                    key={tag.id}
                    className="flex items-center gap-2.5 bg-surface px-2.5 py-2 transition-colors duration-150 hover:bg-canvas"
                  >
                    <Checkbox
                      id={checkboxId}
                      checked={checked}
                      onChange={() => toggleTag(tag.id)}
                    />
                    <span
                      aria-hidden="true"
                      className="inline-block h-1.5 w-1.5 shrink-0"
                      style={{ backgroundColor: tag.color }}
                    />
                    <label
                      htmlFor={checkboxId}
                      className="cursor-pointer truncate text-[12px] text-ink"
                    >
                      {tag.name}
                    </label>
                  </div>
                );
              })}
            </div>
          )}
        </fieldset>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Markdown notes
          </label>
          <textarea
            id={notesId}
            rows={6}
            placeholder="Hardware specs, runbook notes, maintenance windows..."
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle transition-colors duration-150 focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          />
        </div>

        <div className="flex items-center justify-end gap-3 pt-2">
          <Button variant="ghost" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" size="sm" disabled={pending}>
            {pending ? "Saving..." : isEdit ? "Save Changes" : "Create Node"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
