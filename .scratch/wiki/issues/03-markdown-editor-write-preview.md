# 03: Markdown Editor with Write / Preview Tabs

**What to build:** A real writing experience for Wiki **Pages**. The plain textarea from ticket 01 is replaced by a full-page CodeMirror Markdown source editor in JetBrains Mono, with GitLab-style **Write** and **Preview** tabs and a formatting toolbar. Pages are still stored as Markdown source. This is not a WYSIWYG editor.

**Blocked by:** 01: Pages, Tree & Paths (Tracer Bullet)

**Status:** ready-for-agent

- [x] The Page create and edit screens use a CodeMirror-based Markdown source editor with Markdown syntax highlighting, styled per the UI design guide (0px radius, tonal separation, JetBrains Mono).
- [x] **Write** and **Preview** tabs switch between the source and the rendered result. Preview uses the same renderer as the Page view.
- [x] A toolbar inserts or wraps common constructs (headings, bold, italic, lists, task list, link, inline code, code block, table) around the current selection. Standard keyboard shortcuts work for bold, italic, and link.
- [x] Unsaved changes are protected: leaving the edit screen with unsaved changes asks for confirmation.
- [x] The editor is code-split so it doesn't bloat the bundle for non-Wiki screens.
- [x] Vitest + MSW tests cover typing, switching to Preview to see the rendered output, using a toolbar action, saving, and the unsaved-changes prompt.
