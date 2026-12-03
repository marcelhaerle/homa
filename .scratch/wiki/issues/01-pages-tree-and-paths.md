# 01: Pages, Tree & Paths (Tracer Bullet)

**What to build:** The first end-to-end **Wiki**. A new top-level **Wiki** item in the sidebar opens a tree-plus-content layout. Operators can create, view, edit, move, and delete **Pages**. Each Page has a title, slug, Markdown body, and optional parent Page, which together form a navigable tree. Pages are addressed by GitLab-style **Paths** (`/wiki/network/vlans/iot`). `/wiki` shows the Page tree and a "Recently updated" list. Editing is full-page with a plain textarea, and the existing Markdown renderer is used for viewing. Later tickets replace the editor, extend rendering, and add Mentions, search, and Tags. See the spec (`.scratch/wiki/spec.md`) and ADR-0002 (Pages stored in SQLite).

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Pages are stored in SQLite with: ID, title, slug, Markdown body, optional parent Page, created/updated timestamps, and last-edited-by user. There are no other fields (no owner, status, templates, or custom fields).
- [ ] The slug is generated from the title and can be edited. Slugs must be unique **among siblings**, with root Pages forming one sibling group. `-` is a reserved slug and is rejected.
- [ ] A Page's Path is the chain of ancestor slugs plus its own slug. The SPA routes `/wiki/<path…>` to view, `/wiki/<path…>/-/edit` to edit, and `/wiki/-/new?parent=<id>` to create (the parent is optional). An unknown Path shows a not-found state with a "Create this page" action.
- [ ] The Page view shows the title, the rendered body, breadcrumbs reflecting the tree, created/updated timestamps, and "last edited by", with actions to edit, add a child Page, and delete.
- [ ] The edit form uses a searchable **parent picker** to move a Page under another Page or to the root. Moving a Page under itself or one of its descendants is rejected with a clear error.
- [ ] Deleting a Page is permanent, behind a confirmation that says "N child pages will move up". Its direct children are re-parented to the deleted Page's parent (or the root) in a single transaction. If a re-parented child's slug would collide with an existing sibling, the delete is rejected with an error listing the collisions.
- [ ] The Wiki sidebar shows the Page tree, with siblings sorted alphabetically by title. `/wiki` shows the tree and a "Recently updated" list.
- [ ] REST API endpoints (OpenAPI, usable with API tokens) cover Page CRUD, move, lookup by Path, tree listing, and recently updated.
- [ ] HTTP-boundary Go tests against real SQLite cover CRUD, sibling-slug uniqueness, the reserved `-` slug, cyclic-move rejection, Path lookup, delete re-parenting, delete slug-collision rejection, and last-edited-by.
- [ ] Vitest + MSW tests cover the Wiki landing (tree plus recently updated), creating a root Page and a child Page, viewing by Path with breadcrumbs, moving via the parent picker, and the delete confirmation with the child count.
