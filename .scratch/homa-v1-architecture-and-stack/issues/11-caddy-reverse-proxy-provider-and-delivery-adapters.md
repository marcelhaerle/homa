# 11: Caddy Reverse Proxy Provider & Delivery Adapters

**What to build:** Automated Caddy reverse proxy management plugged into the Plan & Apply engine. Homa renders clean, deterministic Caddyfile snippets from managed Reverse Proxy Routes—preserving custom operator Caddy directives via `import`—computes diffs during Plan, and delivers updates through the operator's chosen adapter: Caddy Admin API (`/load`), atomic local mounted file write (+ optional reload), or SSH/SFTP upload with remote `caddy validate` and `caddy reload`.

**Blocked by:** 10: Plan & Apply Engine + Technitium DNS Provider

**Status:** ready-for-agent

- [x] Homa deterministically renders managed Reverse Proxy Routes (domain, upstream service/URL, TLS settings, custom per-route directives, enabled state) into clean Caddyfile configuration snippets without clobbering user-owned directives outside Homa's imported block/file.
- [x] Running **Plan** on a Caddy target compares the newly rendered Caddyfile against the currently deployed managed state and presents a clear line-by-line diff (plus drift warnings if the remote managed file/config changed externally).
- [x] The **Caddy Admin API adapter** validates/pushes rendered configuration via Caddy's HTTP Admin API (`/load` with `text/caddyfile`) using encrypted credentials/TLS settings as configured.
- [x] The **Local File adapter** writes the rendered `.caddy` snippet atomically to a configured mounted path (temp file + rename) and optionally triggers a configured reload command/endpoint, rolling back or surfacing errors cleanly on failure.
- [x] The **SSH/SFTP adapter** connects via Go's native SSH client using encrypted SSH keys/credentials, uploads the rendered `.caddy` snippet atomically, executes `caddy validate` before `caddy reload`, and aborts without disrupting Caddy if validation fails.
- [x] HTTP-boundary Go tests verify deterministic Caddyfile rendering, Plan diffing, drift detection, and Apply across all three delivery adapters using a fake Caddy Admin `httptest.Server`, temporary directories, and an in-process Go test SSH server; frontend Vitest + MSW tests verify Caddy adapter selection UI and Caddyfile Plan diff preview.
