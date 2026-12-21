# miniprox Prefix Ownership and Atomic PUT Sync

Status: accepted

Homa integrates `miniprox` as a reverse-proxy **Automation Provider** using `homa-<route_id>` ID prefixes to distinguish Homa-managed routes from **Unmanaged Resources**, and applies all changes via a single atomic `PUT /api/v1/routes` call rather than per-route mutations.

## Considered Options

- **Authoritative full ownership**: Treat Homa as the sole owner of the `miniprox` route table and delete any remote route not present in Homa. Rejected because Homa's other **Automation Providers** (Technitium DNS and Caddy) preserve **Unmanaged Resources**, and silently wiping manually created routes on a shared proxy is destructive.
- **Per-route `DELETE /api/v1/routes/{id}` for deletions**: Use `DELETE` when only removing routes and `PUT` for creates/updates. Rejected because `PUT /api/v1/routes` validates, applies, persists atomically, and synchronizes TLS domains in one operation, whereas N separate `DELETE` calls trigger repeated reloads and risk partial failure.

## Consequences

- `miniprox` `Route` objects have `additionalProperties: false` and no metadata/comment field, so ownership is encoded in the route `id` (`homa-<route_id>`, which fits `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`). Changing this prefix later would orphan or misclassify existing managed routes.
- Because `PUT /api/v1/routes` replaces the entire remote configuration, Homa carries non-`homa-` routes through unchanged in every `PUT` payload and hashes the full remote `ProxyConfig` (including **Unmanaged Resources** and `version`) into `RemoteChecksum`. Any external edit to either a managed or unmanaged route between Plan and Apply marks the plan stale and blocks Apply until re-planned.
- Because `miniprox` enforces case-insensitive `host` uniqueness across all routes, a hostname collision between a desired **Proxy Route** and an **Unmanaged Resource** fails Plan explicitly rather than overwriting the unmanaged route.
