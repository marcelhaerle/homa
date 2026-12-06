# 01: Configurable ICMP Ping toggle on Scan Profiles

**What to build:** Operators can enable or disable **ICMP Ping** host discovery on any **Scan Profile** (defaulting to enabled for newly created profiles and existing profiles after migration). When **ICMP Ping** is disabled on a **Scan Profile**, **Scan Runs** skip ICMP capability checks and ICMP probing completely, discover hosts directly via TCP connect across the configured ports, and display the discovery mode cleanly as `"TCP Connect"` with an informational configured reason rather than an unprivileged fallback warning. In the UI, operators can toggle **ICMP Ping** when creating or editing a **Scan Profile** without losing its schedule or run history, and can see at a glance whether **ICMP Ping** is enabled in the **Scan Profile** list and drawer.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [x] Existing **Scan Profiles** migrate cleanly with `icmp_ping` enabled (`true`), and creating a **Scan Profile** via the API without `icmp_ping` defaults it to `true`.
- [x] Creating, reading, and updating a **Scan Profile** via the API persists and returns `icmp_ping` (including partial updates without resetting other profile fields, schedule, or run history), with OpenAPI and frontend TypeScript API types regenerated.
- [x] Running a **Scan Run** for a **Scan Profile** with `icmp_ping: false` skips ICMP capability checks and ICMP probing completely, discovers hosts via TCP connect across configured ports, and records `discovery_mode: "tcp_connect"` with a non-warning configured `discovery_mode_reason`.
- [x] Running a **Scan Run** for a **Scan Profile** with `icmp_ping: true` preserves existing **ICMP Ping** host discovery (only port-scanning live hosts) and TCP connect fallback with a warning when ICMP sockets are unavailable.
- [x] The **Scan Profile** create/edit drawer includes an **ICMP Ping Discovery** switch above TCP ports that defaults to enabled for new profiles and reflects the saved `icmp_ping` state when editing.
- [x] The **Scan Profile** list and drawer indicate whether **ICMP Ping** is enabled on each profile.
- [x] **Scan Run** views display `"TCP Connect"` (instead of `"TCP Connect (Unprivileged)"`) for `tcp_connect` runs while keeping `discovery_mode_reason` visible so operators can distinguish configured TCP connect from an ICMP permission fallback.
- [ ] Backend HTTP integration tests (including migration) and frontend Scans page integration tests verify all behaviors above.
