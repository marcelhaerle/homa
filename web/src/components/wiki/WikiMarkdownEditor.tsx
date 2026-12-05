import type { CodeMirrorMarkdownEditorHandle } from "@/components/wiki/CodeMirrorMarkdownEditor";
import { WikiMarkdownView } from "@/components/wiki/WikiMarkdownView";
import type { MarkdownFormatAction } from "@/lib/markdown-formatting";
import { cn } from "@/lib/utils";
import {
  Bold,
  Code,
  FileCode,
  Heading2,
  Italic,
  Link2,
  List,
  ListOrdered,
  ListTodo,
  Table,
} from "lucide-react";
import { type ComponentType, Suspense, lazy, useId, useRef, useState } from "react";

const LazyCodeMirrorMarkdownEditor = lazy(
  () => import("@/components/wiki/CodeMirrorMarkdownEditor"),
);

type EditorTab = "write" | "preview";

interface ToolbarItem {
  action: MarkdownFormatAction;
  label: string;
  title: string;
  icon: ComponentType<{ size?: number; strokeWidth?: number }>;
}

const TOOLBAR_ITEMS: ToolbarItem[] = [
  { action: "heading", label: "Heading", title: "Heading", icon: Heading2 },
  { action: "bold", label: "Bold", title: "Bold (Ctrl+B / ⌘B)", icon: Bold },
  { action: "italic", label: "Italic", title: "Italic (Ctrl+I / ⌘I)", icon: Italic },
  { action: "bullet-list", label: "Bulleted list", title: "Bulleted list", icon: List },
  { action: "numbered-list", label: "Numbered list", title: "Numbered list", icon: ListOrdered },
  { action: "task-list", label: "Task list", title: "Task list", icon: ListTodo },
  { action: "link", label: "Link", title: "Link (Ctrl+K / ⌘K)", icon: Link2 },
  { action: "inline-code", label: "Inline code", title: "Inline code", icon: Code },
  { action: "code-block", label: "Code block", title: "Code block", icon: FileCode },
  { action: "table", label: "Table", title: "Table", icon: Table },
];

interface WikiMarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
}

export function WikiMarkdownEditor({
  value,
  onChange,
  placeholder = "Write documentation in Markdown...",
}: WikiMarkdownEditorProps) {
  const [activeTab, setActiveTab] = useState<EditorTab>("write");
  const editorRef = useRef<CodeMirrorMarkdownEditorHandle | null>(null);
  const labelId = useId();
  const writeTabId = useId();
  const previewTabId = useId();

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-hairline">
        <div className="flex items-center gap-4">
          <span id={labelId} className="sr-only">
            Markdown Content
          </span>
          <div role="tablist" aria-label="Editor mode" className="flex items-center gap-1">
            {(
              [
                { id: writeTabId, tab: "write", label: "Write" },
                { id: previewTabId, tab: "preview", label: "Preview" },
              ] as const
            ).map(({ id, tab, label }) => (
              <button
                key={tab}
                id={id}
                type="button"
                role="tab"
                aria-selected={activeTab === tab}
                onClick={() => setActiveTab(tab)}
                className={cn(
                  "-mb-px border-b-2 px-3 py-2 text-[13px] font-medium transition-colors duration-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  activeTab === tab
                    ? "border-accent text-ink"
                    : "border-transparent text-ink-muted hover:text-ink",
                )}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        {activeTab === "write" && (
          <div
            role="toolbar"
            aria-label="Markdown formatting"
            className="flex flex-wrap items-center gap-0.5 py-1"
          >
            {TOOLBAR_ITEMS.map((item) => {
              const Icon = item.icon;
              return (
                <button
                  key={item.action}
                  type="button"
                  aria-label={item.label}
                  title={item.title}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => editorRef.current?.applyAction(item.action)}
                  className="inline-flex h-7 w-7 items-center justify-center text-ink-muted transition-colors duration-100 hover:bg-elevated hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                >
                  <Icon size={16} strokeWidth={1.5} />
                </button>
              );
            })}
          </div>
        )}
      </div>

      <div role="tabpanel" aria-labelledby={writeTabId} hidden={activeTab !== "write"}>
        <Suspense
          fallback={
            <div
              aria-label="Loading Markdown editor"
              className="h-[420px] w-full animate-pulse border border-hairline bg-surface"
            />
          }
        >
          <LazyCodeMirrorMarkdownEditor
            ref={editorRef}
            value={value}
            onChange={onChange}
            placeholder={placeholder}
            ariaLabelledBy={labelId}
          />
        </Suspense>
      </div>

      {activeTab === "preview" && (
        <div
          role="tabpanel"
          aria-labelledby={previewTabId}
          className="min-h-[420px] border border-hairline bg-surface p-5"
        >
          {value.trim() ? (
            <WikiMarkdownView content={value} />
          ) : (
            <p className="text-[13px] italic text-ink-subtle">Nothing to preview.</p>
          )}
        </div>
      )}
    </div>
  );
}
