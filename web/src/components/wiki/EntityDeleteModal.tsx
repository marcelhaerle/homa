import { Button } from "@/components/ui/button";
import { Modal } from "@/components/ui/modal";
import { useEntityBacklinks } from "@/components/wiki/useEntityBacklinks";
import type { MentionEntityType } from "@/lib/wiki-mentions";
import { Link } from "@tanstack/react-router";
import { AlertTriangle } from "lucide-react";

export interface EntityDeleteModalProps {
  open: boolean;
  entityType: MentionEntityType;
  entityId: string | null | undefined;
  title: string;
  description?: string;
  confirmLabel: string;
  pending: boolean;
  error?: unknown;
  onConfirm: () => void;
  onClose: () => void;
}

export function EntityDeleteModal({
  open,
  entityType,
  entityId,
  title,
  description,
  confirmLabel,
  pending,
  error,
  onConfirm,
  onClose,
}: EntityDeleteModalProps) {
  const backlinksQuery = useEntityBacklinks(entityType, entityId, open);
  const backlinks = backlinksQuery.data ?? [];

  return (
    <Modal open={open} title={title} description={description} onClose={onClose}>
      <div className="space-y-4">
        {backlinks.length > 0 && (
          <output className="block space-y-2 border-l-2 border-status-warn bg-surface px-3.5 py-2.5 text-[13px] text-ink">
            <div className="flex items-center gap-2 font-medium text-ink">
              <AlertTriangle
                size={16}
                strokeWidth={1.5}
                className="shrink-0 text-status-warn"
                aria-hidden="true"
              />
              <span>
                Mentioned on {backlinks.length} {backlinks.length === 1 ? "page" : "pages"}
              </span>
            </div>
            <p className="text-[12px] text-ink-muted">
              Deleting will still proceed; mentions on these pages will remain visible as deleted.
            </p>
            <ul className="max-h-40 divide-y divide-hairline overflow-y-auto bg-canvas">
              {backlinks.map((bl) => (
                <li key={bl.id}>
                  <Link
                    to={`/wiki/${bl.path}`}
                    onClick={onClose}
                    className="flex items-center justify-between gap-3 px-2.5 py-1.5 text-[12px] transition-colors duration-100 hover:bg-elevated"
                  >
                    <span className="truncate font-medium text-ink hover:text-accent">
                      {bl.title}
                    </span>
                    <span className="shrink-0 font-mono text-[11px] text-ink-subtle">
                      /{bl.path}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </output>
        )}

        {error instanceof Error && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
          >
            {error.message}
          </div>
        )}

        <div className="flex justify-end gap-3">
          <Button variant="secondary" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            disabled={pending}
            onClick={onConfirm}
            className="bg-status-err text-white hover:bg-status-err/90"
          >
            {pending ? "Deleting..." : confirmLabel}
          </Button>
        </div>
      </div>
    </Modal>
  );
}
