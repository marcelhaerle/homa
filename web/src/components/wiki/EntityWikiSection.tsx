import { Button } from "@/components/ui/button";
import { useEntityBacklinks } from "@/components/wiki/useEntityBacklinks";
import { cn } from "@/lib/utils";
import { buildNewWikiPageUrl } from "@/lib/wiki";
import { type MentionEntityType, mentionTypeLabel } from "@/lib/wiki-mentions";
import { Link } from "@tanstack/react-router";
import { BookOpen, FilePlus } from "lucide-react";
import { useId } from "react";

export interface EntityWikiSectionProps {
  entityType: MentionEntityType;
  entityId: string;
  entityLabel: string;
  suggestedTitle?: string;
  variant?: "section" | "drawer";
}

export function EntityWikiSection({
  entityType,
  entityId,
  entityLabel,
  suggestedTitle,
  variant = "section",
}: EntityWikiSectionProps) {
  const headingId = useId();
  const backlinksQuery = useEntityBacklinks(entityType, entityId);

  const backlinks = backlinksQuery.data ?? [];
  const newPageUrl = buildNewWikiPageUrl({
    mentionType: entityType,
    mentionId: entityId,
    mentionLabel: entityLabel,
    title: suggestedTitle ?? entityLabel,
  });
  const typeDisplay = mentionTypeLabel(entityType).toLowerCase();

  return (
    <section
      aria-labelledby={headingId}
      className={cn("space-y-3", variant === "drawer" && "mt-6 border-t border-hairline pt-5")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <BookOpen size={16} strokeWidth={1.5} className="text-ink-subtle" aria-hidden="true" />
          <h2
            id={headingId}
            className={cn(
              variant === "drawer"
                ? "text-[12px] font-medium uppercase tracking-wider text-ink-subtle"
                : "text-[14px] font-medium text-ink",
            )}
          >
            Wiki{backlinks.length > 0 ? ` (${backlinks.length})` : ""}
          </h2>
        </div>

        <Link to={newPageUrl}>
          <Button variant="secondary" size="sm" className="gap-1.5">
            <FilePlus size={16} strokeWidth={1.5} aria-hidden="true" />
            New page about this
          </Button>
        </Link>
      </div>

      {backlinksQuery.isLoading ? (
        <div className="space-y-2">
          <div className="h-9 w-full animate-pulse bg-surface" />
        </div>
      ) : backlinksQuery.isError ? (
        <p className="bg-surface px-4 py-3 text-[13px] text-ink-muted">
          Could not load wiki backlinks.
        </p>
      ) : backlinks.length === 0 ? (
        <p
          className={cn(
            "bg-surface text-[13px] text-ink-muted",
            variant === "drawer" ? "px-3.5 py-3" : "px-4 py-5",
          )}
        >
          No wiki pages mention this {typeDisplay} yet.
        </p>
      ) : (
        <ul className="divide-y divide-hairline bg-surface">
          {backlinks.map((bl) => (
            <li key={bl.id}>
              <Link
                to={`/wiki/${bl.path}`}
                className="flex items-center justify-between gap-4 px-3.5 py-2.5 transition-colors duration-100 hover:bg-elevated"
              >
                <span className="truncate text-[13px] font-medium text-ink">{bl.title}</span>
                <span className="shrink-0 font-mono text-[11px] text-ink-subtle">/{bl.path}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
