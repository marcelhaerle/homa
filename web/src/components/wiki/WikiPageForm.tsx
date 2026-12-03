import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ParentPagePicker } from "@/components/wiki/ParentPagePicker";
import type { WikiPageTreeItem } from "@/lib/api/client";
import { findWikiNodeById, slugifyWikiTitle } from "@/lib/wiki";
import { type FormEvent, useId, useState } from "react";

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
  const bodyId = useId();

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
    <form onSubmit={handleSubmit} className="max-w-3xl space-y-6">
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

      <div className="space-y-1.5">
        <label htmlFor={bodyId} className="block text-[12px] font-medium text-ink">
          Markdown Content
        </label>
        <textarea
          id={bodyId}
          rows={18}
          value={body}
          onChange={(event) => setBody(event.target.value)}
          placeholder="Write documentation in Markdown..."
          className="w-full border border-hairline bg-surface p-3 font-mono text-[13px] leading-relaxed text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-2 focus:outline-offset-2 focus:outline-accent"
        />
      </div>
    </form>
  );
}
