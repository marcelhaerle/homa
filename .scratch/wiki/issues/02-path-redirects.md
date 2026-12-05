# 02: Path Redirects

**What to build:** Bookmarks and external links to Wiki **Pages** keep working after restructuring. When a Page's slug or parent changes, Homa remembers the old **Path** of that Page *and of every descendant* (their Paths change too) and redirects old Paths to the Page's current Path. A Page that is later created or moved onto a redirected Path takes it over, so redirects never block using a Path.

**Blocked by:** 01: Pages, Tree & Paths (Tracer Bullet)

**Status:** ready-for-agent

- [x] Renaming a Page's slug records a redirect from its old Path, and from the old Paths of all its descendants, to the respective Page.
- [x] Moving a Page to a new parent (or to the root) does the same for the Page and its whole subtree.
- [x] Path lookup that misses a live Page falls back to redirects. The API returns the target Page together with its canonical Path, and the SPA replaces the URL with the canonical Path.
- [x] Creating or moving a Page onto a Path that has a redirect removes that redirect, so the live Page wins.
- [x] Redirect chains resolve: after several renames, every historical Path still reaches the Page in one hop.
- [x] Deleting a Page removes the redirects that point at it. Old Paths then show the normal not-found state.
- [x] HTTP-boundary Go tests cover redirects after a rename, after a move, and after an ancestor move (descendants included), takeover by a new Page, repeated renames, and cleanup on delete.
- [x] Vitest + MSW tests cover visiting an old Path and landing on the canonical URL.
