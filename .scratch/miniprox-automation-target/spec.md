# miniprox Reverse Proxy Automation Provider

Status: ready-for-agent

## Problem Statement

Operators running `miniprox` as their homelab reverse proxy cannot automate **Proxy Route** synchronization from Homa. Today, Homa's reverse-proxy automation supports only Caddy, forcing `miniprox` operators to manually maintain route JSON via `miniprox`'s Control-Plane API whenever Services, IP addresses, or **Proxy Routes** change in Homa.

## Solution

Add `miniprox` as a built-in reverse-proxy **Automation Provider** (`miniprox` / `"miniprox Reverse Proxy"`) in Homa's automation engine and UI. Operators can register a `miniprox` **Automation Target** with its Control-Plane `base_url` and Bearer `api_token`, test connectivity without mutating remote state, assign **Proxy Routes** to it, preview structured per-route diffs and **Unmanaged Resources** via Plan, apply changes atomically via `PUT /api/v1/routes`, and optionally enable Auto-Sync.

Homa identifies its own routes on `miniprox` using the `homa-<route_id>` ID prefix, preserving any non-`homa-` **Unmanaged Resources** unchanged across atomic `PUT` updates while blocking hostname collisions and stale plans.

## User Stories

1. As an operator, I want to select `miniprox Reverse Proxy` when creating a new **Automation Target**, so that I can manage my `miniprox` instance alongside Technitium DNS and Caddy targets.
2. As an operator, I want to configure a `miniprox` **Automation Target** with a `base_url`, optional `insecure_skip_verify` toggle, optional `timeout_seconds`, and a write-only encrypted `api_token`, so that Homa can connect securely to my homelab `miniprox` Control-Plane API.
3. As an operator, I want `api_token` to be stored encrypted at rest and always returned masked in API responses and UI forms, so that credentials are never exposed after saving.
4. As an operator, I want to edit a `miniprox` **Automation Target**'s non-secret settings without re-entering `api_token`, so that routine target updates do not require rotating or re-pasting secrets.
5. As an operator, I want to test connectivity on a `miniprox` **Automation Target** without mutating remote routes, so that I can verify reachability and Bearer token authentication before running a Plan.
6. As an operator, I want the connectivity test to report clear, actionable feedback (including visible route count on success, or distinct messages for unreachable host, `401 Unauthorized`, invalid JSON, and unexpected HTTP errors), so that I can diagnose misconfigurations quickly.
7. As an operator, I want to assign **Proxy Routes** in Homa's inventory to a `miniprox` **Automation Target**, so that Homa knows which routes belong on that proxy instance.
8. As an operator, I want to run Plan on a `miniprox` **Automation Target** to preview creates, updates, deletes, unchanged routes, external drift, and **Unmanaged Resources** before changing live traffic.
9. As an operator, I want manually created routes on `miniprox` (whose `id` does not start with `homa-`) to be listed as **Unmanaged Resources** and preserved untouched during Apply, so that Homa never wipes hand-managed routes.
10. As an operator, I want Plan to fail with a clear conflict error if a Homa **Proxy Route**'s hostname collides (case-insensitively) with an **Unmanaged Resource** on `miniprox`, so that Homa never silently overwrites a manual route or fails unexpectedly during Apply.
11. As an operator, I want Plan to map `tls_mode: auto` to `tlsEnabled: true` and `tls_mode: off` to `tlsEnabled: false`, so that standard HTTP and TLS routes work seamlessly on `miniprox`.
12. As an operator, I want Plan to fail with a clear validation error if an enabled **Proxy Route** targeting `miniprox` uses `tls_mode: internal`, `tls_mode: custom`, or non-empty `custom_directives`, so that unsupported Caddy-specific settings are never silently ignored.
13. As an operator, I want Plan to fail with a clear validation error if an enabled **Proxy Route** targeting `miniprox` has an upstream URL with embedded credentials or a non-`http(s)` scheme, so that invalid configurations are caught before Apply.
14. As an operator, I want disabled **Proxy Routes** and routes linked to a Service with no resolved upstream yet to be skipped from desired state (and removed from `miniprox` if previously deployed by Homa), matching Caddy's behavior.
15. As an operator, I want external edits to Homa-managed routes on `miniprox` (such as changing `host`, `upstreamUrl`, `tlsEnabled`, adding `stripPrefix`, or deleting a `homa-*` route) to be flagged as external drift in Plan, so that I can see when remote state diverged from Homa.
16. As an operator, I want Apply to send a single atomic `PUT /api/v1/routes` request containing all preserved **Unmanaged Resources** plus all desired Homa-managed routes while preserving `ProxyConfig.version` (defaulting to `1` when `0`), so that route changes and TLS synchronization happen atomically.
17. As an operator, I want Apply to be blocked as stale if any remote route (managed or unmanaged) or any desired Homa **Proxy Route** changed after Plan was generated, so that concurrent external edits are never clobbered.
18. As an operator, I want to enable Auto-Sync on a `miniprox` **Automation Target**, so that creating, updating, or deleting assigned **Proxy Routes** (or their linked Services/IPs) automatically plans and applies changes in the background.
19. As an operator, I want `miniprox` Plan previews in the Plan & Apply drawer to display structured per-route change rows (`hostname`, `upstream`, `TLS auto/off`) and collapsible `Unchanged` and `Unmanaged` sections without showing the Caddyfile diff viewer, so that the review UI fits `miniprox`'s API-driven model.
20. As an operator, I want the Automation Targets table to display the `miniprox` target's `base_url` endpoint and provider badge cleanly alongside Technitium DNS and Caddy targets.

## Implementation Decisions

### Provider Registration & Configuration Schema

- Register a new compiled-in **Automation Provider** with type `miniprox`, display name `"miniprox Reverse Proxy"`, category `reverse_proxy`, and `SupportsAutoSync: true` in the default provider registry.
- Configuration fields mirror Technitium DNS's HTTP provider shape:
  - `base_url` (`url`, required): HTTP or HTTPS base URL of the `miniprox` Control-Plane API.
  - `insecure_skip_verify` (`boolean`, optional, default `false`): allow self-signed TLS certificates on local homelab networks.
  - `timeout_seconds` (`number`, optional, default `10`, range `1–120`): HTTP request timeout.
- Secret fields:
  - `api_token` (single-line, required, write-only encrypted): sent as `Authorization: Bearer <token>` on `/api/v1/routes` requests.
- `ValidateConfig` validates `base_url` as an HTTP/HTTPS URL, validates optional `insecure_skip_verify` and `timeout_seconds`, and requires `api_token` to be configured.
- Sanitize all HTTP error messages so `api_token` is never leaked in logs, job output, or API responses.

### Connectivity Testing (`TestConnection`)

- Perform a read-only `GET /api/v1/routes` with `Authorization: Bearer <api_token>` and `Accept: application/json` (bounded response body read).
- Validate that the response is HTTP `200` and decodes cleanly into `ProxyConfig` (`version`, `routes`).
- Return `OK: true` with latency, endpoint host, and `routes_count` diagnostic detail on success.
- Return `OK: false` with clear messages for missing config/token, unreachable host, `401 Unauthorized` (extracting `ErrorResponse.error` when present), unexpected HTTP status, or invalid JSON.

### Desired State Rendering (`RenderDesiredState`)

- Consume the existing `reverse_proxy` inventory snapshot (`routes`) provided by the automation engine.
- Skip routes where `enabled` is `false` or `upstream` is empty (unresolved Service), matching Caddy's behavior.
- For each enabled route with a resolved upstream, validate `miniprox` constraints and return an explicit validation error if any check fails:
  - `tls_mode` must be `auto` (`tlsEnabled: true`) or `off` (`tlsEnabled: false`). Reject `internal` and `custom` with an error naming the route hostname and unsupported TLS mode.
  - `custom_directives` must be empty (trimmed). Reject non-empty `custom_directives` with an error naming the route hostname.
  - `upstream` must parse as an `http` or `https` URL with a non-empty host and no embedded userinfo/credentials (`url.User == nil`).
- Assign deterministic `miniprox` route IDs as `homa-<route_id>` (matching `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`).
- Omit `stripPrefix` in v1 (always empty / omitted via `omitempty` in JSON).
- Sort desired routes deterministically (by `id`, then `host`) and compute a canonical SHA-256 `DesiredState.Checksum` with format `"miniprox_routes"`.

### Remote State Inspection (`InspectRemoteState`)

- Call `GET /api/v1/routes` with Bearer authentication and decode `ProxyConfig` (`version` and `routes`).
- Normalize hostnames to lowercase (trimming trailing `.` if any) for comparison while preserving original fields on unmanaged routes so they round-trip untouched (including any `stripPrefix` set on unmanaged routes).
- Partition remote routes into:
  - Homa-managed remote routes: `id` starts with `homa-`.
  - **Unmanaged Resources**: `id` does not start with `homa-`.
- Compute `RemoteState.Checksum` over the canonical representation of the **entire** remote `ProxyConfig` (version + all managed routes + all unmanaged routes). This guarantees Homa's pre-apply freshness check detects external changes to either managed or unmanaged routes between Plan and Apply.
- Store remote `version` in `RemoteState.Metadata` so Plan and Apply preserve it (defaulting to `1` if remote `version == 0`).

### Plan Calculation (`ComputePlan`)

- Check for case-insensitive `host` collisions between any desired Homa route and any remote **Unmanaged Resource**. If any collision exists, fail `ComputePlan` with an explicit error identifying the colliding hostname and unmanaged route ID.
- Match desired routes against Homa-managed remote routes (`id` starting with `homa-`) primarily by `id` (which cleanly handles hostname renames as an `update`), falling back to case-insensitive `host` match among remaining Homa-managed routes.
- Compare matched pairs on `host` (case-insensitive), `upstreamUrl`, `tlsEnabled`, and `stripPrefix` (expected empty on managed routes):
  - Equal → `ActionNoOp`.
  - Different → `ActionUpdate`, marking `ExternalDrift: true` when the remote route differs from `last_applied` (or when `stripPrefix` was added externally).
- Unmatched desired routes → `ActionCreate`, marking `ExternalDrift: true` if that `route_id` existed in `last_applied` (externally deleted on `miniprox`).
- Unmatched Homa-managed remote routes (`homa-*`) → `ActionDelete`.
- All non-`homa-` remote routes → `PlanResult.Unmanaged` (`ActionUnmanaged`), never triggering `HasChanges` or `HasDrift`.
- Populate `ResourceChange` with `ResourceType: "proxy_route"`, `ResourceKey` set to the route hostname (or `id` when renamed), and `Before`/`After` maps containing `route_id`, `miniprox_id`, `hostname`, `upstream`, `tls_mode` (`"auto"` / `"off"`), and `strip_prefix` (if present on remote) so existing UI diff rows render consistently.
- Omit `UnifiedDiff` and `RenderedDocument` so `PlanApplyDrawer` renders structured diffs only (no Caddyfile diff viewer).
- Carry the exact target `version` and preserved **Unmanaged Resources** in the plan data (or reconstruct deterministically from `PlanResult` during Apply, validated by `RemoteChecksum`) so `ApplyPlan` builds the exact merged `ProxyConfig` reviewed by the operator.

### Atomic Apply Execution (`ApplyPlan`)

- When there are no actionable changes, emit an info progress event and return immediately without calling `PUT /api/v1/routes`.
- Otherwise, construct the merged `ProxyConfig`:
  - `version`: remote `version` if `> 0`, else `1`.
  - `routes`: all preserved **Unmanaged Resources** (with their original `id`, `host`, `upstreamUrl`, `tlsEnabled`, and optional `stripPrefix`) plus all desired Homa-managed routes (created, updated, and unchanged no-op managed routes, excluding deleted routes), sorted deterministically.
- Execute a single `PUT /api/v1/routes` request with `Content-Type: application/json` and Bearer authentication.
- Emit progress events before and after the `PUT`, and parse `ErrorResponse.error` on `400`, `401`, `413`, `500`, or `502` failures.
- After `ApplyPlan` succeeds, Homa's existing engine post-apply hook re-inspects remote state, updates target state and `last_applied`, and sets `sync_status = ok`.

### Frontend UI

- Add `miniprox` to the frontend provider types, provider options (`"miniprox Reverse Proxy"`), and endpoint formatter (displaying `config.base_url`).
- Update the Automation Target Form Drawer to support `miniprox`:
  - Render `base_url`, `insecure_skip_verify`, `timeout_seconds`, and write-only masked `api_token` fields (matching Technitium DNS's form layout and adhering to Homa's sharp, spacing-first UI design language).
  - Support creating and editing `miniprox` targets while preserving existing `api_token` when left blank on edit.
- Keep `PlanApplyDrawer` displaying structured `proxy_route` rows and collapsible `Unchanged` / `Unmanaged` sections for `miniprox` targets (no `CaddyfileDiffViewer` since `unified_diff` / `rendered_document` are omitted).
- Regenerate OpenAPI spec and frontend API TypeScript schema if any API enum/doc annotations change.

### Domain Documentation

- `GLOSSARY.md` defines **Automation Provider**, **Automation Target**, **Proxy Route**, and **Unmanaged Resource** under `## Automation`.
- `ADR-0005` records the `homa-<route_id>` prefix ownership and atomic `PUT /api/v1/routes` sync decision.

## Testing Decisions

Tests should exercise external behavior through Homa's existing highest-level test seams rather than testing internal helpers in isolation:

- **Backend full-stack HTTP API integration seam** (prior art: existing Technitium DNS and Caddy Plan & Apply API test suites):
  - Run the real Homa HTTP API, SQLite database, encrypted secrets vault, inventory service, automation service (`DefaultRegistry`), and job runner against an in-process `httptest.Server` fake `miniprox` Control-Plane API implementing `GET /api/v1/routes` and `PUT /api/v1/routes` (with Bearer auth enforcement, case-insensitive host uniqueness validation, and injectable `400`/`401`/`413`/`500`/`502` errors).
  - Verify:
    - Provider catalog lists `miniprox` (`reverse_proxy`, `supports_auto_sync: true`).
    - Target CRUD, validation (`base_url`, required `api_token`), secret encryption/masking, and editing config without re-entering `api_token`.
    - `TestConnection` success (reporting route count), invalid Bearer token (`401`), unreachable endpoint, and non-JSON/error responses without mutating remote state.
    - Plan & Apply full lifecycle: initial create, no-op re-plan, update (upstream change, TLS `auto` ↔ `off`, hostname rename), disable/delete removal, and verifying single atomic `PUT /api/v1/routes` preserving `version` (including defaulting `0` → `1`).
    - Preservation of non-`homa-` **Unmanaged Resources** (including their `stripPrefix`) across creates, updates, and deletes, and ensuring they appear in `plan.unmanaged` without setting `has_changes` or `has_drift`.
    - Hostname collision (case-insensitive) between a desired Homa route and an unmanaged remote route fails Plan explicitly.
    - Validation failures during Plan for `tls_mode: internal`, `tls_mode: custom`, non-empty `custom_directives`, embedded upstream credentials, and non-`http(s)` upstreams; skipping disabled and unresolved-Service routes.
    - External drift detection when a `homa-*` route is modified (including externally adding `stripPrefix`) or deleted directly on `miniprox`.
    - Stale-plan rejection when either a Homa route, a remote managed route, or a remote unmanaged route changes between Plan and Apply.
    - Apply failure handling (`400`, `413`, `502`) marking plan failed and target `sync_status = error` with surfaced error details.
    - Auto-Sync triggered automatically when assigned **Proxy Routes** are created, updated, or deleted.
- **Frontend UI integration seam** (prior art: existing Automation Targets and Plan & Apply UI test suites using React Testing Library + MSW):
  - Creating and editing a `miniprox` **Automation Target** in the Target Form Drawer (validating `base_url` and masked `api_token`), displaying `base_url` in the targets table, and triggering connectivity test.
  - Rendering a `miniprox` plan in `PlanApplyDrawer` with structured `proxy_route` create/update/delete rows, drift badge, collapsible `Unchanged` and `Unmanaged` sections, and confirming the Caddyfile diff viewer is not rendered.

## Out of Scope

- Adding a `strip_prefix` field to Homa's shared **Proxy Route** database schema, API, or form UI (deferred beyond v1).
- Network discovery fingerprinting for `miniprox` instances.
- Scraping or surfacing `miniprox`'s `/metrics` Prometheus endpoint or `/healthz` as automatic monitoring **Checks**.
- Using `DELETE /api/v1/routes/{id}` for incremental deletion instead of atomic `PUT /api/v1/routes`.
- Adopting or taking ownership of pre-existing unmanaged `miniprox` routes.

## Further Notes

- `miniprox` enforces a 1 MiB request body limit (`413 Payload Too Large`) on `PUT /api/v1/routes`; surfacing the JSON `error` message from `ErrorResponse` ensures operators get clear diagnostics if a deployment ever approaches that limit.
- Existing **Proxy Route** uniqueness in Homa (`(target_id, LOWER(hostname))`) already aligns with `miniprox`'s case-insensitive `host` uniqueness among Homa-managed routes; the provider's collision check covers the remaining boundary between Homa-managed routes and **Unmanaged Resources**.
