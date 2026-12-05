import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { ParentPagePicker } from "@/components/wiki/ParentPagePicker";
import { WikiMarkdownEditor } from "@/components/wiki/WikiMarkdownEditor";
import type {
  InventoryTag,
  WikiPage,
  WikiPageTreeItem,
  WikiResolvedMention,
} from "@/lib/api/client";
import { formatUTCTimestamp } from "@/lib/inventory";
import { findWikiNodeById, slugifyWikiTitle } from "@/lib/wiki";
import { useBlocker } from "@tanstack/react-router";
import { AlertTriangle } from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";

export interface WikiPageFormValues {
  title: string;
  slug: string;
  body: string;
  parentPageId: string;
  tagIds: string[];
}

export interface WikiPageEditConflict {
  page: WikiPage;
  onReload: () => void;
  onOverwrite: (values: WikiPageFormValues) => void;
}

interface WikiPageFormProps {
  mode: "create" | "edit";
  initialValues: WikiPageFormValues;
  initialMentions?: WikiResolvedMention[];
  availableTags?: InventoryTag[];
  tree: WikiPageTreeItem[];
  editingPageId?: string;
  submitting: boolean;
  errorMessage: string | null;
  conflict?: WikiPageEditConflict | null;
  onSubmit: (values: WikiPageFormValues) => void;
  onCancel: () => void;
}

function sameTagSet(a: string[], b: string[]): boolean {
  if (a.length !== b.length) {
    return false;
  }
  const setA = new Set(a);
  return b.every((id) => setA.has(id));
}

export function WikiPageForm({
  mode,
  initialValues,
  initialMentions,
  availableTags = [],
  tree,
  editingPageId,
  submitting,
  errorMessage,
  conflict,
  onSubmit,
  onCancel,
}: WikiPageFormProps) {
  const [title, setTitle] = useState(initialValues.title);
  const [slug, setSlug] = useState(initialValues.slug);
  const [slugTouched, setSlugTouched] = useState(
    mode === "edit" || initialValues.slug.trim() !== "",
  );
  const [body, setBody] = useState(initialValues.body);
  const [parentPageId, setParentPageId] = useState(initialValues.parentPageId);
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>(initialValues.tagIds);

  const titleId = useId();
  const slugId = useId();

  const toggleTag = (tagId: string) => {
    setSelectedTagIds((prev) =>
      prev.includes(tagId) ? prev.filter((id) => id !== tagId) : [...prev, tagId],
    );
  };

  const isDirty =
    title !== initialValues.title ||
    slug !== initialValues.slug ||
    body !== initialValues.body ||
    parentPageId !== initialValues.parentPageId ||
    !sameTagSet(selectedTagIds, initialValues.tagIds);

  const isDirtyRef = useRef(isDirty);
  isDirtyRef.current = isDirty;

  const blocker = useBlocker({
    shouldBlockFn: () => isDirtyRef.current,
    enableBeforeUnload: () => isDirtyRef.current,
    withResolver: true,
  });

  const parentNode = parentPageId ? findWikiNodeById(tree, parentPageId) : null;
  const effectiveSlug = slug.trim() || slugifyWikiTitle(title);
  const previewPath = parentNode
    ? `/wiki/${parentNode.path}/${effectiveSlug || "..."}`
    : `/wiki/${effectiveSlug || "..."}`;

  const handleTitleChange = (nextTitle: string) => {
    setTitle(nextTitle);
    if (!slugTouched) {
      setSlug(slugifyWikiTitle(nextTitle));
    }
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    onSubmit({
      title: title.trim(),
      slug: slug.trim(),
      body,
      parentPageId,
      tagIds: selectedTagIds,
    });
  };

  return (
    <>
      <form onSubmit={handleSubmit} className="space-y-6">
        <div className="flex items-center justify-between gap-4 border-b border-hairline pb-4">
          <div className="space-y-1">
            <h1 className="text-lg font-semibold tracking-tight text-ink">
              {mode === "create" ? "New Wiki Page" : "Edit Wiki Page"}
            </h1>
            <p className="font-mono text-[12px] text-ink-subtle">{previewPath}</p>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="secondary" size="sm" onClick={onCancel}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" size="sm" disabled={submitting}>
              {submitting
                ? mode === "create"
                  ? "Creating..."
                  : "Saving..."
                : mode === "create"
                  ? "Create Page"
                  : "Save Changes"}
            </Button>
          </div>
        </div>

        {conflict && (
          <div
            role="alert"
            className="space-y-3 border-l-2 border-status-warn bg-surface px-4 py-3"
          >
            <div className="flex items-start gap-2.5">
              <AlertTriangle
                size={16}
                strokeWidth={1.5}
                className="mt-0.5 shrink-0 text-status-warn"
                aria-hidden="true"
              />
              <div className="min-w-0 space-y-1 text-[13px]">
                <p className="font-medium text-ink">This page changed since you opened it</p>
                <p className="text-ink-muted tabular-nums">
                  Last edited by{" "}
                  <span className="font-medium text-ink">
                    {conflict.page.last_edited_by?.display_name ||
                      conflict.page.last_edited_by?.email ||
                      "another user"}
                  </span>{" "}
                  on <span>{formatUTCTimestamp(conflict.page.updated_at)}</span>. Your unsaved edits
                  are still in the editor below.
                </p>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2 pl-6">
              <Button
                type="button"
                variant="secondary"
                size="sm"
                disabled={submitting}
                className="bg-elevated"
                onClick={conflict.onReload}
              >
                Reload
              </Button>
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={submitting}
                className="bg-elevated"
                onClick={() =>
                  conflict.onOverwrite({
                    title: title.trim(),
                    slug: slug.trim(),
                    body,
                    parentPageId,
                    tagIds: selectedTagIds,
                  })
                }
              >
                {submitting ? "Overwriting..." : "Overwrite"}
              </Button>
            </div>
          </div>
        )}

        {errorMessage && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
          >
            {errorMessage}
          </div>
        )}

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={titleId} className="block text-[12px] font-medium text-ink">
              Title
            </label>
            <Input
              id={titleId}
              required
              value={title}
              onChange={(event) => handleTitleChange(event.target.value)}
              placeholder="e.g. VLAN Architecture"
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={slugId} className="block text-[12px] font-medium text-ink">
              Slug
            </label>
            <Input
              id={slugId}
              value={slug}
              onChange={(event) => {
                setSlugTouched(true);
                setSlug(event.target.value);
              }}
              placeholder="vlan-architecture"
              className="font-mono"
            />
          </div>
        </div>

        <ParentPagePicker
          tree={tree}
          value={parentPageId}
          excludeSubtreeOfId={editingPageId}
          onChange={setParentPageId}
        />

        <fieldset className="space-y-2">
          <legend className="text-[12px] font-medium text-ink">Tags</legend>
          {availableTags.length === 0 ? (
            <p className="bg-surface px-3 py-2.5 text-[12px] text-ink-subtle">
              No shared tags yet. Create tags from the Nodes page via Manage Tags.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2 md:grid-cols-3">
              {availableTags.map((tag) => {
                const checkboxId = `${titleId}-tag-${tag.id}`;
                const checked = selectedTagIds.includes(tag.id);
                return (
                  <div
                    key={tag.id}
                    className="flex items-center gap-2.5 bg-surface px-2.5 py-2 transition-colors duration-150 hover:bg-elevated"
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

        <WikiMarkdownEditor value={body} onChange={setBody} mentions={initialMentions} />
      </form>

      <Modal
        open={blocker.status === "blocked"}
        title="Unsaved changes"
        description="You have unsaved changes on this page. Leaving now will discard them."
        onClose={() => blocker.reset?.()}
      >
        <div className="flex items-center justify-end gap-2 pt-2">
          <Button type="button" variant="secondary" size="sm" onClick={() => blocker.reset?.()}>
            Stay
          </Button>
          <Button type="button" variant="destructive" size="sm" onClick={() => blocker.proceed?.()}>
            Leave without saving
          </Button>
        </div>
      </Modal>
    </>
  );
}
