# 14: Outgoing Webhooks & Operational Dashboard

**What to build:** Proactive homelab alerting and the operational Home Dashboard. Operators can configure outgoing HTTP webhooks (supporting ntfy, Discord, Gotify, and generic JSON payloads) fired asynchronously on discovery findings, plan drift detection, and apply outcomes—and land on a unified Home Dashboard summarizing online/offline node health, subnet IPAM utilization, pending Discovery Inbox items, and automation target sync/drift status.

**Blocked by:** 10: Plan & Apply Engine + Technitium DNS Provider, 13: Discovery Inbox Triage & Known-Asset Telemetry

**Status:** ready-for-agent

- [x] Operators can create, edit, enable/disable, test-fire, and delete outgoing Webhooks in Settings, choosing subscribed event types (`discovery.new_items`, `automation.drift_detected`, `automation.apply_succeeded`, `automation.apply_failed`), payload format (generic JSON, ntfy, Discord, Gotify), and optional encrypted secret/auth header.
- [x] Webhook delivery runs asynchronously with bounded retries and timeout protection so slow or unreachable endpoints never block scans or Plan/Apply runs, and delivery outcomes are recorded in audit/delivery history.
- [x] The Home Dashboard displays live operational summaries from a dedicated dashboard summary API: total vs. online/offline Nodes, per-subnet IPAM utilization bars, pending Discovery Inbox badge/count with direct triage link, Automation Target sync/drift status cards, and recent Job History activity.
- [x] Dashboard cards update smoothly when SSE job/scan/apply events complete so operators see current lab status without manual full-page refreshes.
- [x] HTTP-boundary Go tests verify webhook subscription CRUD, asynchronous payload formatting/delivery/failure handling against a local `httptest.Server` receiver, and dashboard summary aggregation; frontend Vitest + MSW tests verify webhook management and operational dashboard rendering.
