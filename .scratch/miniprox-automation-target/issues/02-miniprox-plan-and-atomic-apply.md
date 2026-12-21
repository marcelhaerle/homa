# 02: miniprox Plan & Atomic Apply for Managed Proxy Routes

**What to build:** Enable operators to assign **Proxy Routes** to a `miniprox` **Automation Target**, run Plan to validate constraints and preview structured per-route diffs in the Plan & Apply drawer (without the Caddyfile diff viewer), apply changes atomically via a single `PUT /api/v1/routes` request, and run Auto-Sync when assigned **Proxy Routes** change.

**Blocked by:** 01 (Register miniprox Automation Target with Connectivity Test and Target UI)

**Status:** ready-for-agent

- [ ] Implement `RenderDesiredState` consuming the `reverse_proxy` inventory snapshot: skip disabled **Proxy Routes** and routes whose linked Service has no resolved upstream yet, assign deterministic `miniprox` route IDs as `homa-<route_id>`, omit `stripPrefix`, map `tls_mode: auto` → `tlsEnabled: true` and `tls_mode: off` → `tlsEnabled: false`, and compute a canonical `DesiredState.Checksum` (`miniprox_routes`).
- [ ] Fail Plan with clear, actionable validation errors when an enabled **Proxy Route** assigned to a `miniprox` target uses `tls_mode: internal` or `tls_mode: custom`, has non-empty `custom_directives`, or has a non-`http(s)` or credential-bearing `upstreamUrl`.
- [ ] Implement `InspectRemoteState` calling `GET /api/v1/routes` with Bearer authentication, normalizing hostnames for comparison, preserving remote `version` in metadata, and computing `RemoteState.Checksum` over the entire remote `ProxyConfig` (version and all routes).
- [ ] Implement `ComputePlan` comparing desired routes against Homa-managed (`homa-*`) remote routes — matching by `id` first (handling hostname renames as `update`) and falling back to case-insensitive `host` — producing structured `proxy_route` changes (`create`, `update`, `delete`, `no_op`) with `hostname`, `upstream`, and `tls_mode` (`auto`/`off`) and omitting `unified_diff` and `rendered_document`.
- [ ] Implement `ApplyPlan` to skip mutation when there are no actionable changes, and otherwise send a single atomic `PUT /api/v1/routes` containing the desired Homa-managed routes while preserving remote `version` (defaulting to `1` if `0`), emitting progress events and surfacing `ErrorResponse.error` on `400`, `401`, `413`, `500`, or `502` responses (marking the plan failed and target sync status error).
- [ ] Verify Auto-Sync automatically plans and applies changes when **Proxy Routes** assigned to an enabled `miniprox` target with Auto-Sync turned on are created, updated, or deleted.
- [ ] Verify end-to-end via full-stack HTTP API integration tests (create, no-op re-plan, update/rename, disable/delete, validation errors, version preservation, API error handling, Auto-Sync) and `PlanApplyDrawer` React + MSW tests confirming structured `proxy_route` diff rows render without the Caddyfile diff viewer.
