# Homa

**Homa** is a lightweight, self-hosted homelab inventory, discovery, and infrastructure automation control plane packaged as a single static binary and multi-architecture Docker container with embedded SQLite and zero external service dependencies.

## What Homa Does

- **Homelab-First Inventory & IPAM**: Model hierarchical nodes (bare-metal hosts, hypervisors, VMs, LXCs, network gear), networks/VLANs/subnets, IPv4/IPv6 allocations, services, DNS records, and reverse proxy routes without heavyweight datacenter DCIM overhead.
- **Active Network & Application Discovery**: Pure-Go subnet scanning (ARP/ICMP with graceful unprivileged TCP fallback, port scanning, TLS SAN/HTTP/mDNS app fingerprinting) feeding a **Discovery Inbox** review queue so the Source of Truth stays clean while known assets receive automatic online/last-seen updates.
- **Plan & Apply Automation**: Terraform-style diff preview and explicit apply workflow (with optional per-target Auto-Sync) for **Technitium DNS** and **Caddy** (Admin API `/load`, local mounted file, or SSH/SFTP with validation and reload).
- **Single-Binary, Air-Gapped Design**: Embedded SQLite (WAL mode), embedded React SPA, self-hosted Inter + JetBrains Mono fonts, and an OpenAPI 3.1 REST API served on a single port.

## Tech Stack

- **Backend**: Go 1.26 (`CGO_ENABLED=0`), [Huma v2](https://huma.rocks/) + [Chi](https://go-chi.io/) (OpenAPI 3.1), [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite), [`sqlc`](https://sqlc.dev/), [`goose`](https://github.com/pressly/goose)
- **Frontend**: React 19, TypeScript, Vite, TanStack Router & Query, Tailwind CSS v4, shadcn/ui, Lucide icons, `openapi-typescript` + `openapi-fetch`
- **Tooling**: `Makefile`, Go 1.26 `go tool` (`tools.mod` pinning `sqlc`, `air`, `golangci-lint`), `pnpm` (via Corepack), Biome, Vitest + Testing Library + MSW

## Development

### Prerequisites

- **Go** `1.26.10+`
- **Node.js** `24+` (with Corepack for `pnpm`)
- **Make**
- **Docker** *(optional, for container builds)*

Go development tools (`sqlc`, `air`, `golangci-lint`) are pinned in `tools.mod` and executed via `go tool`, so no manual global Go tool installs are needed.

### First-Time Setup

Install frontend dependencies:

```bash
make web-install
```

### Starting the Development Server

Run the Go API and the Vite frontend dev server in two separate terminals for live reload:

**Terminal 1 — Backend API with Air live reload (`http://localhost:8080`):**

```bash
make dev-api
```

**Terminal 2 — Frontend Vite dev server (`http://localhost:5173`, proxies `/api` to `:8080`):**

```bash
make dev-web
```

Then open:

- **Web UI (hot reload):** `http://localhost:5173`
- **Interactive OpenAPI Docs:** `http://localhost:8080/api/docs`
- **OpenAPI 3.1 Spec:** `http://localhost:8080/api/openapi.json`
- **System Health:** `http://localhost:8080/api/v1/system/health`

### Running the Single Binary Locally

To build the embedded production bundle and run Homa as a single static binary:

```bash
make build
./bin/homa
```

Open `http://localhost:8080` (both the web UI and `/api/docs` are served from one port).

### Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `HOMA_ADDR` | `:8080` | HTTP listen address |
| `HOMA_DB_PATH` | `./data/homa.db` | Path to the embedded SQLite database file |
| `HOMA_MASTER_KEY` | *(required for secrets)* | 32-byte AES-256-GCM master key encoded as 64 hex chars or base64 (e.g. `openssl rand -base64 32`) |

### Common Make Targets

```bash
make help                    # List all available targets
make generate                # Regenerate sqlc Go code, OpenAPI spec, and TS API types
make test                    # Run Go HTTP/DB tests and frontend Vitest + MSW tests
make lint                    # Run golangci-lint, Biome, and TypeScript typecheck
make build                   # Build frontend and static CGO_ENABLED=0 Go binary (bin/homa)
make docker-build            # Build local Docker image (homa:local)
make docker-build-multiarch  # Build linux/amd64 + linux/arm64 container image
```

## Docker

Build and run the single-container image locally:

```bash
make docker-build
docker run --rm -p 8080:8080 -v homa-data:/data homa:local
```

### ICMP Checks (Unprivileged Ping)

ICMP **Checks** use unprivileged ICMP datagram sockets (`SOCK_DGRAM` / `IPPROTO_ICMP`) so Homa does not need root or `CAP_NET_RAW`. On Linux hosts and containers, the kernel must allow Homa's group ID via `net.ipv4.ping_group_range`:

- **Linux host:** `sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"` (persist in `/etc/sysctl.d/99-homa-icmp.conf`)
- **Docker:** pass `--sysctl net.ipv4.ping_group_range="0 2147483647"` to `docker run` (or set `sysctls: ["net.ipv4.ping_group_range=0 2147483647"]` in Compose)

If the environment blocks unprivileged ICMP sockets, ICMP Checks report an actionable error with these instructions rather than failing silently.

## Project Layout & Documentation

- `cmd/homa/` — Main binary entry point (HTTP server and `-export-openapi` CLI flag)
- `internal/db/` — Embedded SQLite setup, `goose` migrations, `sqlc` queries, and repository interfaces
- `internal/system/` — System health domain service
- `internal/api/` — Chi router, Huma v2 OpenAPI 3.1 endpoints, embedded SPA handler, and HTTP-boundary tests
- `web/` — React + Vite SPA embedded into Go via `web/embed.go`
- `docs/ui-design.md` — UI design system reference (strict `0px` corners, tonal spacing-first separation, self-hosted fonts)
- `docs/adr/` — Architecture Decision Records
