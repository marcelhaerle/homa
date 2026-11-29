# 13: Discovery Inbox Triage & Known-Asset Telemetry

**What to build:** The safe bridge between active network scanning and the Source of Truth. Whenever a scan finishes, Homa reconciles findings against existing inventory by MAC, IP, and port—automatically updating online/offline status and `last_seen` timestamps for known Nodes, IP Allocations, and Services, while staging unknown hosts, IPs, ports, and applications in a Discovery Inbox UI where operators can promote them into new assets, merge them into existing ones, or mark them ignored so future scans stay quiet.

**Blocked by:** 06: Services Directory & Global Search, 12: Pure-Go Network & Application Scanner

**Status:** ready-for-agent

- [x] Scan findings matching already-managed Nodes, IP Allocations, or Services (by MAC, IP, and port) automatically update `last_seen` timestamps and online/offline telemetry without mutating operator-authored fields or duplicating records.
- [x] Unrecognized devices, IPs, open ports, and fingerprinted applications are staged in a deduplicated Discovery Inbox queue rather than being auto-inserted into the main inventory.
- [x] From the Discovery Inbox UI, operators can **Promote** a finding into a new Node, IP Allocation, and/or Service (with discovered hostname, IP, MAC, port, URL, and app fingerprint pre-filled in the form).
- [x] From the Discovery Inbox UI, operators can **Merge** a discovered IP/MAC/service finding into an existing Node or Service (e.g., attaching a newly discovered interface or port to a known host).
- [x] From the Discovery Inbox UI, operators can **Ignore** a finding (with an option to view/un-ignore later) so subsequent scans suppress it instead of re-creating inbox noise.
- [x] HTTP-boundary Go tests verify reconciliation matching, known-asset telemetry updates, inbox deduplication, promote/merge/ignore transitions, and repeat-scan suppression of ignored items; frontend Vitest + MSW tests verify the Discovery Inbox triage workflows.
