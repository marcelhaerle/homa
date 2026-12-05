import { Checkbox } from "@/components/ui/checkbox";
import { MermaidBlock } from "@/components/wiki/MermaidBlock";
import { cn } from "@/lib/utils";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import nginx from "highlight.js/lib/languages/nginx";
import { common } from "lowlight";
import { type ReactNode, isValidElement } from "react";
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
  className?: string;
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

export function WikiMarkdownView({ content, className }: WikiMarkdownViewProps) {
  return (
    <div className={cn("max-w-3xl space-y-3 text-[13px] leading-relaxed text-ink", className)}>
      <Markdown
        remarkPlugins={[remarkGfm]}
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
