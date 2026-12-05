# 10: Tags on Pages

**What to build:** Operators can group documentation across the tree with the same **Tags** they already use on Entities. Tags can be assigned to and removed from **Pages**, are shown on the Page, and can filter the Wiki tree and the "Recently updated" list.

**Blocked by:** 01: Pages, Tree & Paths (Tracer Bullet)

**Status:** ready-for-agent

- [x] Pages reuse the existing shared Tag model and Entity–tag assignments, with Pages as a new tagged type. No separate tag system.
- [x] The Page edit screen allows assigning and removing Tags. The Page view shows them as tag chips.
- [x] The Wiki tree and "Recently updated" list can be filtered by one or more Tags. Filtering the tree keeps the ancestors of matching Pages visible so the hierarchy stays readable.
- [x] Deleting a Tag removes it from Pages as it does from Entities. Deleting a Page removes its Tag assignments.
- [x] REST API supports setting Tags on Pages and filtering Page listings by Tag.
- [x] HTTP-boundary Go tests cover assigning and removing Tags, filtering by Tag, and cleanup when a Tag or Page is deleted.
- [x] Vitest + MSW tests cover tagging a Page and filtering the tree by Tag.
