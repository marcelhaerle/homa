# Scan Profile ICMP Ping Host Discovery

Status: ready-for-agent

## Problem Statement

Today, Homa's active network scanner decides silently at runtime whether to probe hosts with ICMP: it attempts a privileged raw IPv4 ICMP socket (requiring `CAP_NET_RAW`) and falls back to TCP connect scanning when unprivileged. Operators face three limitations:

1. **No control on a Scan Profile**: Operators cannot explicitly enable or disable **ICMP Ping** host discovery per **Scan Profile** (for example, to skip ICMP on firewalled **Subnets** where hosts drop ping, or to explicitly require ICMP host discovery).
2. **Missed hosts in unprivileged deployments**: In typical unprivileged environments (such as rootless containers or macOS), raw `CAP_NET_RAW` sockets are unavailable, so Homa skips ICMP completely even when the OS permits unprivileged ICMP datagram sockets (`SOCK_DGRAM`) — missing pingable hosts that have no scanned TCP ports open (routers, printers, IoT devices, laptops) and missing IPv6 ICMP hosts.
3. **No ping-only Scan Profiles**: Clearing the TCP port list on a **Scan Profile** silently falls back to the default homelab port set, making it impossible to configure a fast, ping-only host discovery sweep without port scanning.

## Solution

Add an **ICMP Ping** boolean option (`icmp_ping`, enabled by default) to **Scan Profiles** and extend the active scanner to support both privileged raw ICMP and unprivileged datagram ICMP (`SOCK_DGRAM`, IPv4 and IPv6):

- When **ICMP Ping** is enabled on a **Scan Profile**, the scanner probes target hosts with ICMP Echo requests first (trying raw IPv4 ICMP first, then unprivileged `SOCK_DGRAM` ICMP for IPv4 and IPv6, with local ARP neighbor cache enrichment in both modes), and only TCP port-scans hosts confirmed alive. Operators can also leave the TCP port list empty to run a ping-only sweep.
- If neither raw nor unprivileged ICMP sockets are permitted by the host OS or container, a **Scan Run** with TCP ports configured logs a warning and falls back to TCP connect discovery; a ping-only **Scan Run** with no TCP ports fails cleanly with a clear permission error.
- When **ICMP Ping** is disabled on a **Scan Profile**, the scanner skips ICMP entirely and runs TCP connect discovery directly across the configured ports (requiring at least one TCP port on the profile), reporting TCP connect as the configured mode rather than a degraded fallback.

## User Stories

1. As a homelab operator, I want an **ICMP Ping** toggle on each **Scan Profile**, so that I can control whether a **Scan Run** discovers hosts with ICMP Echo requests before port scanning.
2. As a homelab operator, I want **ICMP Ping** to default to enabled on newly created **Scan Profiles**, so that new profiles discover pingable hosts out of the box without extra configuration.
3. As a homelab operator upgrading Homa, I want my existing **Scan Profiles** to have **ICMP Ping** enabled by default after migration, so that existing privileged scan behavior is preserved without manual reconfiguration.
4. As a homelab operator running Homa without `CAP_NET_RAW` (on macOS or Linux with `ping_group_range` enabled), I want **ICMP Ping** to automatically use unprivileged datagram ICMP sockets, so that I can discover pingable hosts without granting elevated container capabilities.
5. As a homelab operator with IPv6 **Subnets** or explicit IPv6 CIDRs, I want **ICMP Ping** via unprivileged datagram sockets to probe IPv6 targets in addition to IPv4 targets, so that IPv6-only hosts can be discovered by ping.
6. As a homelab operator with a **Subnet** containing printers, IoT devices, or routers that expose no scanned TCP ports, I want to discover those hosts via **ICMP Ping** and see them recorded as **Scan Findings** (with zero open ports), so that my inventory reflects all reachable devices.
7. As a homelab operator scanning a large **Subnet** with **ICMP Ping** enabled and TCP ports configured, I want the scanner to only port-scan hosts confirmed alive by **ICMP Ping** (or local ARP), so that scans finish quickly without timing out on every unused IP address.
8. As a homelab operator on a local LAN where a host drops ICMP Echo requests but resolves in the kernel ARP neighbor cache, I want both raw and unprivileged **ICMP Ping** modes to check the local ARP table for MAC enrichment and L2 reachability, so that silent local-LAN hosts are still discovered with their MAC addresses.
9. As a homelab operator, I want to create a ping-only **Scan Profile** by enabling **ICMP Ping** and leaving TCP ports empty, so that I can run fast liveness sweeps without port scanning or service fingerprinting.
10. As a homelab operator using the **Scan Profile** form, I want a one-click **"Ping Only"** preset button that clears the TCP ports field, so that creating a ping-only profile is immediately discoverable.
11. As a homelab operator using the API, I want omitting `ports` when creating a **Scan Profile** to continue defaulting to the curated homelab port set, while explicitly passing `ports: []` with `icmp_ping: true` saves a ping-only profile, so that existing API clients remain backward-compatible while ping-only profiles are explicitly supported.
12. As a homelab operator, I want the API and UI to reject saving a **Scan Profile** with **ICMP Ping** disabled and an empty TCP port list, so that I cannot accidentally configure a profile that probes nothing.
13. As a homelab operator scanning a firewalled **Subnet** where hosts block ICMP Echo, I want to disable **ICMP Ping** on that **Scan Profile**, so that Homa skips ICMP probing and discovers hosts directly via TCP connect.
14. As a homelab operator viewing a **Scan Run** for a profile with **ICMP Ping** disabled, I want the discovery mode displayed cleanly as `"TCP Connect"` with a reason explaining it was configured (not flagged as an unprivileged fallback warning), so that intentional TCP-only scans don't look misconfigured.
15. As a homelab operator running Homa in a restricted environment where neither raw nor unprivileged ICMP sockets are allowed, I want a **Scan Run** with **ICMP Ping** enabled and TCP ports configured to log a clear warning and fall back to TCP connect discovery, so that my scan still completes and discovers TCP services.
16. As a homelab operator running a ping-only **Scan Profile** (no TCP ports) in an environment where neither raw nor unprivileged ICMP sockets are allowed, I want the **Scan Run** to fail with a clear permission error explaining how to enable ICMP or add TCP ports, so that I don't get a silently empty "succeeded" scan result.
17. As a homelab operator editing an existing **Scan Profile**, I want to toggle **ICMP Ping** on or off and adjust ports (including clearing or restoring ports) without recreating the profile or losing its schedule and run history.
18. As a homelab operator viewing the **Scan Profile** list or drawer, I want to see whether **ICMP Ping** is enabled on a profile and whether it is ping-only or scans TCP ports, so that I can tell how each profile discovers hosts at a glance.

## Implementation Decisions

### Persistence & Migration
- Add a boolean `icmp_ping` column (default `1` / `true`) to the scan profiles table via a forward SQLite migration so all existing **Scan Profiles** migrate cleanly with **ICMP Ping** enabled.
- Persist empty `ports` (`[]`) accurately in the profile record rather than coalescing empty lists to the default port set on read or scan execution.

### API Contract & Validation
- Add `icmp_ping` (optional boolean, defaulting to `true` on create, partial-update pointer on patch) to the **Scan Profile** response, create request, and update request schemas, and regenerate the OpenAPI spec and frontend TypeScript API types.
- Distinguish omitted `ports` from explicit `ports: []` on **Scan Profile** creation:
  - Omitted `ports` → defaults to the provider's default homelab ports.
  - Explicit `ports: []` with `icmp_ping: true` → valid ping-only profile (stored and executed as `[]`).
  - Explicit `ports: []` with `icmp_ping: false` → `422 Unprocessable Entity` validation error stating that at least one TCP port is required when **ICMP Ping** is disabled.
- On **Scan Profile** update, enforce the same invariant against the resulting `(icmp_ping, ports)` state: if the resulting profile has `icmp_ping: false` and zero ports, return `422`.
- Pass `icmp_ping` through the discovery service into the provider's scan request.

### Scanner & Network Prober
- Generalize the discovery network-edge prober interface so the scanner can check ICMP capability across both mechanisms:
  1. Privileged raw IPv4 ICMP (`ip4:icmp`) — tried first.
  2. Unprivileged datagram ICMP (`SOCK_DGRAM` with `IPPROTO_ICMP` / `IPPROTO_ICMPV6`, matching the approach already used by Homa's ICMP **Checks**) — tried second when raw sockets are unavailable, supporting both IPv4 and IPv6 on Linux and macOS.
  3. Unavailable — when neither raw nor unprivileged ICMP sockets can be opened.
- In both raw and unprivileged `SOCK_DGRAM` ICMP modes, perform local ARP neighbor lookup for MAC enrichment on IPv4 replies and treat complete local-subnet ARP entries as alive (`arp`) if ICMP times out.
- For IPv6 targets when raw IPv4 ICMP was selected, probe IPv6 targets via unprivileged `SOCK_DGRAM` ICMPv6 if available (falling back to TCP connect if ICMPv6 is unavailable and ports are configured).
- Scan execution branching in the active provider:
  - **`icmp_ping: false`**: Skip ICMP capability checks and ICMP probing completely. Run TCP connect discovery directly across configured ports with `discovery_mode = "tcp_connect"` and an informational `discovery_mode_reason` indicating TCP connect was configured on the profile (not a warning).
  - **`icmp_ping: true` and ICMP available**: Probe all target hosts via ICMP (and ARP parity for IPv4). If `ports` is non-empty, port-scan only the discovered live hosts; if `ports` is empty, skip the port-scan phase completely and proceed directly to host enrichment (reverse DNS / mDNS / MAC) so ping-only **Scan Findings** still capture hostnames and MACs.
  - **`icmp_ping: true` and ICMP unavailable (permission denied at capability check or during probing)**:
    - If `ports` is non-empty: emit a warning progress event and fall back to concurrent TCP connect discovery (`discovery_mode = "tcp_connect"` with permission-fallback reason).
    - If `ports` is empty (ping-only): return a clear error failing the **Scan Run** rather than succeeding with zero hosts.
- Update the provider descriptor capabilities and description to reflect configurable **ICMP Ping** (raw and unprivileged) with optional TCP port scanning.

### Frontend UI
- In the **Scan Profile** create/edit drawer:
  - Add an **ICMP Ping Discovery** switch above the TCP ports configuration (defaulting to enabled for new profiles, bound to `profile.icmp_ping` when editing).
  - Add a **"Ping Only"** preset button alongside the existing port presets that clears the TCP ports input (and ensures **ICMP Ping** is enabled, or shows clear guidance).
  - When **ICMP Ping** is disabled, display helper text indicating at least one TCP port is required and validate client-side before submission.
  - When saving a profile with an empty TCP ports input and **ICMP Ping** enabled, explicitly send `ports: []` (not `undefined`) so the backend preserves the ping-only configuration.
- In discovery mode formatting and the **Scan Run** drawer:
  - Rename the `tcp_connect` display label from `"TCP Connect (Unprivileged)"` to `"TCP Connect"`.
  - Keep `discovery_mode_reason` visible so operators can immediately see whether `tcp_connect` was intentionally configured or the result of an ICMP permission fallback.

## Testing Decisions

### Principles
- Test external behavior only (HTTP status codes, persisted profile/run/finding payloads, emitted progress/mode fields, and rendered UI states and requests) rather than internal helper functions or socket internals.
- Reuse existing test seams — no new seams are introduced.

### Backend Seam & Coverage
- **Seam**: Full HTTP API integration tests (`httptest` wired to the real router, real SQLite database with migrations, real discovery service, real job runner, and real active scanner provider), isolating only the existing `NetProber` network-edge interface via the existing fake prober test double.
- **Prior art**: Existing discovery API integration test suite and fake prober setup.
- **Scenarios to cover**:
  - Creating a **Scan Profile** without `icmp_ping` defaults to `true`; omitting `ports` defaults to the homelab port set.
  - Creating and updating a ping-only **Scan Profile** (`icmp_ping: true`, explicit `ports: []`) succeeds and persists `ports: []`.
  - Creating or updating a **Scan Profile** with `icmp_ping: false` and `ports: []` returns `422`.
  - Migration test verifying existing scan profiles receive `icmp_ping = true`.
  - Running a scan with `icmp_ping: true` via privileged raw ICMP and via unprivileged `SOCK_DGRAM` ICMP (including IPv4 + IPv6 targets and ARP fallback on ICMP timeout), confirming only live hosts are port-scanned.
  - Running a ping-only scan (`icmp_ping: true`, `ports: []`), confirming hosts are discovered with zero port probes and findings still include MAC/rDNS/mDNS metadata.
  - Running a scan with `icmp_ping: true` when both raw and unprivileged ICMP return permission denied: falls back to `tcp_connect` with warning when ports exist; fails the **Scan Run** with a clear error when `ports` is empty.
  - Running a scan with `icmp_ping: false`: skips ICMP probing completely, runs `tcp_connect`, and records a non-warning configured reason.

### Frontend Seam & Coverage
- **Seam**: Full application rendered in Vitest + Testing Library with MSW intercepting discovery API endpoints.
- **Prior art**: Existing Scans page integration test suite.
- **Scenarios to cover**:
  - **ICMP Ping Discovery** switch defaults to on for new profiles and reflects saved state when editing.
  - Clicking **"Ping Only"** clears TCP ports and submits `icmp_ping: true` with `ports: []`.
  - Turning **ICMP Ping** off with empty TCP ports shows a validation error and blocks submission.
  - **Scan Run** views display `"TCP Connect"` cleanly for `tcp_connect` runs.

## Out of Scope

- Union-mode host discovery (running TCP connect across *all* non-ping-responding IPs even when **ICMP Ping** is enabled).
- Configurable ICMP packet count, payload size, or separate ICMP-specific timeout (the profile's existing `timeout_ms` and `concurrency` apply).
- Separate ARP-only toggle independent of **ICMP Ping** (ARP neighbor cache lookup remains automatic enrichment for IPv4 **ICMP Ping**).
- Windows unprivileged ICMP support (remains Linux and macOS, matching Homa's existing ICMP **Checks**).

## Further Notes

- Domain terminology (**Scan Profile**, **Scan Run**, **Scan Finding**, **ICMP Ping**) has been added to the project glossary.
- No ADR is required because the profile toggle and dual-socket ICMP strategy are straightforward, reversible, and consistent with existing discovery and monitoring patterns.
