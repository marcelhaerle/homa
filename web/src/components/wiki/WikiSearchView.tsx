import { searchWikiPages } from "@/lib/api/client";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Search, X } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";

interface WikiSearchViewProps {
  initialQuery?: string;
}

function HighlightedSnippet({ snippet }: { snippet: string }) {
  const tokens: { key: string; text: string; highlighted: boolean }[] = [];
  let offset = 0;
  for (const part of snippet.split(/(<mark>[\s\S]*?<\/mark>)/g)) {
    if (!part) {
      continue;
    }
    const isMark = part.startsWith("<mark>") && part.endsWith("</mark>");
    const text = isMark ? part.slice("<mark>".length, -"</mark>".length) : part;
    tokens.push({
      key: `${offset}:${isMark ? "m" : "t"}:${text.length}`,
      text,
      highlighted: isMark,
    });
    offset += part.length;
  }

  return (
    <p className="text-[13px] leading-relaxed text-ink-muted">
      {tokens.map((tok) =>
        tok.highlighted ? (
          <mark key={tok.key} className="bg-accent/25 px-0.5 font-medium text-ink">
            {tok.text}
          </mark>
        ) : (
          <Fragment key={tok.key}>{tok.text}</Fragment>
        ),
      )}
    </p>
  );
}

export function WikiSearchView({ initialQuery = "" }: WikiSearchViewProps) {
  const [query, setQuery] = useState(initialQuery);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const trimmedQuery = query.trim();

  const searchQuery = useQuery({
    queryKey: ["wiki", "search", trimmedQuery],
    queryFn: () => searchWikiPages(trimmedQuery, 25),
    enabled: trimmedQuery.length > 0,
    retry: false,
  });

  const results = searchQuery.data?.results ?? [];

  return (
    <div className="max-w-3xl space-y-6">
      <div className="space-y-1">
        <h1 className="text-lg font-semibold tracking-tight text-ink">Search Wiki</h1>
        <p className="text-[13px] text-ink-muted">
          Full-text search across Wiki Page titles and content. Prefix matching is supported.
        </p>
      </div>

      <div className="flex items-center gap-2 border border-hairline bg-surface px-3 py-2 focus-within:border-accent focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-accent">
        <Search
          size={16}
          strokeWidth={1.5}
          aria-hidden="true"
          className="shrink-0 text-ink-subtle"
        />
        <input
          ref={inputRef}
          type="search"
          aria-label="Search wiki pages"
          placeholder="Search pages by title or body (e.g. trueN, VLAN, backup)..."
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="w-full bg-transparent text-[14px] text-ink placeholder:text-ink-subtle focus:outline-none"
        />
        {query && (
          <button
            type="button"
            onClick={() => {
              setQuery("");
              inputRef.current?.focus();
            }}
            aria-label="Clear wiki search query"
            className="cursor-pointer p-1 text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          >
            <X size={16} strokeWidth={1.5} />
          </button>
        )}
      </div>

      {trimmedQuery.length === 0 ? (
        <p className="text-[13px] text-ink-subtle">
          Enter keywords above to search across all Wiki Pages.
        </p>
      ) : searchQuery.isLoading ? (
        <div aria-label="Searching wiki pages" className="space-y-2">
          <div className="h-20 w-full animate-pulse bg-surface" />
          <div className="h-20 w-full animate-pulse bg-surface" />
          <div className="h-20 w-full animate-pulse bg-surface" />
        </div>
      ) : searchQuery.isError ? (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
        >
          {searchQuery.error instanceof Error
            ? searchQuery.error.message
            : "Failed to search wiki pages."}
        </div>
      ) : results.length === 0 ? (
        <div className="bg-surface px-4 py-6 text-[13px] text-ink-muted">
          No pages matched <span className="font-mono text-ink">{trimmedQuery}</span>.
        </div>
      ) : (
        <div className="space-y-3">
          <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle tabular-nums">
            {results.length} {results.length === 1 ? "result" : "results"}
          </div>
          <ul aria-label="Wiki search results" className="divide-y divide-hairline bg-surface">
            {results.map((hit) => (
              <li
                key={hit.id}
                className="px-4 py-3.5 transition-colors duration-100 hover:bg-elevated"
              >
                <Link
                  to={`/wiki/${hit.path}`}
                  className="block space-y-1.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  <div className="flex flex-wrap items-baseline justify-between gap-2">
                    <span className="text-[14px] font-medium text-ink">{hit.title}</span>
                    <span className="font-mono text-[11px] text-ink-subtle">/{hit.path}</span>
                  </div>
                  {hit.snippet && <HighlightedSnippet snippet={hit.snippet} />}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
