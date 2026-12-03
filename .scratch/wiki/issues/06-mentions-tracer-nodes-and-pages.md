# 06: Mentions Tracer Bullet: Nodes & Pages

**What to build:** The first **Mentions**. While editing a **Page**, typing `[[` or `@` opens an autocomplete of Nodes and Pages. Picking one inserts a Mention, stored as `[[<type>:<id>|<label>]]` (ADR-0003). The Page view renders each Mention as a chip showing the target's *current* name and linking to it. A Mention of a deleted target stays in the text and renders as a struck-through "deleted" chip with its last-known label. Pages show their own **Backlinks** (the Pages that mention them). This ticket introduces the backend **mentionable registry** with just `node` and `page`. Ticket 07 extends it to every Entity type.

**Blocked by:** 03: Markdown Editor with Write / Preview Tabs

**Status:** ready-for-agent

- [ ] A single backend mentionable registry describes each mentionable type: type key, current-label resolution, detail URL, and an autocomplete search function. It is registered for `node` and `page`.
- [ ] A mention-autocomplete endpoint searches across the registry and returns typed results (type, ID, label, plus context such as the parent node or Page Path).
- [ ] In the editor, `[[` and `@` open the autocomplete. Picking a result inserts the stored Mention format. Authors never type IDs.
- [ ] On every save, the server parses Mentions from the body and rewrites the Page's entries in a Mention index (source Page, target type, target ID, label). Labels of live targets are refreshed to the current name in the stored body.
- [ ] Renaming or deleting a target never rewrites any Page body.
- [ ] Fetching a Page returns its resolved Mention targets (type, ID, current name, detail URL, or deleted plus last-known label), so the SPA renders chips without per-chip requests.
- [ ] The Page view and Preview render live chips (current name, link to the Node detail or Page) and deleted chips (struck through, last-known label, no link).
- [ ] Each Page shows a Backlinks section listing the Pages that mention it.
- [ ] REST API exposes Backlinks for a Page and the autocomplete endpoint.
- [ ] HTTP-boundary Go tests cover Mention parsing into the index, label refresh on save, a renamed Node showing its new name, a deleted Node or Page reported as deleted with its last-known label, Page Backlinks, and autocomplete across Nodes and Pages.
- [ ] Vitest + MSW tests cover inserting a Mention via autocomplete, rendering live and deleted chips, and the Page Backlinks section.
