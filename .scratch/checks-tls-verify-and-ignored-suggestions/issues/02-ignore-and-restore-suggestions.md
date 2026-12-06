# 02: Ignore and restore Suggestions

**What to build:** An operator can dismiss unwanted **Suggestions** into **Ignored Suggestions** from the Checks page or any **Entity** page so review lists can be cleared, and can review or restore Ignored Suggestions from a "Show ignored" view on the Checks page.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Ignoring a **Suggestion** persists a dismissal keyed uniquely by Entity type, Entity ID, Check type, target, and DNS record type (empty when not applicable); ignoring is permanent until restored and emits no audit events, webhooks, or notifications.
- [ ] Active Suggestion lists and Entity **Health** summaries exclude Ignored Suggestions by default; a Suggestion already covered by an existing **Check** appears in neither the active nor the ignored list.
- [ ] If an Entity's target changes, the resulting Suggestion has a different key and appears as a new active Suggestion; deleting an Entity removes or stops listing its dismissals.
- [ ] `POST /api/v1/checks/suggestions/ignore` ignores a Suggestion (idempotent, returns `204`), `DELETE /api/v1/checks/suggestions/ignore` restores it (idempotent, returns `204`), and `GET /api/v1/checks/suggestions` supports an `ignored` query parameter (`false` by default, `true` for Ignored Suggestions only).
- [ ] The OpenAPI schema and generated web API client types reflect the ignore/restore endpoints and `ignored` query parameter.
- [ ] On the Checks page, each Suggestion has an Ignore action beside the create action, and a "Show ignored" toggle switches to the Ignored Suggestions list where each item has a Restore action.
- [ ] On Entity pages, each Suggestion has an Ignore action, and there is no ignored view.
- [ ] Backend tests at the HTTP boundary cover ignore, restore, idempotency, `ignored=true`/`false` filtering, changed targets, coverage by an existing Check, deleted Entities, and Entity Health summary omission; frontend tests cover Ignore, Restore, and "Show ignored" on the Checks page, plus Ignore (without an ignored view) on Entity pages.
