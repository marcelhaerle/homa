import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { TagChip } from "@/components/ui/tag-chip";
import { type InventoryTag, createTag, deleteTag, updateTag } from "@/lib/api/client";
import { TAG_COLOR_PRESETS } from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Check, Pencil, Plus, Trash2, X } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";

interface TagsDrawerProps {
  open: boolean;
  tags: InventoryTag[];
  onClose: () => void;
}

export function TagsDrawer({ open, tags, onClose }: TagsDrawerProps) {
  const queryClient = useQueryClient();
  const nameId = useId();
  const colorId = useId();

  const [name, setName] = useState("");
  const [color, setColor] = useState<string>(TAG_COLOR_PRESETS[0]);
  const [formError, setFormError] = useState<string | null>(null);

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState("");
  const [editColor, setEditColor] = useState("");

  const invalidateInventory = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["inventory", "tags"] }),
      queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] }),
    ]);
  };

  const createMutation = useMutation({
    mutationFn: createTag,
    onSuccess: async () => {
      setName("");
      setColor(TAG_COLOR_PRESETS[0]);
      setFormError(null);
      await invalidateInventory();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: { name: string; color: string } }) =>
      updateTag(id, payload),
    onSuccess: async () => {
      setEditingId(null);
      await invalidateInventory();
    },
  });

  const deleteMutation = useMutation({
    mutationFn: deleteTag,
    onSuccess: invalidateInventory,
  });

  const resetCreate = createMutation.reset;
  const resetUpdate = updateMutation.reset;
  const resetDelete = deleteMutation.reset;

  useEffect(() => {
    if (!open) {
      return;
    }
    setFormError(null);
    setEditingId(null);
    resetCreate();
    resetUpdate();
    resetDelete();
  }, [open, resetCreate, resetUpdate, resetDelete]);

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    if (!name.trim()) {
      setFormError("Tag name is required.");
      return;
    }
    createMutation.mutate({ name: name.trim(), color: color.trim() });
  };

  const startEdit = (tag: InventoryTag) => {
    setEditingId(tag.id);
    setEditName(tag.name);
    setEditColor(tag.color);
  };

  const errorMessage =
    formError ??
    (createMutation.error instanceof Error
      ? createMutation.error.message
      : updateMutation.error instanceof Error
        ? updateMutation.error.message
        : deleteMutation.error instanceof Error
          ? deleteMutation.error.message
          : null);

  return (
    <Drawer
      open={open}
      title="Shared Tags"
      description="Create and color shared tags used to classify and filter inventory entities."
      onClose={onClose}
    >
      <div className="space-y-8">
        <form onSubmit={handleCreate} className="space-y-4 bg-surface p-4" noValidate>
          <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
            New Tag
          </h3>

          {errorMessage && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-canvas px-3 py-2 text-[13px] text-ink"
            >
              {errorMessage}
            </div>
          )}

          <div className="space-y-1.5">
            <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
              Tag name
            </label>
            <Input
              id={nameId}
              type="text"
              placeholder="e.g. prod, storage, dmz"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </div>

          <div className="space-y-2">
            <label htmlFor={colorId} className="block text-[12px] font-medium text-ink-muted">
              Hex color
            </label>
            <div className="flex flex-wrap items-center gap-2">
              {TAG_COLOR_PRESETS.map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => setColor(preset)}
                  aria-label={`Select color ${preset}`}
                  className={cn(
                    "h-6 w-6 cursor-pointer border transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                    color.toLowerCase() === preset ? "border-ink" : "border-transparent",
                  )}
                  style={{ backgroundColor: preset }}
                />
              ))}
              <Input
                id={colorId}
                type="text"
                value={color}
                onChange={(e) => setColor(e.target.value)}
                className="w-28 font-mono text-[12px]"
              />
            </div>
          </div>

          <Button type="submit" variant="primary" size="sm" disabled={createMutation.isPending}>
            <Plus size={16} strokeWidth={1.5} />
            <span>{createMutation.isPending ? "Creating..." : "Create Tag"}</span>
          </Button>
        </form>

        <div className="space-y-3">
          <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
            Existing Tags ({tags.length})
          </h3>

          {tags.length === 0 ? (
            <p className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
              No shared tags created yet.
            </p>
          ) : (
            <ul className="border-t border-hairline">
              {tags.map((tag) => {
                const isEditing = editingId === tag.id;
                return (
                  <li
                    key={tag.id}
                    className="flex items-center justify-between gap-3 border-b border-hairline py-2.5"
                  >
                    {isEditing ? (
                      <div className="flex flex-1 items-center gap-2">
                        <Input
                          aria-label="Edit tag name"
                          value={editName}
                          onChange={(e) => setEditName(e.target.value)}
                          className="h-8 flex-1"
                        />
                        <Input
                          aria-label="Edit tag color"
                          value={editColor}
                          onChange={(e) => setEditColor(e.target.value)}
                          className="h-8 w-24 font-mono text-[12px]"
                        />
                        <Button
                          variant="secondary"
                          size="icon"
                          aria-label="Save tag changes"
                          disabled={updateMutation.isPending}
                          onClick={() =>
                            updateMutation.mutate({
                              id: tag.id,
                              payload: { name: editName.trim(), color: editColor.trim() },
                            })
                          }
                        >
                          <Check size={16} strokeWidth={1.5} />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label="Cancel tag edit"
                          onClick={() => setEditingId(null)}
                        >
                          <X size={16} strokeWidth={1.5} />
                        </Button>
                      </div>
                    ) : (
                      <>
                        <div className="flex items-center gap-3">
                          <TagChip tag={tag} />
                          {tag.slug !== tag.name && (
                            <span className="font-mono text-[11px] text-ink-subtle">
                              {tag.slug}
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={`Edit tag ${tag.name}`}
                            onClick={() => startEdit(tag)}
                          >
                            <Pencil size={16} strokeWidth={1.5} />
                          </Button>
                          <Button
                            variant="destructive"
                            size="icon"
                            aria-label={`Delete tag ${tag.name}`}
                            disabled={deleteMutation.isPending}
                            onClick={() => deleteMutation.mutate(tag.id)}
                          >
                            <Trash2 size={16} strokeWidth={1.5} />
                          </Button>
                        </div>
                      </>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>
    </Drawer>
  );
}
