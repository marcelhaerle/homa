# 05: Edit Conflict Detection

**What to build:** Concurrent edits are never silently lost. The Wiki has no revision history, so saving a **Page** that changed since it was opened (in another tab, by another user, or via the API) is rejected. The editor then offers **Reload** (discard local edits and load the latest version) or **Overwrite** (save anyway).

**Blocked by:** 03: Markdown Editor with Write / Preview Tabs

**Status:** ready-for-agent

- [x] Page update and move requests carry a precondition (the version the client loaded, as a timestamp or revision counter). A stale precondition returns `409 Conflict` together with the current Page.
- [x] Requests without the precondition still work, so simple API scripts aren't forced to send one. This is the explicit "overwrite" path.
- [x] On a 409, the editor keeps the user's unsaved text and shows a conflict notice saying who last edited the Page and when, with **Reload** and **Overwrite** actions.
- [x] **Reload** replaces the editor content with the latest version. **Overwrite** resubmits the local content without the precondition.
- [x] HTTP-boundary Go tests cover a stale update returning 409 with the current Page, a fresh update succeeding, and an update without a precondition succeeding.
- [x] Vitest + MSW tests cover the conflict notice and both the Reload and Overwrite outcomes.
