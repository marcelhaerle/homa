import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Check, Copy } from "lucide-react";
import { useMemo, useState } from "react";

interface CaddyfileDiffViewerProps {
  unifiedDiff?: string;
  renderedDocument?: string;
}

interface ParsedDiffLine {
  kind: "header" | "hunk" | "add" | "del" | "context";
  oldNum: number | null;
  newNum: number | null;
  text: string;
}

function parseUnifiedDiff(diffText: string): ParsedDiffLine[] {
  const rawLines = diffText.replace(/\r\n/g, "\n").split("\n");
  if (rawLines.length > 0 && rawLines[rawLines.length - 1] === "") {
    rawLines.pop();
  }

  const parsed: ParsedDiffLine[] = [];
  let oldLine = 0;
  let newLine = 0;

  for (const line of rawLines) {
    if (line.startsWith("--- ") || line.startsWith("+++ ")) {
      parsed.push({ kind: "header", oldNum: null, newNum: null, text: line });
      continue;
    }
    if (line.startsWith("@@ ")) {
      const match = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
      if (match) {
        oldLine = Number(match[1]);
        newLine = Number(match[2]);
      }
      parsed.push({ kind: "hunk", oldNum: null, newNum: null, text: line });
      continue;
    }
    if (line.startsWith("+")) {
      parsed.push({ kind: "add", oldNum: null, newNum: newLine, text: line });
      newLine += 1;
      continue;
    }
    if (line.startsWith("-")) {
      parsed.push({ kind: "del", oldNum: oldLine, newNum: null, text: line });
      oldLine += 1;
      continue;
    }
    parsed.push({ kind: "context", oldNum: oldLine, newNum: newLine, text: line });
    oldLine += 1;
    newLine += 1;
  }

  return parsed;
}

export function CaddyfileDiffViewer({ unifiedDiff, renderedDocument }: CaddyfileDiffViewerProps) {
  const hasDiff = Boolean(unifiedDiff && unifiedDiff.trim() !== "");
  const hasDoc = Boolean(renderedDocument && renderedDocument.trim() !== "");
  const [activeTab, setActiveTab] = useState<"diff" | "document">(hasDiff ? "diff" : "document");
  const [copied, setCopied] = useState(false);

  const effectiveTab = activeTab === "diff" && !hasDiff ? "document" : activeTab;

  const diffLines = useMemo(
    () => (unifiedDiff ? parseUnifiedDiff(unifiedDiff) : []),
    [unifiedDiff],
  );

  const docLines = useMemo(() => {
    if (!renderedDocument) {
      return [];
    }
    const lines = renderedDocument.replace(/\r\n/g, "\n").split("\n");
    if (lines.length > 0 && lines[lines.length - 1] === "") {
      lines.pop();
    }
    return lines;
  }, [renderedDocument]);

  if (!hasDiff && !hasDoc) {
    return null;
  }

  const handleCopy = async () => {
    const content = effectiveTab === "diff" ? (unifiedDiff ?? "") : (renderedDocument ?? "");
    if (!content) {
      return;
    }
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard may be unavailable in non-secure contexts.
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-4 border-b border-hairline">
          {hasDiff && (
            <button
              type="button"
              onClick={() => setActiveTab("diff")}
              className={cn(
                "cursor-pointer border-b-2 pb-1.5 text-[11px] font-medium uppercase tracking-wider transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                effectiveTab === "diff"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-subtle hover:text-ink",
              )}
            >
              Caddyfile Diff
            </button>
          )}
          {hasDoc && (
            <button
              type="button"
              onClick={() => setActiveTab("document")}
              className={cn(
                "cursor-pointer border-b-2 pb-1.5 text-[11px] font-medium uppercase tracking-wider transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                effectiveTab === "document"
                  ? "border-accent text-ink"
                  : "border-transparent text-ink-subtle hover:text-ink",
              )}
            >
              Rendered Caddyfile
            </button>
          )}
        </div>

        <Button
          variant="ghost"
          size="sm"
          type="button"
          onClick={handleCopy}
          aria-label={effectiveTab === "diff" ? "Copy Caddyfile diff" : "Copy rendered Caddyfile"}
        >
          {copied ? <Check size={16} strokeWidth={1.5} /> : <Copy size={16} strokeWidth={1.5} />}
          <span>{copied ? "Copied" : "Copy"}</span>
        </Button>
      </div>

      {effectiveTab === "diff" ? (
        <section
          aria-label="Caddyfile diff"
          className="max-h-[340px] overflow-auto border border-hairline bg-canvas font-mono text-[12px] leading-[1.55]"
        >
          <div className="min-w-max py-1">
            {diffLines.map((line, idx) => (
              <div
                key={`${idx}-${line.kind}-${line.oldNum ?? "x"}-${line.newNum ?? "y"}`}
                className={cn(
                  "flex px-3",
                  line.kind === "add" && "bg-status-ok/12 text-status-ok",
                  line.kind === "del" && "bg-status-err/12 text-status-err",
                  line.kind === "hunk" && "bg-surface text-ink-muted",
                  line.kind === "header" && "bg-surface text-ink-muted",
                  line.kind === "context" && "text-ink-muted",
                )}
              >
                <span className="w-9 shrink-0 select-none pr-2 text-right tabular-nums text-ink-subtle">
                  {line.oldNum ?? ""}
                </span>
                <span className="w-9 shrink-0 select-none pr-3 text-right tabular-nums text-ink-subtle">
                  {line.newNum ?? ""}
                </span>
                <span className="whitespace-pre">{line.text}</span>
              </div>
            ))}
          </div>
        </section>
      ) : (
        <section
          aria-label="Rendered Caddyfile"
          className="max-h-[340px] overflow-auto border border-hairline bg-canvas font-mono text-[12px] leading-[1.55]"
        >
          <div className="min-w-max py-1">
            {docLines.map((line, idx) => (
              <div key={`${idx}-${line.slice(0, 24)}`} className="flex px-3 text-ink">
                <span className="w-9 shrink-0 select-none pr-3 text-right tabular-nums text-ink-subtle">
                  {idx + 1}
                </span>
                <span className="whitespace-pre">{line}</span>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
