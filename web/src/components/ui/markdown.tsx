import { cn } from "@/lib/utils";
import Markdown from "react-markdown";

interface MarkdownViewProps {
  content: string;
  className?: string;
}

export function MarkdownView({ content, className }: MarkdownViewProps) {
  return (
    <div className={cn("max-w-3xl space-y-3 text-[13px] leading-relaxed text-ink", className)}>
      <Markdown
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
          ul: ({ children }) => (
            <ul className="list-disc space-y-1 pl-5 text-ink-muted">{children}</ul>
          ),
          ol: ({ children }) => (
            <ol className="list-decimal space-y-1 pl-5 text-ink-muted">{children}</ol>
          ),
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-accent bg-surface px-3 py-2 text-ink-muted">
              {children}
            </blockquote>
          ),
          code: ({ className: codeClassName, children }) => {
            const isBlock = Boolean(codeClassName);
            if (isBlock) {
              return <code className="font-mono text-[12px] text-ink">{children}</code>;
            }
            return (
              <code className="bg-elevated px-1.5 py-0.5 font-mono text-[12px] text-ink">
                {children}
              </code>
            );
          },
          pre: ({ children }) => (
            <pre className="overflow-x-auto bg-canvas p-3 font-mono text-[12px] text-ink">
              {children}
            </pre>
          ),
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
