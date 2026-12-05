import { Checkbox } from "@/components/ui/checkbox";
import { MermaidBlock } from "@/components/wiki/MermaidBlock";
import type { WikiResolvedMention } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { mentionKey, remarkWikiMentions } from "@/lib/wiki-mentions";
import { Link } from "@tanstack/react-router";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import nginx from "highlight.js/lib/languages/nginx";
import { common } from "lowlight";
import { FileText, Server } from "lucide-react";
import { type ReactNode, isValidElement, useMemo } from "react";
import Markdown from "react-markdown";
import rehypeHighlight, { type Options as RehypeHighlightOptions } from "rehype-highlight";
import remarkGfm from "remark-gfm";

const HIGHLIGHT_OPTIONS: RehypeHighlightOptions = {
  detect: false,
  plainText: ["mermaid"],
  languages: {
    ...common,
    dockerfile,
    nginx,
  },
  aliases: {
    nginx: ["caddyfile", "caddy"],
  },
};

interface WikiMarkdownViewProps {
  content: string;
  mentions?: WikiResolvedMention[];
  className?: string;
}

function MentionIcon({ type }: { type: string }) {
  if (type === "node") {
    return <Server size={12} strokeWidth={1.5} className="shrink-0" aria-hidden="true" />;
  }
  return <FileText size={12} strokeWidth={1.5} className="shrink-0" aria-hidden="true" />;
}

function extractTextContent(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") {
    return String(node);
  }
  if (Array.isArray(node)) {
    return node.map(extractTextContent).join("");
  }
  if (isValidElement<{ children?: ReactNode }>(node)) {
    return extractTextContent(node.props.children);
  }
  return "";
}

function getMermaidSource(children: ReactNode): string | null {
  if (!isValidElement<{ className?: string; children?: ReactNode }>(children)) {
    return null;
  }
  const className = children.props.className ?? "";
  if (!/\blanguage-mermaid\b/i.test(className)) {
    return null;
  }
  return extractTextContent(children.props.children);
}

export function WikiMarkdownView({ content, mentions, className }: WikiMarkdownViewProps) {
  const mentionMap = useMemo(() => {
    const map = new Map<string, WikiResolvedMention>();
    for (const m of mentions ?? []) {
      map.set(mentionKey(m.type, m.id), m);
    }
    return map;
  }, [mentions]);

  return (
    <div className={cn("max-w-3xl space-y-3 text-[13px] leading-relaxed text-ink", className)}>
      <Markdown
        remarkPlugins={[remarkGfm, remarkWikiMentions]}
        rehypePlugins={[[rehypeHighlight, HIGHLIGHT_OPTIONS]]}
        components={{
          h1: ({ children }) => (
            <h1 className="pt-2 text-lg font-semibold tracking-tight text-ink">{children}</h1>
          ),
          h2: ({ children }) => (
            <h2 className="pt-2 text-[15px] font-semibold tracking-tight text-ink">{children}</h2>
          ),
          h3: ({ children }) => (
            <h3 className="pt-1 text-[14px] font-semibold text-ink">{children}</h3>
          ),
          p: ({ children }) => <p className="text-ink-muted">{children}</p>,
          strong: ({ children }) => <strong className="font-semibold text-ink">{children}</strong>,
          del: ({ children }) => <del className="text-ink-subtle line-through">{children}</del>,
          hr: () => <hr className="my-4 border-t border-hairline" />,
          ul: ({ className: listClassName, children }) => {
            const isTaskList = listClassName?.includes("contains-task-list");
            return (
              <ul
                className={cn(
                  "space-y-1 text-ink-muted",
                  isTaskList ? "list-none pl-0" : "list-disc pl-5",
                )}
              >
                {children}
              </ul>
            );
          },
          ol: ({ children }) => (
            <ol className="list-decimal space-y-1 pl-5 text-ink-muted">{children}</ol>
          ),
          li: ({ className: itemClassName, children }) => {
            const isTaskItem = itemClassName?.includes("task-list-item");
            return (
              <li className={cn(isTaskItem && "flex items-start gap-2 list-none")}>{children}</li>
            );
          },
          input: ({ node: _node, type, checked, disabled, ...rest }) => {
            if (type === "checkbox") {
              return (
                <Checkbox
                  checked={Boolean(checked)}
                  disabled={disabled}
                  readOnly
                  className="mt-0.5"
                  {...rest}
                />
              );
            }
            return <input type={type} disabled={disabled} {...rest} />;
          },
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-accent bg-surface px-3 py-2 text-ink-muted">
              {children}
            </blockquote>
          ),
          table: ({ children }) => (
            <div className="my-4 overflow-x-auto">
              <table className="w-full border-collapse text-left text-[13px]">{children}</table>
            </div>
          ),
          thead: ({ children }) => (
            <thead className="border-b border-hairline bg-surface text-[12px] font-medium text-ink">
              {children}
            </thead>
          ),
          tbody: ({ children }) => <tbody className="divide-y divide-hairline">{children}</tbody>,
          tr: ({ children }) => (
            <tr className="transition-colors duration-100 hover:bg-elevated/50">{children}</tr>
          ),
          th: ({ children }) => <th className="px-3 py-2 font-medium text-ink">{children}</th>,
          td: ({ children }) => <td className="px-3 py-2 text-ink-muted">{children}</td>,
          code: ({ className: codeClassName, children }) => {
            const isBlock = Boolean(codeClassName);
            if (isBlock) {
              return (
                <code className={cn("font-mono text-[12px] text-ink", codeClassName)}>
                  {children}
                </code>
              );
            }
            return (
              <code className="bg-elevated px-1.5 py-0.5 font-mono text-[12px] text-ink">
                {children}
              </code>
            );
          },
          pre: ({ children }) => {
            const mermaidSource = getMermaidSource(children);
            if (mermaidSource !== null) {
              return <MermaidBlock source={mermaidSource} />;
            }
            return (
              <pre className="overflow-x-auto bg-canvas p-3 font-mono text-[12px] text-ink">
                {children}
              </pre>
            );
          },
          span: ({ node: _node, children, ...rest }) => {
            const dataProps = rest as Record<string, string | undefined>;
            if (dataProps["data-wiki-mention"] === "true") {
              const targetType = dataProps["data-mention-type"] ?? "";
              const targetId = dataProps["data-mention-id"] ?? "";
              const fallbackLabel = dataProps["data-mention-label"] ?? targetId;
              const resolved = mentionMap.get(mentionKey(targetType, targetId));

              if (resolved && !resolved.deleted && resolved.detail_url) {
                return (
                  <Link
                    to={resolved.detail_url}
                    data-mention-chip="live"
                    data-mention-type={targetType}
                    className="inline-flex items-center gap-1 bg-elevated px-1.5 py-0.5 align-baseline text-[12px] font-medium text-accent no-underline transition-colors duration-100 hover:bg-accent/15 hover:text-accent-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                  >
                    <MentionIcon type={targetType} />
                    <span>{resolved.label}</span>
                  </Link>
                );
              }

              const deletedLabel = resolved?.label || fallbackLabel;
              return (
                <span
                  data-mention-chip="deleted"
                  data-mention-type={targetType}
                  title="Deleted target"
                  className="inline-flex items-center gap-1 bg-surface px-1.5 py-0.5 align-baseline text-[12px] text-ink-subtle line-through"
                >
                  <MentionIcon type={targetType} />
                  <span>{deletedLabel}</span>
                  <span className="sr-only"> (deleted)</span>
                </span>
              );
            }
            return <span {...rest}>{children}</span>;
          },
          a: ({ href, children }) => (
            <a
              href={href}
              target="_blank"
              rel="noreferrer"
              className="text-accent underline underline-offset-2 hover:text-accent-hover"
            >
              {children}
            </a>
          ),
        }}
      >
        {content}
      </Markdown>
    </div>
  );
}
