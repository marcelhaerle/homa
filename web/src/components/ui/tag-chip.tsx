import type { InventoryTag } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { X } from "lucide-react";

interface TagChipProps {
  tag: Pick<InventoryTag, "name" | "color">;
  onRemove?: () => void;
  className?: string;
}

export function TagChip({ tag, onRemove, className }: TagChipProps) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 bg-elevated px-1.5 py-0.5 text-[11px] font-medium text-ink-muted",
        className,
      )}
    >
      <span
        aria-hidden="true"
        className="inline-block h-1.5 w-1.5 shrink-0"
        style={{ backgroundColor: tag.color }}
      />
      <span>{tag.name}</span>
      {onRemove && (
        <button
          type="button"
          onClick={onRemove}
          aria-label={`Remove tag ${tag.name}`}
          className="ml-0.5 inline-flex cursor-pointer items-center text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent"
        >
          <X size={12} strokeWidth={1.5} />
        </button>
      )}
    </span>
  );
}
