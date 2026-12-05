import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { ParentPagePicker } from "@/components/wiki/ParentPagePicker";
import { WikiMarkdownEditor } from "@/components/wiki/WikiMarkdownEditor";
import type { WikiPageTreeItem } from "@/lib/api/client";
import { findWikiNodeById, slugifyWikiTitle } from "@/lib/wiki";
import { useBlocker } from "@tanstack/react-router";
import { type FormEvent, useId, useRef, useState } from "react";

export interface WikiPageFormValues {
  title: string;
  slug: string;
  body: string;
  parentPageId: string;
}

interface WikiPageFormProps {
  mode: "create" | "edit";
  initialValues: WikiPageFormValues;
  tree: WikiPageTreeItem[];
  editingPageId?: string;
  submitting: boolean;
  errorMessage: string | null;
  onSubmit: (values: WikiPageFormValues) => void;
  onCancel: () => void;
}

export function WikiPageForm({
  mode,
  initialValues,
  tree,
  editingPageId,
  submitting,
  errorMessage,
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

  const titleId = useId();
  const slugId = useId();

  const isDirty =
    title !== initialValues.title ||
    slug !== initialValues.slug ||
    body !== initialValues.body ||
    parentPageId !== initialValues.parentPageId;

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

        <WikiMarkdownEditor value={body} onChange={setBody} />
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
