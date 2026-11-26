import { StatusIndicator } from "@/components/ui/status-indicator";
import { TagChip } from "@/components/ui/tag-chip";
import type { InventoryNodeTreeItem } from "@/lib/api/client";
import { formatNodeType, resolveNodeStatus } from "@/lib/inventory";
import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronRight } from "lucide-react";
import { useState } from "react";

interface NodeHierarchyTreeProps {
  roots: InventoryNodeTreeItem[];
}

export function NodeHierarchyTree({ roots }: NodeHierarchyTreeProps) {
  const [collapsedIds, setCollapsedIds] = useState<Set<string>>(() => new Set());

  const toggleNode = (id: string) => {
    setCollapsedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const renderBranch = (items: InventoryNodeTreeItem[], depth: number) => (
    <ul role={depth === 0 ? undefined : "group"} className="space-y-0.5">
      {items.map((item) => {
        const children = item.children ?? [];
        const hasChildren = children.length > 0;
        const isCollapsed = collapsedIds.has(item.id);
        const status = resolveNodeStatus(item.status);

        return (
          <li key={item.id} role="treeitem" aria-expanded={hasChildren ? !isCollapsed : undefined}>
            <div
              className="flex min-h-10 items-center justify-between gap-4 border-b border-hairline px-3 py-1.5 transition-colors duration-150 hover:bg-surface"
              style={{ paddingLeft: `${12 + depth * 22}px` }}
            >
              <div className="flex min-w-0 items-center gap-2">
                {hasChildren ? (
                  <button
                    type="button"
                    onClick={() => toggleNode(item.id)}
                    aria-label={isCollapsed ? `Expand ${item.name}` : `Collapse ${item.name}`}
                    className="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center text-ink-muted transition-colors duration-150 hover:bg-elevated hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                  >
                    {isCollapsed ? (
                      <ChevronRight size={16} strokeWidth={1.5} />
                    ) : (
                      <ChevronDown size={16} strokeWidth={1.5} />
                    )}
                  </button>
                ) : (
                  <span aria-hidden="true" className="inline-block h-6 w-6 shrink-0" />
                )}

                <Link
                  to="/nodes/$nodeId"
                  params={{ nodeId: item.id }}
                  className="truncate text-[13px] font-medium text-ink transition-colors duration-150 hover:text-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  {item.name}
                </Link>

                <span className="shrink-0 font-mono text-[11px] text-ink-subtle">
                  {formatNodeType(item.node_type)}
                </span>

                {hasChildren && (
                  <span className="shrink-0 font-mono text-[11px] tabular-nums text-ink-subtle">
                    ({children.length})
                  </span>
                )}
              </div>

              <div className="flex shrink-0 items-center gap-4">
                <div className="hidden flex-wrap gap-1.5 sm:flex">
                  {(item.tags ?? []).map((tag) => (
                    <TagChip key={tag.id} tag={tag} />
                  ))}
                </div>
                <StatusIndicator tone={status.tone} label={status.label} />
              </div>
            </div>

            {hasChildren && !isCollapsed && renderBranch(children, depth + 1)}
          </li>
        );
      })}
    </ul>
  );

  return (
    <div role="tree" aria-label="Node hierarchy" className="border-t border-hairline">
      {renderBranch(roots, 0)}
    </div>
  );
}
