import { Button } from "@/components/ui/button";
import type { WikiPageTreeItem } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { Link } from "@tanstack/react-router";
import { ChevronDown, ChevronRight, FileText, Plus, Search } from "lucide-react";
import { useState } from "react";

interface WikiTreeSidebarProps {
  roots: WikiPageTreeItem[];
  isLoading: boolean;
  activePath?: string;
  isSearchActive?: boolean;
}

interface TreeBranchProps {
  item: WikiPageTreeItem;
  depth: number;
  activePath?: string;
  collapsedIds: Set<string>;
  onToggle: (id: string) => void;
}

function TreeBranch({ item, depth, activePath, collapsedIds, onToggle }: TreeBranchProps) {
  const hasChildren = (item.children?.length ?? 0) > 0;
  const isCollapsed = collapsedIds.has(item.id);
  const isActive = activePath === item.path;

  return (
    <li>
      <div
        className={cn(
          "flex items-center gap-1 pr-2 text-[13px] transition-colors duration-150",
          isActive
            ? "border-l-2 border-accent bg-elevated font-medium text-ink"
            : "border-l-2 border-transparent text-ink-muted hover:bg-elevated/60 hover:text-ink",
        )}
        style={{ paddingLeft: `${8 + depth * 14}px` }}
      >
        {hasChildren ? (
          <button
            type="button"
            onClick={() => onToggle(item.id)}
            aria-label={isCollapsed ? `Expand ${item.title}` : `Collapse ${item.title}`}
            className="flex h-7 w-5 shrink-0 items-center justify-center text-ink-subtle hover:text-ink"
          >
            {isCollapsed ? (
              <ChevronRight size={14} strokeWidth={1.5} />
            ) : (
              <ChevronDown size={14} strokeWidth={1.5} />
            )}
          </button>
        ) : (
          <span className="inline-flex h-7 w-5 shrink-0 items-center justify-center text-ink-subtle">
            <FileText size={13} strokeWidth={1.5} />
          </span>
        )}
        <Link
          to={`/wiki/${item.path}`}
          className="min-w-0 flex-1 truncate py-1.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          {item.title}
        </Link>
      </div>
      {hasChildren && !isCollapsed && (
        <ul className="space-y-0.5">
          {item.children?.map((child) => (
            <TreeBranch
              key={child.id}
              item={child}
              depth={depth + 1}
              activePath={activePath}
              collapsedIds={collapsedIds}
              onToggle={onToggle}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

export function WikiTreeSidebar({
  roots,
  isLoading,
  activePath,
  isSearchActive = false,
}: WikiTreeSidebarProps) {
  const [collapsedIds, setCollapsedIds] = useState<Set<string>>(() => new Set());

  const handleToggle = (id: string) => {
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

  return (
    <aside
      aria-label="Wiki pages tree"
      className="w-full shrink-0 bg-surface p-3 lg:w-64 lg:min-h-[calc(100vh-8rem)]"
    >
      <div className="mb-3 flex items-center justify-between gap-2 px-1">
        <Link
          to="/wiki"
          className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle hover:text-ink"
        >
          Pages
        </Link>
        <Link to="/wiki/-/new">
          <Button variant="secondary" size="sm" className="h-7 gap-1 px-2 text-[12px]">
            <Plus size={14} strokeWidth={1.5} />
            New Page
          </Button>
        </Link>
      </div>

      <Link
        to="/wiki/-/search"
        className={cn(
          "mb-3 flex items-center gap-2 border-l-2 px-2 py-1.5 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
          isSearchActive
            ? "border-accent bg-elevated font-medium text-ink"
            : "border-transparent bg-canvas/50 text-ink-muted hover:bg-elevated/60 hover:text-ink",
        )}
      >
        <Search size={16} strokeWidth={1.5} aria-hidden="true" className="shrink-0" />
        <span>Search Wiki</span>
      </Link>

      {isLoading ? (
        <div className="space-y-2 px-1">
          <div className="h-7 w-full animate-pulse bg-elevated" />
          <div className="h-7 w-4/5 animate-pulse bg-elevated" />
          <div className="h-7 w-3/4 animate-pulse bg-elevated" />
        </div>
      ) : roots.length === 0 ? (
        <p className="px-1 py-2 text-[12px] text-ink-subtle">No pages yet.</p>
      ) : (
        <ul className="space-y-0.5">
          {roots.map((root) => (
            <TreeBranch
              key={root.id}
              item={root}
              depth={0}
              activePath={activePath}
              collapsedIds={collapsedIds}
              onToggle={handleToggle}
            />
          ))}
        </ul>
      )}
    </aside>
  );
}
