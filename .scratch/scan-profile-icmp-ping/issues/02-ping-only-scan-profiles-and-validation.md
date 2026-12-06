# 02: Ping-only Scan Profiles and empty-port validation

**What to build:** Operators can configure ping-only **Scan Profiles** by enabling **ICMP Ping** and leaving TCP ports empty (`ports: []`), either through the API or via a one-click **"Ping Only"** preset button in the **Scan Profile** drawer. Omitting `ports` when creating a **Scan Profile** via the API continues to default to the curated homelab port set for backward compatibility, while explicit `ports: []` is persisted and executed as empty rather than coalesced to defaults. Ping-only **Scan Runs** skip TCP port scanning completely, still run host enrichment (reverse DNS, mDNS, and MAC lookup) so live hosts appear as **Scan Findings** with zero open ports and full metadata, and fail with a clear permission error if ICMP is unavailable instead of succeeding with zero hosts. Both the API (`422 Unprocessable Entity`) and UI reject saving a **Scan Profile** that has **ICMP Ping** disabled and no TCP ports.

**Blocked by:** 01: Configurable ICMP Ping toggle on Scan Profiles

**Status:** ready-for-agent

- [x] Creating a **Scan Profile** via the API with omitted `ports` still defaults to the curated homelab port set, while passing explicit `ports: []` with `icmp_ping: true` persists and returns `ports: []` without coalescing to defaults on read or scan execution.
- [x] Updating an existing **Scan Profile** can clear `ports` to `[]` (when `icmp_ping` is `true`) or restore ports without recreating the profile or losing its schedule and run history.
- [x] Creating or updating a **Scan Profile** whose resulting state has `icmp_ping: false` and zero TCP ports returns `422 Unprocessable Entity` with a clear validation message.
- [x] Running a ping-only **Scan Run** (`icmp_ping: true`, `ports: []`) discovers live hosts via **ICMP Ping**, performs zero TCP port probes, and records **Scan Findings** with zero open ports and enriched MAC, reverse DNS, and mDNS metadata.
- [x] Running a ping-only **Scan Run** when ICMP sockets are unavailable fails the **Scan Run** with a clear permission error explaining how to enable ICMP or add TCP ports, rather than succeeding with zero findings.
- [x] The **Scan Profile** drawer includes a one-click **"Ping Only"** preset button that clears the TCP ports input (and ensures **ICMP Ping** is enabled) and submits explicit `ports: []` with `icmp_ping: true`.
- [x] When **ICMP Ping** is disabled in the **Scan Profile** drawer, helper text indicates at least one TCP port is required and client-side validation blocks submission if the TCP ports field is empty.
- [x] The **Scan Profile** list and drawer show at a glance whether each profile is ping-only or scans TCP ports.
- [x] Backend HTTP integration tests and frontend Scans page integration tests verify all behaviors above.
