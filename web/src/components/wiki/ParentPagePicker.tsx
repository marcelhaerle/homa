import { Input } from "@/components/ui/input";
import type { WikiPageTreeItem } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { flattenWikiTree } from "@/lib/wiki";
import { Check, Search } from "lucide-react";
import { useId, useMemo, useState } from "react";

interface ParentPagePickerProps {
  tree: WikiPageTreeItem[];
  value: string; // "" for root, or page ID
  excludeSubtreeOfId?: string;
  onChange: (parentId: string) => void;
}

export function ParentPagePicker({
  tree,
  value,
  excludeSubtreeOfId,
  onChange,
}: ParentPagePickerProps) {
  const [search, setSearch] = useState("");
  const searchId = useId();

  const allOptions = useMemo(
    () => flattenWikiTree(tree, excludeSubtreeOfId),
    [tree, excludeSubtreeOfId],
  );

  const filteredOptions = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) {
      return allOptions;
    }
    return allOptions.filter(
      (opt) => opt.title.toLowerCase().includes(q) || opt.path.toLowerCase().includes(q),
    );
  }, [allOptions, search]);

  const selectedOption = allOptions.find((opt) => opt.id === value);

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between text-[12px]">
        <label htmlFor={searchId} className="font-medium text-ink">
          Parent Page
        </label>
        <span className="font-mono text-[11px] text-ink-subtle">
          {selectedOption ? `/${selectedOption.path}` : "Root (top level)"}
        </span>
      </div>

      <div className="relative">
        <Search
          size={14}
          strokeWidth={1.5}
          className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-subtle"
        />
        <Input
          id={searchId}
          type="text"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder="Search parent pages by title or path..."
          aria-label="Search parent pages"
          className="pl-8"
        />
      </div>

      <ul
        aria-label="Parent page options"
        className="max-h-48 overflow-y-auto border border-hairline bg-surface divide-y divide-hairline/50"
      >
        <li>
          <button
            type="button"
            aria-pressed={value === ""}
            onClick={() => onChange("")}
            className={cn(
              "flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-[13px] transition-colors duration-100",
              value === ""
                ? "bg-elevated font-medium text-ink"
                : "text-ink-muted hover:bg-elevated/60 hover:text-ink",
            )}
          >
            <span>None (Root)</span>
            {value === "" && <Check size={14} strokeWidth={1.5} className="text-accent shrink-0" />}
          </button>
        </li>

        {filteredOptions.map((opt) => {
          const isSelected = value === opt.id;
          return (
            <li key={opt.id}>
              <button
                type="button"
                aria-pressed={isSelected}
                onClick={() => onChange(opt.id)}
                className={cn(
                  "flex w-full items-center justify-between gap-2 py-2 pr-3 text-left text-[13px] transition-colors duration-100",
                  isSelected
                    ? "bg-elevated font-medium text-ink"
                    : "text-ink-muted hover:bg-elevated/60 hover:text-ink",
                )}
                style={{ paddingLeft: `${12 + opt.depth * 14}px` }}
              >
                <span className="min-w-0 flex-1 truncate">
                  <span className="text-ink">{opt.title}</span>
                  <span className="ml-2 font-mono text-[11px] text-ink-subtle">/{opt.path}</span>
                </span>
                {isSelected && (
                  <Check size={14} strokeWidth={1.5} className="text-accent shrink-0" />
                )}
              </button>
            </li>
          );
        })}

        {filteredOptions.length === 0 && search.trim() !== "" && (
          <li className="px-3 py-3 text-[12px] text-ink-subtle">
            No matching pages for &ldquo;{search.trim()}&rdquo;.
          </li>
        )}
      </ul>
    </div>
  );
}
