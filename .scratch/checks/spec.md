Status: ready-for-agent

# Checks: Gatus-style monitoring of Nodes, Services, DNS and Routes

## Problem Statement

Homa knows every Node, Service, DNS Record and Proxy Route in the homelab, but it cannot tell the operator whether they actually work. Discovery scans record a coarse "online / last seen" value, but there is no way to define what "working" means (HTTP returns 200, DNS resolves to the right IP, a TLS certificate is not about to expire), no history, and no alert when something breaks. Operators today have to run a separate tool such as Gatus and keep it in sync with the inventory by hand.

## Solution

Add monitoring built into Homa. The operator defines **Checks**: recurring probes of type HTTP(S), TCP, DNS, ICMP or TLS-certificate expiry, each with typed **Conditions** that must all pass. A Check is a first-class **Entity**. It is standalone but can link to one other Entity, and Homa suggests sensible Checks for Entities (Node → ping, Service → HTTP/TCP, DNS Record → DNS query, Proxy Route → HTTPS plus cert expiry). A built-in runner executes each Check on its own interval, records **Check Results**, and derives **Health** (Healthy or Unhealthy) using failure and success thresholds. State changes fire `check.unhealthy` and `check.recovered` through the existing webhook system. The UI shows Health on Entities, a Checks overview with uptime and latency history, and a dashboard tile.

## User Stories

1. As an operator, I want to create a Check by choosing a type, target and interval, so that Homa monitors something I care about.
2. As an operator, I want HTTP(S) Checks with method, expected status, response-time limit and body-contains Conditions, so that I can verify a web service really works.
3. As an operator, I want TCP Checks that verify a port accepts connections, so that I can monitor non-HTTP services.
4. As an operator, I want DNS Checks that query a name against a chosen resolver and compare the answer with an expected value, so that I notice broken or drifted DNS entries.
5. As an operator, I want ICMP ping Checks, so that I can monitor Node reachability.
6. As an operator, I want TLS certificate Checks with a days-remaining Condition, so that I am warned before certificates expire.
7. As an operator, I want every Check type to have a sensible default Condition, so that a new Check works with minimal input.
8. As an operator, I want to add several typed Conditions to one Check that must all pass, so that I can express "200 and under 500ms".
9. As an operator, I want to set a per-Check interval (minimum 10 seconds) and timeout, so that critical items are probed more often.
10. As an operator, I want failure and success thresholds per Check (defaults 3 and 2), so that a single blip doesn't make a Check Unhealthy.
11. As an operator, I want a Check to have its own target value even when linked to an Entity, so that it keeps running if the Entity changes or is deleted.
12. As an operator, I want to optionally link a Check to a Node, Service, DNS Record, Proxy Route or other Entity, so that I see its Health in context.
13. As an operator, I want an Entity page to list its Checks and its derived Health, so that I can see everything about it in one place.
14. As an operator, I want Entity Health to be the worst of its enabled linked Checks (Healthy, Unhealthy, Unknown or Paused), so that I get a quick summary.
15. As an operator, I want an Entity with no Checks or no runs yet to show Unknown, so that missing monitoring is visible rather than looking healthy.
16. As an operator, I want Homa to suggest Checks for an Entity based on its type, so that I don't have to enter obvious targets by hand.
17. As an operator, I want a review list of all suggested Checks across the inventory with one-click create, so that I can cover the inventory quickly.
18. As an operator, I want a suggestion to disappear once a Check already covers its target, so that I'm not offered duplicates.
19. As an operator, I want suggestions never to be created automatically, so that I stay in control of what runs.
20. As an operator, I want a drift hint on a Check when its linked Entity's address has changed, so that I notice stale targets.
21. As an operator, I want a one-click action that updates a Check to the linked Entity's current value, so that I can resolve drift quickly.
22. As an operator, I want Checks whose linked Entity was deleted to be kept and flagged "orphaned", so that I don't lose history and can decide what to do.
23. As an operator, I want to store HTTP credentials (Authorization header, basic auth, custom headers) in the encrypted vault, so that authenticated endpoints can be checked safely.
24. As an operator, I want secret values masked in the UI and API, so that they don't leak.
25. As an operator, I want to disable a Check, so that it stops running and alerting.
26. As an operator, I want to snooze a Check until a given time, so that planned work doesn't raise alerts.
27. As an operator, I want to pause or snooze all Checks of an Entity at once, so that rebooting a Node is a single action.
28. As an operator, I want paused periods excluded from uptime, so that planned work doesn't hurt statistics.
29. As an operator, I want a `check.unhealthy` webhook when a Check crosses its failure threshold, so that I am alerted through my existing destinations.
30. As an operator, I want a `check.recovered` webhook with the downtime duration, so that I know when it is fixed.
31. As an operator, I want the alert to include the Check, the linked Entity, and the failing Conditions with observed values, so that I can diagnose quickly.
32. As an operator, I want optional reminders while a Check remains Unhealthy (default off), so that I don't forget a long outage.
33. As an operator, I want no alert for a single failed run, so that I'm not woken by flapping.
34. As an operator, I want a Checks overview page showing every Check, its Health, last result and uptime, so that I have a status page.
35. As an operator, I want uptime percentages for 24h, 7d and 30d per Check, so that I can see reliability over time.
36. As an operator, I want a response-time sparkline per Check, so that I can spot slowdowns.
37. As an operator, I want to see a Check's recent Check Results and state-change history, so that I can understand what happened and when.
38. As an operator, I want to trigger a Check immediately ("run now"), so that I can verify a fix.
39. As an operator, I want Health state and counters to survive a restart, so that a restart doesn't reset state or re-alert.
40. As an operator, I want Check runs spread with jitter at startup, so that all Checks don't fire at once.
41. As an operator, I want Homa's own downtime shown as a gap rather than a failure, so that statistics stay honest.
42. As an operator, I want to configure how long raw results and rollups are kept (including turning rollups off), so that I can balance storage and history.
43. As an operator, I want old results rolled up and pruned automatically, so that the database doesn't grow without bound.
44. As an operator, I want a Health tile on the dashboard with counts and a list of currently Unhealthy Checks, so that I see problems at a glance.
45. As an operator, I want a Health column on Node and Service tables, so that I can scan status across the inventory.
46. As a documentation author, I want to mention a Check in a Wiki Page, so that runbooks link to the thing they describe.
47. As an operator, I want search to find Checks, so that I can jump to them quickly.
48. As an operator, I want Check Results to remain separate from the scan-observed online/last-seen values, so that the two signals are not confused.
49. As a script author, I want REST endpoints (and OpenAPI) to manage Checks and read results using API tokens, so that I can automate and integrate.
50. As an operator, I want any authenticated user to view Checks and the same role that manages Entities to change them, so that no new role is needed.
51. As an operator, I want ICMP's privilege requirement documented and a clear error when unavailable, so that I can fix the environment.
52. As an operator, I want a clear validation error for a bad target, interval or Condition, so that I can correct it.

## Implementation Decisions

- **Vocabulary:** use the glossary terms **Check**, **Condition**, **Check Result** and **Health**. "Online / last seen" stays a separate scan-observed signal. Check is added to the **Entity** types, so it participates in Mentions, search and Notes. Check Results are data, not Entities.
- **Check model:** type, target, interval, timeout, Conditions, failure and success thresholds, enabled flag, snooze-until, optional reminder interval, an optional link to one Entity, and Notes. The target is the Check's own copy and is never silently synced to the linked Entity.
- **Link lifecycle:** deleting the linked Entity unlinks the Check and keeps it running (shown as orphaned). When the linked Entity's address differs from the Check's target, the Check reports a drift hint with a one-click update action.
- **Check types (v1):** HTTP(S), TCP, DNS, ICMP and TLS certificate expiry, implemented in pure Go. ICMP uses unprivileged mode and a documented system requirement. Other kinds can be added later through the same type abstraction.
- **Conditions:** a structured list of typed rows (field, operator, value) with AND semantics and no expression language. The available fields depend on the Check type (for example status, response time, body contains, DNS answer, cert days remaining). Each type has a default Condition.
- **Runner:** one in-process runner with its own per-Check interval loop. It is independent of the cron job scheduler and does not write to the job audit log. It runs at most one Check run at a time per Check, and supports a "run now" action, jittered startup, and an injectable clock.
- **Health:** a state machine per Check with consecutive-failure and consecutive-success thresholds (defaults 3 and 2). The Health state and counters are persisted and restored on startup. Homa downtime and paused periods are recorded as gaps (no data).
- **Entity Health:** the worst of the enabled linked Checks, with the states Healthy, Unhealthy, Unknown and Paused. It does not cascade across Entities (a Node's state does not affect its Services).
- **Pause:** enabled toggle plus snooze-until per Check, and a bulk action per Entity. Paused Checks do not run or alert.
- **Alerts:** add `check.unhealthy` and `check.recovered` events to the existing webhook system, with the existing formats and subscriptions. The payload includes the Check, the linked Entity, the failing Conditions with observed values, and (on recovery) the downtime. Optional per-Check reminders are off by default. Email and Pushover are future work.
- **Secrets:** HTTP credentials and custom header values are stored in the existing encrypted vault and masked in all API responses.
- **Storage (see ADR 0004):** Check Results are stored behind a portable repository using plain SQL, with no SQLite-only features. Raw results are rolled up into hourly aggregates and pruned. Retention windows are operator settings (defaults 48h raw, 90 days rollups; rollups can be disabled). Health state and transitions are kept permanently.
- **Suggestions:** Node → ICMP to its primary IP. Service with a URL → HTTP expecting 2xx. Service with only a TCP port → TCP. DNS Record (A, AAAA, CNAME) → DNS query expecting its value. Proxy Route → HTTPS plus TLS cert expiry (14 days). DNS Zone → none. Suggestions are computed on demand, hidden once a Check covers the target, and never created automatically.
- **API:** REST endpoints and OpenAPI for Check CRUD, run-now, pause and snooze, suggestions, results, uptime and history, and Entity Health. Reads need any authenticated principal (including API tokens); writes need the role that manages Entities. No new role.
- **UI:** a Checks overview and detail page (uptime windows 24h, 7d and 30d; latency sparkline; results and state history), a Checks section on Entity pages, a dashboard Health tile, and a Health column on Node and Service tables. Follow `docs/ui-design.md`.
- **Targets:** unrestricted, with the same trust level as the scanner and webhooks. Documented.

## Testing Decisions

- A good test exercises only external behaviour (HTTP responses, delivered webhooks, rendered Health and numbers), never internal structure or private functions.
- **Primary seam: the HTTP API.** Tests run against the API with `httptest`, use real loopback HTTP, TLS and TCP listeners as probe targets, and use an injectable clock plus the run-now action to avoid waiting for intervals. They cover Check CRUD and validation, secret masking, threshold-driven Health transitions, webhook delivery against a fake receiver, pause and snooze, suggestions and drift, orphaning, rollups and retention, restart restoration, dashboard and Entity Health, and permissions. A separate unit test for the Condition evaluator or rollup maths is not added.
- **Supporting seam: a fake network layer for DNS and ICMP.** These cannot be tested on loopback, so they use a fake in the style of `fakeNetProber`.
- **Prior art:** the Discovery tests (loopback listener helpers, `fakeNetProber`, `newDiscoveryTestEnv`) and the Webhook and dashboard tests (`newWebhookDashboardTestEnv`, `waitForCondition`).

## Out of Scope

- Check dependencies and alert suppression (maybe later).
- A public, unauthenticated status page.
- Remote probe agents or multiple vantage points.
- Email and Pushover alert channels.
- Prometheus or Grafana export.
- Declarative YAML definition or import of Checks.
- Scheduled maintenance windows (v1 has only snooze and pause).
- Check types beyond HTTP(S), TCP, DNS, ICMP and TLS (for example SSH, STARTTLS, gRPC).
- A move to PostgreSQL itself (only keeping storage portable for it).
- Restricting probe targets.

## Further Notes

- Delivery order (vertical slices, each its own issue under `issues/`): 1. Check Entity plus engine (HTTP and TCP), results, Health and a list page. 2. Vault-backed HTTP credentials. 3. DNS, ICMP and TLS types. 4. Webhook events and reminders. 5. Pause and snooze, plus bulk actions. 6. Suggestions plus drift hint. 7. Rollups, retention settings, uptime and latency charts. 8. Dashboard tile, Health column and Entity roll-up.
- Related: ADR 0004 (portable result storage), ADR 0002 (single SQLite store), and `GLOSSARY.md` (Monitoring section).
