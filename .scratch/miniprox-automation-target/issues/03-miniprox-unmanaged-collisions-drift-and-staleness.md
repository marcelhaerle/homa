# 03: Unmanaged Resource Preservation, Hostname Collisions, Drift & Stale-Plan Protection

**What to build:** Complete the ADR-0005 safety and co-existence guarantees for `miniprox` **Automation Targets** so manually created remote routes are preserved untouched, hostname collisions with **Unmanaged Resources** are rejected before Apply, external modifications to Homa-managed routes are surfaced as drift, and concurrent edits between Plan and Apply block stale applies.

**Blocked by:** 02 (miniprox Plan & Atomic Apply for Managed Proxy Routes)

**Status:** ready-for-agent

- [ ] Partition remote routes whose `id` does not start with `homa-` as **Unmanaged Resources** in `PlanResult.Unmanaged` without setting `HasChanges` or `HasDrift`, and carry them through verbatim (preserving original `id`, `host`, `upstreamUrl`, `tlsEnabled`, and optional `stripPrefix`) in every atomic `PUT /api/v1/routes` payload across creates, updates, and deletes.
- [ ] Detect case-insensitive `host` collisions between any desired Homa **Proxy Route** and any remote **Unmanaged Resource**, failing `ComputePlan` with an explicit conflict error naming the colliding hostname and unmanaged route ID.
- [ ] Detect external drift (`ExternalDrift: true`) when a `homa-*` remote route diverges from `last_applied` (including externally changed `host`, `upstreamUrl`, `tlsEnabled`, externally added `stripPrefix`, or external deletion of a previously applied `homa-*` route).
- [ ] Ensure stale-plan protection rejects Apply whenever desired Homa **Proxy Routes**, remote Homa-managed routes, or remote **Unmanaged Resources** change after a Plan snapshot was generated.
- [ ] Verify end-to-end via full-stack HTTP API integration tests (unmanaged preservation with `stripPrefix`, host collision failure, managed drift detection, stale-plan rejection on both managed and unmanaged external edits) and `PlanApplyDrawer` React + MSW tests confirming collapsible `Unmanaged` entries and `DRIFT` indicators render cleanly.
