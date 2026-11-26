# Homa v1 — Homelab Inventory, Discovery & Infrastructure Automation

Status: ready-for-agent

## Problem Statement

Homelab operators struggle to keep an accurate picture of what is running on their networks and to keep infrastructure configuration in sync with that reality. Enterprise DCIM/IPAM tools like NetBox are heavyweight to operate (requiring PostgreSQL, Redis, workers, and enterprise datacenter modeling like racks, cabling, and power feeds) and act only as passive documentation—forcing operators to manually duplicate changes into DNS servers (like Technitium DNS) and reverse proxies (like Caddy). Conversely, ad-hoc scripts, spreadsheets, and manual config files drift rapidly as VMs, LXCs, containers, and services are created, moved, or decommissioned.

## Solution

Homa is a lightweight, homelab-focused Source of Truth and automation control plane packaged as a single multi-architecture Docker container with embedded SQLite and zero external service dependencies. It combines:

1. **Homelab-first Inventory & IPAM**: Model hierarchical nodes (bare-metal hosts down to VMs, LXCs, and network gear), networks/VLANs/subnets/IP allocations, services/apps, DNS records, and reverse proxy routes—without enterprise datacenter bloat.
2. **Active Network & Application Discovery**: Scan local subnets using a pure-Go scanner to detect devices, open ports, and homelab applications. Newly discovered assets land in a Discovery Inbox review queue for promotion, merging, or ignoring so the Source of Truth stays clean, while known assets automatically receive online/last-seen updates.
3. **Plan & Apply Infrastructure Automation**: Reconcile desired inventory state against live targets like Technitium DNS and Caddy using a Terraform-style diff preview and explicit apply flow (with optional per-target auto-sync), drift detection, and live streaming logs.

## User Stories

### Deployment & Operations

1. As a homelab operator, I want to deploy Homa as a single Docker container with embedded SQLite and no external database or Redis dependency, so that running my inventory tool does not add operational burden to my lab.
2. As a homelab operator running Raspberry Pis or ARM servers, I want multi-architecture container images (`linux/amd64` and `linux/arm64`), so that Homa runs natively on any host in my lab.
3. As a homelab operator, I want all application state stored cleanly in SQLite (with automatic schema migrations on startup), so that backing up and restoring Homa is as simple as copying a single data volume.
4. As a homelab operator, I want the frontend web UI served directly from the single Go binary, so that I only expose one HTTP port behind my reverse proxy.

### Authentication, Security & Secrets

5. As a homelab operator, I want to create an initial local administrator account on first launch and sign in with email/password, so that my inventory and automation controls are protected out of the box.
6. As a homelab operator using an identity provider (Pocket ID, Authentik, or Authelia), I want to authenticate via OIDC or trusted forward-auth headers, so that Homa integrates seamlessly with my homelab SSO.
7. As a homelab operator automating workflows via scripts or CLI, I want to create and revoke scoped API tokens, so that external tools can interact with Homa's REST API securely.
8. As a homelab operator configuring providers like Technitium DNS or Caddy over SSH, I want provider API tokens and SSH private keys encrypted at rest in SQLite using a master key supplied via environment variable, so that database backups do not expose plaintext credentials.
9. As a homelab operator, I want secrets to be write-only or masked after saving in the UI and API responses, so that sensitive credentials cannot be accidentally leaked on screen.

### Inventory & IPAM

10. As a homelab operator, I want to manage hierarchical Nodes (bare-metal servers, hypervisors, VMs, LXCs, routers, switches, IoT devices) with parent-child relationships (e.g. a Proxmox host owning multiple VMs and LXCs), so that my inventory reflects how my lab is actually structured.
11. As a homelab operator, I want to manage Networks, VLANs, and CIDR Subnets with IPAM tracking (allocations, MAC addresses, static reservations, gateway/DHCP range metadata, and utilization summaries), so that I never assign duplicate IP addresses.
12. As a homelab operator, I want Homa to validate IP addresses and CIDR allocations automatically (including IPv4 and IPv6) and suggest the next available IP in a subnet, so that provisioning a new host or VM is fast and error-free.
13. As a homelab operator, I want to record Services/Applications running on a node (name, port, protocol, URL, status, app type/fingerprint, and linked IP), so that I have a searchable directory of every service in my lab.
14. As a homelab operator, I want to manage DNS Zones and Records (A, AAAA, CNAME, TXT, SRV, etc.) linked directly to inventory IPs or services, so that changing a node's IP automatically highlights which DNS records need updating.
15. As a homelab operator, I want to define Reverse Proxy Routes mapping external/internal domains to upstream services (including TLS preferences and custom proxy directives/snippets), so that my proxy configuration stays tied to the services it exposes.
16. As a homelab operator, I want to attach Tags and Markdown Notes to any inventory entity (nodes, subnets, services, DNS records, proxy routes), so that I can organize and document homelab quirks alongside the live data.
17. As a homelab operator, I want fast, NetBox-style data tables with multi-column filtering, sorting, pagination, and global search across all entities, so that I can locate any host, IP, port, or domain in seconds.
18. As a homelab operator, I want a clean dark-mode-first web interface with light mode support, so that the UI is comfortable to work in during late-night homelab sessions.

### Network & Application Scanning and Discovery Inbox

19. As a homelab operator, I want to configure scan profiles targeting specific subnets/CIDRs on demand or on a recurring cron schedule, so that Homa periodically checks my network for changes.
20. As a homelab operator, I want Homa's pure-Go scanner to discover live hosts via ARP/ICMP (with graceful fallback to TCP connect scanning when running without `CAP_NET_RAW`), scan configured ports, and fingerprint common homelab applications via HTTP headers, HTML titles, TLS certificate SANs, mDNS, and service banners, so that scanning works reliably in a tiny container without external binaries.
21. As a homelab operator, I want newly discovered devices, IPs, ports, and applications staged in a Discovery Inbox rather than auto-mutating my inventory, so that transient devices or noisy scans never pollute my Source of Truth or trigger unintended automation.
22. As a homelab operator, I want to promote a Discovery Inbox item into a new Node or Service, merge it into an existing Node/Service, or mark it as ignored (so it does not reappear on future scans), so that triaging network discoveries is quick and clean.
23. As a homelab operator, I want scans to automatically update last-seen timestamps and online/offline telemetry for already-managed nodes and services, so that I can immediately spot downed hosts or stale inventory entries.
24. As a homelab operator, I want to watch live scan progress and findings stream in real time in the UI, so that I know what the scanner is doing without refreshing the page.

### Automation Engine (Plan & Apply — Technitium DNS & Caddy)

25. As a homelab operator, I want to configure one or more Automation Targets (such as a Technitium DNS server or a Caddy reverse proxy instance) with connection settings and encrypted credentials, and test connectivity before using them, so that misconfigurations are caught early.
26. As a homelab operator, I want to run a **Plan** against a target that fetches live remote state, compares it against Homa's desired state, and presents a clear Terraform-style diff (creates, updates, deletes, and external drift), so that I can review exact changes before anything is modified.
27. As a homelab operator, I want to explicitly **Apply** a reviewed plan and stream step-by-step execution logs in real time, so that changes are deployed safely with full visibility.
28. As a homelab operator, I want an optional per-target **Auto-Sync** toggle, so that low-risk targets (like internal lab DNS) can apply automatically when desired state changes while sensitive targets still require manual Plan & Apply confirmation.
29. As a homelab operator, I want Homa to manage Technitium DNS records in configured zones via Technitium's HTTP REST API while leaving unmanaged records untouched (or clearly surfaced as drift/unmanaged), so that Homa cooperates safely with existing DNS entries.
30. As a homelab operator, I want Homa to render clean, deterministic Caddyfile snippets for managed reverse proxy routes and deliver them via my choice of adapter—Caddy Admin API (`/load`), writing to a locally mounted volume file, or deploying over SSH/SFTP and triggering `caddy reload`—while preserving my custom Caddy directives via `import`, so that Homa fits however I run Caddy.
31. As a homelab operator, I want a persistent audit history of every Plan, Apply, and Scan run (who triggered it, diff snapshot, logs, outcome, and timestamps), so that I can troubleshoot failures and track infrastructure changes over time.
32. As a homelab operator, I want to configure outgoing webhooks for key events (discovery findings, plan drift detected, apply succeeded/failed), so that I can send alerts to tools like ntfy, Discord, or Gotify.

### API & Extensibility

33. As a homelab operator or contributor, I want a documented OpenAPI 3.1 REST API (with built-in interactive API docs) covering all inventory, discovery, and automation operations, so that I can script against Homa or build external tooling easily.
34. As a contributor, I want automation providers and discovery collectors built behind clean Go interfaces in an in-binary registry, so that adding new providers (e.g. Cloudflare DNS, Pi-hole, Traefik, Proxmox, Docker) follows a clear, strongly-typed pattern.

## Implementation Decisions

### Overall Architecture & Runtime

- **Single-Binary Deployment**: Go 1.26 backend embedding the compiled React + Vite TypeScript SPA via Go's `embed` mechanism, compiled with `CGO_ENABLED=0` and packaged into a minimal multi-stage multi-arch Docker image (`linux/amd64`, `linux/arm64`).
- **Repository Layout**: Single repository with the Go module at the root and the Vite frontend workspace in a dedicated subdirectory, orchestrated via a root `Makefile` using Go 1.26 `go tool` directives for pinned Go dev tools (e.g., `sqlc`, `air`) and `pnpm` (via Node 24 Corepack) for the frontend.
- **Code Quality Tooling**: `golangci-lint` for Go, and **Biome** + **Vitest** for TypeScript/React.

### Backend Modules & Boundaries

- **API & Contract Layer**: Built with **Huma v2** mounted on **Chi**. Go request/response structs serve as the single source of truth for validation, HTTP serialization, and automatic OpenAPI 3.1 spec + interactive documentation generation. The frontend generates a strictly typed client from this OpenAPI spec using `openapi-typescript` and `openapi-fetch`.
- **Persistence Layer**: Pure-Go SQLite via **`modernc.org/sqlite`** (WAL mode, foreign keys enabled, configured busy timeout) queried via **`sqlc`** and migrated automatically on startup via embedded **`goose`** migrations. All database access sits behind clean Go repository interfaces so a PostgreSQL implementation can be introduced later without altering domain services.
- **IPAM & Networking Domain Service**: Uses Go's standard library `net/netip` for IPv4/IPv6 address and CIDR prefix math (containment checks, overlap detection, next-free-IP calculation, utilization statistics).
- **Inventory Domain Model (v1)**:
  - **Nodes**: Hierarchical (`parent_node_id`), typed (bare-metal, VM, LXC, network device, appliance, other), with status, online/last-seen telemetry, tags, and notes.
  - **Networks / Subnets**: VLAN ID, CIDR prefix, gateway, optional DHCP range bounds, description, tags.
  - **IP Allocations**: Address, MAC address, subnet reference, optional node assignment, allocation type (static, DHCP, reserved, VIP), online/last-seen telemetry.
  - **Services**: Name, node/IP linkage, port, transport protocol, URL/path, detected application signature, status, tags, notes.
  - **DNS Zones & Records**: Managed zones linked to DNS automation targets, records with type/name/value/TTL, optional link to an IP allocation or service, ownership/managed tracking.
  - **Reverse Proxy Routes**: Domain/hostname, linked upstream service or explicit upstream URL, target Caddy instance reference, TLS mode, optional custom Caddy directive snippet, enabled flag.
  - **Tags & Audit/Job History**: Shared tagging across core entities plus persisted job runs, plan diffs, and apply logs.
- **Secrets & Authentication Module**:
  - Supports local username/email + password (Argon2id hashing), session cookies, revocable API bearer tokens (stored hashed), OIDC authorization-code login, and configurable trusted Forward-Auth HTTP headers (with explicit trusted-proxy CIDR configuration).
  - Provider secrets (API tokens, SSH keys, passphrases) are encrypted at rest in SQLite using **AES-256-GCM** with a master key loaded from environment configuration.
- **Job Runner, Scheduler & Realtime Streaming Module**:
  - In-process Go worker pool and cron scheduler backed by SQLite job/run tables (no Redis or external broker). On startup, any runs left in a `running` state from an unclean shutdown are transitioned cleanly to `interrupted`.
  - Live execution progress and log lines for scans and Plan/Apply runs are broadcast to connected browsers via **Server-Sent Events (SSE)**.
- **Automation Provider Framework**:
  - Compiled-in Go provider registry with clear interfaces separating **Desired State Rendering**, **Remote State Inspection**, **Diff/Plan Calculation**, and **Apply Execution** (returning structured per-resource diffs and streaming progress events).
  - **Technitium DNS Provider**: Integrates with Technitium's HTTP API to inspect managed zones, compute diffs for managed records without clobbering unmanaged records, and apply additions/updates/deletions.
  - **Caddy Provider**: Renders deterministic Caddyfile snippets from managed Reverse Proxy Routes and delegates delivery to one of three pluggable delivery adapters:
    1. **Caddy Admin API adapter** (`POST /load` with Caddyfile content type or managed config endpoint).
    2. **Local File adapter** (atomic write to a mounted snippet path plus optional reload command/signal).
    3. **SSH/SFTP adapter** (using `golang.org/x/crypto/ssh` to upload the generated snippet atomically and execute `caddy validate` + `caddy reload`).
  - **Webhooks**: Asynchronous outgoing HTTP webhook dispatcher triggered on discovery, drift, and apply lifecycle events.
- **Scanner & Discovery Module**:
  - Defined behind a **Discovery Provider** interface so future API-based collectors (Docker, Proxmox, UniFi) and remote Go VLAN agents plug into the exact same Discovery Inbox pipeline.
  - Built-in **Pure-Go Active Scanner**: Performs ARP/ICMP host discovery when network capabilities allow, automatically falling back to concurrent TCP connect probes when unprivileged; probes configured port sets; extracts hostnames (reverse DNS/mDNS), TLS certificate SANs, and HTTP titles/headers/favicons to fingerprint common homelab applications.
  - **Discovery Inbox Pipeline**: Reconciles raw scan findings against existing inventory by MAC/IP/port—updating `last_seen` and online state for known assets and creating/updating pending Inbox records for unknown or ignored-check assets.

### Frontend Architecture

- **Framework & Routing**: **React + TypeScript + Vite** with **TanStack Router** (type-safe routes), **TanStack Query** (server state, caching, optimistic updates, SSE-triggered invalidation), and **TanStack Table** (sortable/filterable/paginated inventory & IPAM grids).
- **UI System & Design Language**: **Tailwind CSS v4 + shadcn/ui + Lucide icons** (`1.5px` stroke), dark-mode-first cool-slate/zinc palette with light-mode toggle, single restrained steel-blue primary accent, and muted semantic colors reserved strictly for status and diffs. Strictly **`0px` corner radius everywhere** (including buttons, inputs, drawers, tags, toggle switches, utilization bars, and `6px` square status indicators). Visual hierarchy relies on 2–3 subtle tonal surface steps and generous macro-spacing (`24–32px`) rather than boxed cards or vertical gridlines, with compact-readable `36–40px` fluid table rows. Self-hosted **Inter** (`tabular-nums`) and **JetBrains Mono** bundled into the binary for air-gapped homelab legibility. Desktop-first shell with a slim collapsible left sidebar, minimal top utility bar (breadcrumbs, `⌘K` search, active job indicator), right-hand slide-over drawers for contextual create/edit/triage/Plan-Apply flows, and fast `100–150ms` utilitarian transitions.
- **Key Views**: Dashboard (health, IPAM utilization, pending inbox count, drift alerts), Inventory views (Nodes tree/table, Networks/IPAM grid, Services, DNS, Reverse Proxy Routes), Discovery Inbox triage view, Automation Targets + Plan/Diff/Apply review drawer with live SSE log viewer, Job History, and Settings (Auth/OIDC, API Tokens, Webhooks).

## Testing Decisions

### Philosophy — What Makes a Good Test

- Tests must verify **external observable behavior** through high-level public boundaries, never internal implementation details, private helper methods, or internal React state/hooks.
- Prefer real in-process components (real HTTP router, real services, real SQLite with real migrations) over mocks; only substitute fakes at true **process or network edges**.
- Every bug fix or new capability should be accompanied by an automated test that fails before the fix/feature and passes after.

### Testing Seams & Modules Covered

1. **Primary Backend Seam — Full HTTP / OpenAPI Boundary**:
   - Boot the real Huma v2 + Chi HTTP handler wired to real domain services, real `sqlc` repositories, real `goose` migrations on an in-memory SQLite database, real AES-256-GCM secret encryption, and the real in-process job runner + SSE stream.
   - Only external process/network boundaries are faked at the edge:
     - **Technitium DNS API**, **Caddy Admin API**, and **OIDC Provider**: simulated via local `httptest.Server` test doubles.
     - **Caddy Local File & SSH/SFTP Delivery**: tested against temporary directories and an in-process Go test SSH server.
     - **Network Scanner Edge**: tested via a thin probe/network-edge interface plus loopback TCP/HTTP/TLS test listeners so scanning, fingerprinting, Discovery Inbox staging, promotion/merging/ignoring, and known-asset telemetry updates run deterministically without `CAP_NET_RAW` or a real LAN.
   - Modules exercised through this seam: Auth/OIDC/Forward-Auth/API tokens, Secrets encryption, Nodes/Networks/IPAM/Services/DNS/Proxy CRUD & validation, Scanner & Discovery Inbox workflow, Plan/Diff/Apply & drift detection for Technitium and Caddy, Scheduler/Jobs, SSE event streaming, and outgoing Webhooks.

2. **Secondary Frontend Seam — Rendered UI Boundary (Vitest + Testing Library + MSW)**:
   - Exercise user-facing screens and workflows (inventory tables/filtering, IPAM allocation flows, Discovery Inbox promote/merge/ignore actions, Automation Plan diff preview and Apply confirmation) by rendering pages/features against MSW HTTP handlers typed from the generated OpenAPI schema.
   - Later, once packaging is in place, add thin full-stack smoke tests against the compiled single Go binary backed by a temporary SQLite file.

### Prior Art

- This is a greenfield repository; there are no existing test suites yet. The HTTP-boundary Go test harness and MSW-backed Vitest setup defined above will serve as the foundational testing pattern for all future features and providers.

## Out of Scope

- **Enterprise Physical DCIM**: Racks, U-positions, patch panels, power feeds/PDUs, physical cabling, and circuits are out of scope for v1.
- **PostgreSQL Runtime Support in v1**: Repository interfaces keep the door open for PostgreSQL later, but v1 ships and tests only the embedded SQLite backend.
- **External Plugin Runtime**: Dynamic third-party plugins (e.g., HashiCorp `go-plugin`, gRPC plugins, or WASM runtimes) are out of scope; v1 uses compiled-in Go provider interfaces.
- **Remote Multi-VLAN Scanner Agents & Platform API Collectors**: The Discovery Provider interface is designed to support them, but shipping a standalone remote agent binary and Docker/Proxmox/UniFi API collectors is deferred beyond v1.
- **External `nmap` / `arp-scan` Wrapping**: Active scanning in v1 is pure-Go only; optional external scanner wrappers are out of scope.
- **Multi-Tenant / Fine-Grained RBAC**: Granular per-resource role/team permissions are out of scope for v1 (authenticated homelab admin/user access + API tokens only).
- **Additional Automation Providers Beyond Technitium & Caddy**: Cloudflare DNS, Pi-hole, AdGuard Home, Traefik, and Nginx Proxy Manager will be added as follow-up providers using the established provider interfaces.
- **Interactive Network Topology Graph**: React + Vite is chosen with future topology visualization (e.g., React Flow) in mind, but an interactive canvas graph is not required for v1.

## Further Notes

- **Local Development Environment Verified**: Go `1.26.5` (`linux/amd64`), Node `v24.22.1`, Docker, and `make` are available locally. `pnpm` can be enabled via Node's Corepack, and Go dev tools (`sqlc`, `air`) will be pinned via Go 1.26 `go tool` directives in `go.mod` to avoid manual global installations.
- **Spec-to-Tickets Breakdown**: Because this spec defines the full v1 foundation and architecture, it is intended to be broken down into vertical, independently deliverable tickets (e.g., repo/build scaffold + embedded SPA, auth/secrets, inventory + IPAM core, Technitium Plan & Apply, Caddy Plan & Apply, pure-Go scanner + Discovery Inbox, webhooks/polish) before implementation.
