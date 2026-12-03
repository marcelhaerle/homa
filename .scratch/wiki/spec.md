# Wiki — Long-Form Documentation Linked to the Inventory

Status: ready-for-agent

## Problem Statement

Homa's only way to document homelab knowledge is the per-**Entity** **Notes** field: a single Markdown text blob attached to one Node, Subnet, Service, etc., edited in a cramped drawer. That breaks down quickly:

- Much homelab knowledge belongs to no single Entity ("Backup strategy", "Power outage runbook", "How VLAN 30 trunks through the switch stack").
- Knowledge that touches several Entities has to be copied into each one's Notes, and then the copies drift apart.
- One flat blob per Entity can't be navigated: there are no multiple pages, no hierarchy, no structure.
- Notes can't link to other Entities or documents, so there's no way to see "what documentation concerns this node?"
- The editing experience is too limited for real documentation.

## Solution

Add a **Wiki**: a tree of first-class Markdown **Pages**, stored in Homa's embedded SQLite database next to the inventory.

- A **Page** stands on its own. It can optionally have a parent Page, which forms a navigable tree (no "spaces").
- A Page relates to Entities and to other Pages only through **Mentions**. A Mention is an inline link in the Markdown, inserted via `[[`/`@` autocomplete and rendered as a live chip showing the target's current name.
- Every Entity's detail view shows its **Backlinks** (the Pages that mention it) and offers a "New page about this" button.
- Pages are addressed by GitLab-style **Paths** (`/wiki/network/vlans/iot`). Old Paths redirect after renames and moves.
- Pages are edited full-page in a Markdown source editor with GitLab-style **Write / Preview** tabs. They render GitHub-flavored Markdown, syntax-highlighted code, and Mermaid diagrams.
- Pages are full-text searchable from ⌘K global search and from a Wiki search screen.
- The existing **Notes** field stays unchanged as a place for short one-liners.

## User Stories

### Pages & Tree

1. As a homelab operator, I want to create a Page that isn't attached to any Entity, so that I can document cross-cutting topics like backup strategy or runbooks.
2. As a homelab operator, I want to optionally give a Page a parent Page, so that I can organize my documentation into a navigable tree.
3. As a homelab operator, I want to move a Page to a different parent (or to the root) using a searchable parent picker in the edit form, so that I can restructure the tree as my lab evolves.
4. As a homelab operator, I want a Page's children to move up one level when I delete it, with a confirmation that says "N child pages will move up", so that deleting a section never silently loses documentation.
5. As a homelab operator, I want Page deletion to be permanent after a confirmation dialog, so that the behavior is simple and predictable.
6. As a homelab operator, I want to tag Pages with the same Tags I use on Entities, so that I can group documentation across the tree.
7. As a homelab operator, I want to see when a Page was created, when it was last updated, and who last edited it, so that I can judge how current it is.
8. As a homelab operator, I want `/wiki` to show the Page tree and a "Recently updated" list, so that I can jump straight into recent work.

### Paths & URLs

9. As a homelab operator, I want each Page to have a readable Path made of its ancestors' slugs and its own slug (e.g. `/wiki/proxmox/backups`), so that URLs reflect the structure of my documentation.
10. As a homelab operator, I want a Page's slug to be generated from its title and to be editable, so that I control its URL.
11. As a homelab operator, I want slugs to only need to be unique among siblings, so that `/wiki/proxmox/backups` and `/wiki/truenas/backups` can both exist.
12. As a homelab operator, I want old Paths to redirect to the Page's current Path after I rename or move it (or one of its ancestors), so that bookmarks and external links keep working.
13. As a homelab operator, I want a newly created Page to take over a Path that used to redirect elsewhere, so that redirects never block me from using a Path.

### Mentions & Backlinks

14. As a homelab operator, I want to type `[[` or `@` in the editor and pick any Entity or Page from an autocomplete, so that I can link documentation to my inventory without knowing IDs.
15. As a homelab operator, I want a Mention to always show the target's current name, so that renaming a node never breaks or outdates my documentation.
16. As a homelab operator, I want a Mention of a deleted Entity or Page to stay in the text and render as a struck-through "deleted" chip with its last-known name, so that I can still tell what used to be there.
17. As a homelab operator, I want to mention every Entity type (Nodes, Subnets, IP Allocations, Services, DNS Zones, DNS Records, Proxy Routes, Automation Targets) as well as other Pages, so that any part of my lab can be documented.
18. As a homelab operator, I want every future Entity type to be mentionable automatically, so that the Wiki never falls behind the inventory.
19. As a homelab operator, I want each Entity's detail view to have a Wiki section listing the Pages that mention it, so that I find relevant documentation right from the inventory.
20. As a homelab operator, I want a "New page about this" button on an Entity, which opens a new Page with a Mention of that Entity already in it, so that starting documentation for a node or service takes one click.
21. As a homelab operator, I want a Page to show the Pages that mention it, so that I can navigate related documentation in both directions.
22. As a homelab operator, I want the delete confirmation for an Entity to say "Mentioned on N pages" and list them, without blocking the delete, so that I know what documentation I'm orphaning.

### Editing & Rendering

23. As a homelab operator, I want to edit a Page full-page in a Markdown source editor with Write and Preview tabs (like GitLab), so that I have room to write real documentation and can check the result before saving.
24. As a homelab operator, I want a formatting toolbar for common Markdown constructs (headings, bold, lists, links, code, tables), so that I don't have to remember every bit of syntax.
25. As a homelab operator, I want GitHub-flavored Markdown (tables, task lists, fenced code with syntax highlighting), so that configs and commands are readable.
26. As a homelab operator, I want Mermaid code blocks rendered as diagrams, so that I can draw network topologies and flows as text without image attachments.
27. As a homelab operator, I want Homa to warn me when someone else saved the Page after I opened it, and let me choose between reloading and overwriting, so that edits are never silently lost.

### Search & API

28. As a homelab operator, I want Pages to appear in ⌘K global search, matching both title and body, so that I can find documentation as quickly as inventory.
29. As a homelab operator, I want a Wiki search screen with full-text results and highlighted snippets, so that I can search my documentation in depth.
30. As an automation author, I want to create, read, update, move, and delete Pages and read Backlinks through the OpenAPI REST API with API tokens, so that I can script documentation (e.g. generate inventory reports into Pages).

## Implementation Decisions

### Domain & Storage

- **Storage in SQLite** ([ADR-0002](../../docs/adr/0002-wiki-pages-stored-in-sqlite.md)): Pages, Mentions, and Path redirects live in the embedded database, created through new `goose` migrations and queried through `sqlc`, following the existing repository pattern in `internal/db/`.
- **Page fields**: ID, title, slug, Markdown body, optional `parent_page_id`, created/updated timestamps, and last-edited-by user. Uniqueness of `(parent_page_id, slug)` is enforced, with root Pages treated as one sibling group. There are no other fields in v1 (no owner, status, templates, or custom fields).
- **Tags** reuse the existing polymorphic `entity_tags` table, with `wiki_page` as a new `entity_type`.
- **Full-text search** uses an SQLite FTS5 index over title and body, kept in sync on create, update, and delete.
  - **Verified 2026-12-03:** `modernc.org/sqlite` v1.63.0 (SQLite 3.54.1) is built with `ENABLE_FTS5`. `CREATE VIRTUAL TABLE … USING fts5`, `MATCH`, prefix queries, `bm25()`, and `snippet()` all work in the pure-Go `CGO_ENABLED=0` build.
  - **sqlc caveat:** sqlc v1.31.1 parses the `CREATE VIRTUAL TABLE` in the migrations fine. It can't parse FTS5 *queries* though: `<table> MATCH ?` fails with "column does not exist", and table-valued `fts(?)` fails once `snippet()`/`bm25()` are added. Write the FTS search query by hand in the repository (`conn.QueryContext`), which already has precedent in `internal/db/inventory_repo.go`. Keep plain CRUD and Mention queries in sqlc.
- **Tree integrity**: moving a Page under itself or one of its descendants is rejected. Deleting a Page re-parents its direct children to the deleted Page's parent (or to the root), inside a single transaction. If a re-parented child's slug collides with an existing sibling, the delete is rejected with a clear error listing the collisions. The user resolves them first.

### Mentions

- **Storage format** ([ADR-0003](../../docs/adr/0003-mentions-store-id-and-label.md)): `[[<type>:<id>|<label>]]` inside the Markdown body. The ID is authoritative. The label is a readable snapshot that is also used as the last-known name for deleted targets.
- **Mention index**: on every save, the server parses the body and rewrites a `wiki_mentions` table of (source Page, target type, target ID, label). Backlinks, Entity-delete warnings, and "deleted" detection all query this table. The body is never rewritten when a target is renamed or deleted.
- **Label refresh**: when a Page is saved, labels for live targets are refreshed to the target's current name, so the raw source stays roughly current.
- **Rendering**: the API returns a Page together with resolved Mention targets (type, ID, current name, detail URL, or "deleted"). The SPA renders chips from that data and doesn't fetch each target separately.

### Mentionable Registry

- A single backend registry lists every mentionable type: type key (e.g. `node`, `subnet`, `ip`, `service`, `dns_zone`, `dns_record`, `proxy_route`, `automation_target`, `page`), display-label resolution, detail URL, and an autocomplete search function.
- One mention-autocomplete endpoint fans out across the registry, much like the existing global search in `internal/inventory/search.go`.
- A test enumerates all Entity types and fails if any is missing from the registry. This enforces "all future Entities".
- Entity delete flows ask the registry and the Mention index for Backlink counts, so the "Mentioned on N pages" warning is generic.

### Paths & Redirects

- A Page's Path is computed from its ancestor chain of slugs. The SPA routes `/wiki/<path…>` to view, `/wiki/<path…>/-/edit` to edit, and `/wiki/-/new?parent=<id>` to create. `-` is a reserved slug.
- **Redirects**: when a Page's slug or parent changes, the server records the old Path of that Page *and of every descendant* in a redirect table pointing at the Page ID. A lookup that misses a live Page falls back to the redirect table. Creating or moving a Page onto a Path deletes any redirect for that Path.
- Page-to-Page Mentions use IDs, so they don't depend on Paths at all.

### Concurrency

- Updates carry the Page's `updated_at` (or a revision counter) as a precondition. A stale write returns `409 Conflict` with the current version. The SPA then offers **Reload** (discard local edits) or **Overwrite** (resubmit without the precondition).

### API

- New Huma v2 resource group `/api/v1/wiki/pages` for CRUD, move, lookup by Path (redirects resolved, returning the canonical Path), tree listing, recently updated, full-text search with snippets, and Backlinks for a Page. There is also a Backlinks endpoint for any Entity (`/api/v1/wiki/backlinks?type=&id=`) and the mention-autocomplete endpoint.
- Pages are added to the existing global search response.
- No webhook events are added. Existing webhook events are operational only.
- Access follows the existing authenticated-user and API-token model. There are no per-Page permissions.

### Frontend

- New top-level **Wiki** item in the left sidebar. Wiki screens use a tree sidebar plus content layout, following `docs/ui-design.md` (0px radius, tonal separation, Inter/JetBrains Mono).
- **Editor**: a CodeMirror-based Markdown source editor using JetBrains Mono, with Write / Preview tabs, a formatting toolbar, and `[[`/`@` Mention autocomplete. Edit is a full page, not a drawer.
- **Rendering**: builds on the existing `web/src/components/ui/markdown.tsx` (`react-markdown`), extended with GFM, syntax highlighting, a Mention plugin that renders chips, and Mermaid. Mermaid is **lazy-loaded** with a dynamic import and bundled into the embedded SPA, so it works air-gapped with no CDN.
- **Entity detail views** gain a Wiki section (Backlinks plus "New page about this"). Entity delete confirmations show the Backlink warning.
- **Notes** fields and their rendering are left unchanged. They don't support Mentions and don't produce Backlinks.

## Testing Decisions

Follow the existing philosophy from the v1 spec: test observable behavior through public boundaries, use the real router, services, and SQLite with migrations, and only fake true process or network edges.

### Backend (HTTP/OpenAPI boundary, like `internal/api/*_test.go`)

- Page CRUD, sibling-slug uniqueness, the reserved `-` slug, and rejection of cyclic moves.
- Deleting a parent re-parents its children, and slug collisions on delete are rejected.
- Path lookup, redirects after rename, after a move, and after an ancestor move (descendants are covered too), and a new Page taking over a redirected Path.
- Mention parsing: Backlinks for Entities and Pages, label refresh on save, a deleted target reported as deleted with its last-known label, and Backlink counts in Entity delete flows.
- The registry completeness test covers every Entity type.
- Mention autocomplete across types.
- FTS search over title and body, and Pages in global search.
- Optimistic concurrency: a stale update returns 409, and overwrite succeeds.
- Tags on Pages.

### Frontend (Vitest + Testing Library + MSW, like `web/src/test/*.test.tsx`)

- Wiki landing (tree plus recently updated), Page view with Mention chips (live and deleted), Backlinks section.
- The editor's Write / Preview tabs, Mention autocomplete inserting the stored format, the 409 Reload/Overwrite flow, and the parent picker.
- "New page about this" from an Entity pre-fills the Mention, and the Entity delete warning lists Backlinks.
- Mermaid blocks render through the lazy-loaded path. Mock the Mermaid module at the import boundary.

## Out of Scope

- **Revision history**, diffs, restore, and trash bin. Page deletion is permanent.
- **Attachments** (images, PDFs, files, image paste/upload). Planned as a later increment.
- **Spaces** or multiple separate wikis.
- **Drag-and-drop** tree reordering. The parent picker is the only way to move Pages in v1. Manual sibling ordering is out too: siblings sort alphabetically by title.
- **WYSIWYG / block editing.**
- **Mentions in Notes**, and migrating Notes into Pages.
- **Unique Entity names**: not introduced for the Wiki. That's a separate inventory decision if it's ever wanted.
- **Markdown export / import** of the Wiki to files or git.
- **Page templates** and custom Page fields.
- **Webhook events** for Wiki changes.
- **Per-Page permissions.**

## Further Notes

- Vocabulary (**Page**, **Wiki**, **Path**, **Mention**, **Backlink**, **Notes**, **Entity**) is defined in [GLOSSARY.md](../../GLOSSARY.md).
- Suggested vertical slices for ticket breakdown:
  1. Pages CRUD, tree, and Paths, with a basic view and edit.
  2. Redirects.
  3. The editor with Write/Preview tabs and the toolbar.
  4. Mentionable registry, Mentions, and Backlinks (including Entity detail sections and delete warnings).
  5. FTS search and the global search integration.
  6. Mermaid and syntax highlighting.
  7. Optimistic concurrency.
  8. Tags on Pages.
