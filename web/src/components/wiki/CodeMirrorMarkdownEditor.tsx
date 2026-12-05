import { type MarkdownFormatAction, computeMarkdownFormatChange } from "@/lib/markdown-formatting";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { markdown } from "@codemirror/lang-markdown";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { EditorState } from "@codemirror/state";
import { EditorView, placeholder as cmPlaceholder, drawSelection, keymap } from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { forwardRef, useEffect, useImperativeHandle, useRef } from "react";

export interface CodeMirrorMarkdownEditorHandle {
  applyAction: (action: MarkdownFormatAction) => void;
}

export interface CodeMirrorMarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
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
>(function CodeMirrorMarkdownEditor({ value, onChange, placeholder, ariaLabelledBy }, ref) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  const latestValueRef = useRef(value);
  latestValueRef.current = value;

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

  return <div ref={containerRef} data-testid="wiki-codemirror-editor" />;
});

export default CodeMirrorMarkdownEditor;
