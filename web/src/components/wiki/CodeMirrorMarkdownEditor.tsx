import { type WikiMentionSearchResult, autocompleteWikiMentions } from "@/lib/api/client";
import { type MarkdownFormatAction, computeMarkdownFormatChange } from "@/lib/markdown-formatting";
import { cn } from "@/lib/utils";
import { type MentionTrigger, detectMentionTrigger, formatWikiMention } from "@/lib/wiki-mentions";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { markdown } from "@codemirror/lang-markdown";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { EditorState, Prec } from "@codemirror/state";
import { EditorView, placeholder as cmPlaceholder, drawSelection, keymap } from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { useQuery } from "@tanstack/react-query";
import { FileText, Server } from "lucide-react";
import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";

export interface CodeMirrorMarkdownEditorHandle {
  applyAction: (action: MarkdownFormatAction) => void;
}

export interface CodeMirrorMarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
  onMentionSelect?: (result: WikiMentionSearchResult) => void;
  placeholder?: string;
  ariaLabelledBy?: string;
}

function runMarkdownAction(view: EditorView, action: MarkdownFormatAction): boolean {
  const { from, to } = view.state.selection.main;
  const doc = view.state.doc.toString();
  const change = computeMarkdownFormatChange(doc, from, to, action);
  view.dispatch({
    changes: {
      from: change.from,
      to: change.to,
      insert: change.insert,
    },
    selection: {
      anchor: change.selectionFrom,
      head: change.selectionTo,
    },
    scrollIntoView: true,
  });
  view.focus();
  return true;
}

const homaMarkdownHighlightStyle = HighlightStyle.define([
  { tag: tags.heading, color: "var(--homa-ink)", fontWeight: "600" },
  { tag: tags.strong, color: "var(--homa-ink)", fontWeight: "600" },
  { tag: tags.emphasis, color: "var(--homa-ink)", fontStyle: "italic" },
  { tag: tags.strikethrough, color: "var(--homa-ink-muted)", textDecoration: "line-through" },
  { tag: tags.link, color: "var(--homa-accent)" },
  { tag: tags.url, color: "var(--homa-accent)" },
  { tag: tags.monospace, color: "var(--homa-ink)", backgroundColor: "var(--homa-elevated)" },
  { tag: tags.quote, color: "var(--homa-ink-muted)", fontStyle: "italic" },
  { tag: tags.list, color: "var(--homa-ink-muted)" },
  {
    tag: [tags.processingInstruction, tags.meta, tags.punctuation],
    color: "var(--homa-ink-subtle)",
  },
]);

const homaEditorTheme = EditorView.theme({
  "&": {
    backgroundColor: "var(--homa-surface)",
    color: "var(--homa-ink)",
    fontFamily: "var(--font-mono)",
    fontSize: "13px",
    lineHeight: "1.65",
    border: "1px solid var(--homa-hairline)",
    borderRadius: "0px",
  },
  "&.cm-focused": {
    outline: "2px solid var(--homa-accent)",
    outlineOffset: "2px",
    borderColor: "var(--homa-accent)",
  },
  ".cm-scroller": {
    fontFamily: "var(--font-mono)",
    minHeight: "420px",
    overflow: "auto",
  },
  ".cm-content": {
    padding: "16px",
    caretColor: "var(--homa-accent)",
  },
  ".cm-line": {
    padding: "0",
  },
  ".cm-cursor, .cm-dropCursor": {
    borderLeftColor: "var(--homa-accent)",
    borderLeftWidth: "2px",
  },
  ".cm-selectionBackground, &.cm-focused .cm-selectionBackground, ::selection": {
    backgroundColor: "color-mix(in srgb, var(--homa-accent) 24%, transparent)",
  },
  ".cm-activeLine": {
    backgroundColor: "color-mix(in srgb, var(--homa-elevated) 55%, transparent)",
  },
  ".cm-placeholder": {
    color: "var(--homa-ink-subtle)",
  },
});

const CodeMirrorMarkdownEditor = forwardRef<
  CodeMirrorMarkdownEditorHandle,
  CodeMirrorMarkdownEditorProps
>(function CodeMirrorMarkdownEditor(
  { value, onChange, onMentionSelect, placeholder, ariaLabelledBy },
  ref,
) {
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const onMentionSelectRef = useRef(onMentionSelect);
  onMentionSelectRef.current = onMentionSelect;

  const latestValueRef = useRef(value);
  latestValueRef.current = value;

  const [mentionTrigger, setMentionTrigger] = useState<MentionTrigger | null>(null);
  const [highlightedIndex, setHighlightedIndex] = useState(0);
  const [popoverPos, setPopoverPos] = useState<{ top: number; left: number }>({
    top: 44,
    left: 16,
  });

  const autocompleteQuery = useQuery({
    queryKey: ["wiki", "mentions", "autocomplete", mentionTrigger?.query ?? ""],
    queryFn: () => autocompleteWikiMentions(mentionTrigger?.query ?? "", 10),
    enabled: mentionTrigger !== null,
    staleTime: 5_000,
  });
  const mentionResults = autocompleteQuery.data ?? [];

  const mentionTriggerRef = useRef(mentionTrigger);
  mentionTriggerRef.current = mentionTrigger;
  const mentionResultsRef = useRef(mentionResults);
  mentionResultsRef.current = mentionResults;
  const highlightedIndexRef = useRef(highlightedIndex);
  highlightedIndexRef.current = highlightedIndex;

  const selectMention = useCallback((result: WikiMentionSearchResult) => {
    const view = viewRef.current;
    const trigger = mentionTriggerRef.current;
    if (!view || !trigger) {
      return;
    }
    const inserted = formatWikiMention(result.type, result.id, result.label);
    const cursorAfter = trigger.from + inserted.length;
    view.dispatch({
      changes: {
        from: trigger.from,
        to: trigger.to,
        insert: inserted,
      },
      selection: {
        anchor: cursorAfter,
        head: cursorAfter,
      },
      scrollIntoView: true,
    });
    setMentionTrigger(null);
    setHighlightedIndex(0);
    onMentionSelectRef.current?.(result);
    view.focus();
  }, []);

  const selectMentionRef = useRef(selectMention);
  selectMentionRef.current = selectMention;

  useImperativeHandle(
    ref,
    () => ({
      applyAction(action: MarkdownFormatAction) {
        const view = viewRef.current;
        if (!view) {
          return;
        }
        runMarkdownAction(view, action);
      },
    }),
    [],
  );

  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }

    const contentAttrs: Record<string, string> = {
      role: "textbox",
      "aria-multiline": "true",
    };
    if (ariaLabelledBy) {
      contentAttrs["aria-labelledby"] = ariaLabelledBy;
    }

    const commitHighlightedMention = () => {
      if (!mentionTriggerRef.current || mentionResultsRef.current.length === 0) {
        return false;
      }
      const chosen =
        mentionResultsRef.current[highlightedIndexRef.current] ?? mentionResultsRef.current[0];
      if (!chosen) {
        return false;
      }
      selectMentionRef.current(chosen);
      return true;
    };

    const mentionKeymap = Prec.highest(
      keymap.of([
        {
          key: "ArrowDown",
          run: () => {
            if (!mentionTriggerRef.current || mentionResultsRef.current.length === 0) {
              return false;
            }
            setHighlightedIndex((prev) => (prev + 1) % mentionResultsRef.current.length);
            return true;
          },
        },
        {
          key: "ArrowUp",
          run: () => {
            if (!mentionTriggerRef.current || mentionResultsRef.current.length === 0) {
              return false;
            }
            const total = mentionResultsRef.current.length;
            setHighlightedIndex((prev) => (prev - 1 + total) % total);
            return true;
          },
        },
        { key: "Enter", run: commitHighlightedMention },
        { key: "Tab", run: commitHighlightedMention },
        {
          key: "Escape",
          run: () => {
            if (!mentionTriggerRef.current) {
              return false;
            }
            setMentionTrigger(null);
            return true;
          },
        },
      ]),
    );

    const state = EditorState.create({
      doc: latestValueRef.current,
      extensions: [
        history(),
        drawSelection(),
        EditorView.lineWrapping,
        markdown(),
        syntaxHighlighting(homaMarkdownHighlightStyle),
        homaEditorTheme,
        EditorView.contentAttributes.of(contentAttrs),
        ...(placeholder ? [cmPlaceholder(placeholder)] : []),
        mentionKeymap,
        keymap.of([
          { key: "Mod-b", run: (view) => runMarkdownAction(view, "bold") },
          { key: "Mod-i", run: (view) => runMarkdownAction(view, "italic") },
          { key: "Mod-k", run: (view) => runMarkdownAction(view, "link") },
          indentWithTab,
          ...defaultKeymap,
          ...historyKeymap,
        ]),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            onChangeRef.current(update.state.doc.toString());
          }
          if (update.docChanged || update.selectionSet) {
            const sel = update.state.selection.main;
            if (!sel.empty) {
              setMentionTrigger(null);
              return;
            }
            const trigger = detectMentionTrigger(update.state.doc.toString(), sel.head);
            const prev = mentionTriggerRef.current;
            if (prev?.query !== trigger?.query || prev?.trigger !== trigger?.trigger) {
              setHighlightedIndex(0);
            }
            setMentionTrigger(trigger);
            if (trigger && wrapperRef.current) {
              try {
                const coords = update.view.coordsAtPos(trigger.from);
                const wrapperRect = wrapperRef.current.getBoundingClientRect();
                if (coords) {
                  setPopoverPos({
                    top: Math.max(24, coords.bottom - wrapperRect.top + 4),
                    left: Math.max(
                      8,
                      Math.min(
                        coords.left - wrapperRect.left,
                        Math.max(8, wrapperRect.width - 320),
                      ),
                    ),
                  });
                }
              } catch {
                // jsdom has no layout metrics; keep default position
              }
            }
          }
        }),
      ],
    });

    const view = new EditorView({
      state,
      parent: container,
    });
    viewRef.current = view;

    return () => {
      view.destroy();
      viewRef.current = null;
    };
  }, [ariaLabelledBy, placeholder]);

  useEffect(() => {
    const view = viewRef.current;
    if (!view) {
      return;
    }
    const currentDoc = view.state.doc.toString();
    if (currentDoc !== value) {
      view.dispatch({
        changes: {
          from: 0,
          to: currentDoc.length,
          insert: value,
        },
      });
    }
  }, [value]);

  return (
    <div ref={wrapperRef} className="relative">
      <div ref={containerRef} data-testid="wiki-codemirror-editor" />
      {mentionTrigger && (
        <section
          aria-label="Mention suggestions"
          style={{ top: `${popoverPos.top}px`, left: `${popoverPos.left}px` }}
          className="absolute z-30 w-80 max-w-full border border-hairline bg-elevated"
        >
          <div className="border-b border-hairline px-2.5 py-1.5 text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Insert Mention
          </div>
          {autocompleteQuery.isLoading ? (
            <div className="px-3 py-2 text-[12px] text-ink-subtle">Searching...</div>
          ) : mentionResults.length === 0 ? (
            <div className="px-3 py-2 text-[12px] text-ink-subtle">No matching nodes or pages</div>
          ) : (
            <ul className="max-h-56 overflow-y-auto py-1">
              {mentionResults.map((result, index) => {
                const isSelected = index === highlightedIndex;
                return (
                  <li key={`${result.type}:${result.id}`}>
                    <button
                      type="button"
                      aria-current={isSelected ? "true" : undefined}
                      onMouseDown={(event) => event.preventDefault()}
                      onMouseEnter={() => setHighlightedIndex(index)}
                      onClick={() => selectMention(result)}
                      className={cn(
                        "flex w-full items-center justify-between gap-2 px-2.5 py-1.5 text-left text-[13px] transition-colors duration-100",
                        isSelected
                          ? "bg-accent/15 text-ink"
                          : "text-ink-muted hover:bg-surface hover:text-ink",
                      )}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        {result.type === "node" ? (
                          <Server
                            size={14}
                            strokeWidth={1.5}
                            className="shrink-0 text-ink-subtle"
                            aria-hidden="true"
                          />
                        ) : (
                          <FileText
                            size={14}
                            strokeWidth={1.5}
                            className="shrink-0 text-ink-subtle"
                            aria-hidden="true"
                          />
                        )}
                        <span className="truncate font-medium text-ink">{result.label}</span>
                      </span>
                      <span className="flex shrink-0 items-center gap-1.5 text-[11px] text-ink-subtle">
                        {result.context && (
                          <span className="max-w-28 truncate font-mono">{result.context}</span>
                        )}
                        <span className="bg-surface px-1 py-0.5 uppercase tracking-wider">
                          {result.type}
                        </span>
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </section>
      )}
    </div>
  );
});

export default CodeMirrorMarkdownEditor;
