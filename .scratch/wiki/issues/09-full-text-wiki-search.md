# 09: Full-Text Wiki Search

**What to build:** Operators can find documentation as quickly as inventory. **Pages** are indexed with SQLite FTS5 over title and body. A Wiki search screen shows ranked results with highlighted snippets and Paths, and Pages appear in the existing ⌘K global search. FTS5 was verified to work with the bundled pure-Go SQLite driver. `sqlc` can't parse FTS5 search queries, so the search query is written by hand in the repository layer. That is an established exception in this codebase. See the spec's Storage section.

**Blocked by:** 01: Pages, Tree & Paths (Tracer Bullet)

**Status:** ready-for-agent

- [ ] A migration adds an FTS5 index over Page title and body, backfilled for existing Pages and kept in sync on create, update, and delete.
- [ ] A Wiki search endpoint takes a free-text query, supports prefix matching (`trueN` finds "TrueNAS"), ranks results by relevance with title matches weighted above body matches, and returns the Page ID, title, Path, and a highlighted snippet. Malformed user input (unbalanced quotes, bare operators) doesn't produce a server error.
- [ ] Global search results include a Pages group (title, Path), and the ⌘K palette shows it and navigates to the Page.
- [ ] The Wiki has a search screen with a query box, highlighted snippets, and links to the Pages.
- [ ] HTTP-boundary Go tests cover title and body matching, prefix matching, ranking, snippet highlighting, index sync after an update and a delete, malformed input, and Pages in global search.
- [ ] Vitest + MSW tests cover the Wiki search screen and Pages in the ⌘K palette.
