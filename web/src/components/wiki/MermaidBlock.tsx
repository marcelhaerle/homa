import { useTheme } from "@/lib/theme";
import { useEffect, useId, useRef, useState } from "react";

interface MermaidBlockProps {
  source: string;
}

type RenderState =
  | { status: "loading" }
  | { status: "rendered"; svg: string; bindFunctions?: (element: Element) => void }
  | { status: "error"; message: string };

let renderQueue: Promise<void> = Promise.resolve();
let renderSeq = 0;

function enqueueMermaidTask<T>(task: () => Promise<T>): Promise<T> {
  const result = renderQueue.then(task, task);
  renderQueue = result.then(
    () => undefined,
    () => undefined,
  );
  return result;
}

export function MermaidBlock({ source }: MermaidBlockProps) {
  const { theme } = useTheme();
  const reactId = useId();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [state, setState] = useState<RenderState>({ status: "loading" });

  const trimmedSource = source.trim();

  useEffect(() => {
    let cancelled = false;
    setState({ status: "loading" });

    void enqueueMermaidTask(async () => {
      if (cancelled) {
        return;
      }
      const { default: mermaid } = await import("mermaid");
      if (cancelled) {
        return;
      }

      mermaid.initialize({
        startOnLoad: false,
        securityLevel: "strict",
        suppressErrorRendering: true,
        theme: theme === "dark" ? "dark" : "default",
        fontFamily: '"Inter Variable", "Inter", ui-sans-serif, system-ui, sans-serif',
      });

      const safeId = `mermaid-${reactId.replace(/[^a-zA-Z0-9_-]/g, "")}-${++renderSeq}`;
      const rendered = await mermaid.render(safeId, trimmedSource);
      if (cancelled) {
        return;
      }
      setState({
        status: "rendered",
        svg: rendered.svg,
        bindFunctions: rendered.bindFunctions,
      });
    }).catch((err: unknown) => {
      if (cancelled) {
        return;
      }
      const message = err instanceof Error ? err.message : String(err);
      setState({ status: "error", message: message || "Invalid Mermaid syntax" });
    });

    return () => {
      cancelled = true;
    };
  }, [reactId, theme, trimmedSource]);

  useEffect(() => {
    if (state.status !== "rendered" || !containerRef.current) {
      return;
    }
    containerRef.current.innerHTML = state.svg;
    state.bindFunctions?.(containerRef.current);
  }, [state]);

  if (state.status === "error") {
    return (
      <div role="alert" className="my-4 space-y-2 border-l-2 border-status-err bg-surface p-3">
        <div className="text-[12px] font-medium text-status-err">
          Failed to render Mermaid diagram
        </div>
        <p className="text-[12px] text-ink-muted">{state.message}</p>
        <pre className="overflow-x-auto bg-canvas p-3 font-mono text-[12px] text-ink">
          <code>{trimmedSource}</code>
        </pre>
      </div>
    );
  }

  if (state.status === "loading") {
    return (
      <div
        aria-label="Rendering Mermaid diagram"
        className="my-4 h-32 w-full animate-pulse bg-surface"
      />
    );
  }

  return (
    <div
      ref={containerRef}
      className="my-4 overflow-x-auto bg-surface p-4 [&_svg]:mx-auto [&_svg]:max-w-full"
    />
  );
}
