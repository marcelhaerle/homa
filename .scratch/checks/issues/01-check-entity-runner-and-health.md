# 01: Check Entity, runner and Health (HTTP + TCP)

**What to build:** The tracer bullet for monitoring. An operator creates an HTTP(S) or TCP **Check**, a built-in runner executes it on its own interval, **Check Results** are recorded, and the Check's **Health** (Healthy/Unhealthy) is shown on a Checks list and detail page. See `spec.md` and ADR 0004.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] **Check** is a first-class **Entity** type: it can be created, edited and deleted, mentioned in Wiki Pages, found in search, and has Notes.
- [ ] HTTP(S) Checks support method, expected status, response-time and body-contains **Conditions**; TCP Checks support connect success and response time. Each type has a default Condition; all Conditions must pass (AND). Bad target, interval (minimum 10s) or Condition returns a clear validation error.
- [ ] A single in-process runner runs each Check on its own interval and timeout, independent of the cron job scheduler, never overlapping runs of the same Check, with jittered startup, an injectable clock, and a "run now" action. It does not write to the job audit log.
- [ ] **Check Results** are stored behind a portable repository interface using plain SQL (ADR 0004).
- [ ] **Health** flips to Unhealthy after N consecutive failures and back to Healthy after M consecutive successes (defaults 3 and 2, per Check). Health state, counters and state transitions persist and are restored on restart without re-alerting or resetting.
- [ ] Homa downtime is recorded as a no-data gap, not as failures.
- [ ] Check Results stay separate from scan-observed online/last-seen values.
- [ ] REST endpoints and OpenAPI cover Check CRUD, run now, results and state history. Any authenticated principal (including API tokens) can read; the role that manages Entities can write. No new role.
- [ ] The UI has a Checks list (Health, last result) and a detail page (recent results, state history, run now), following `docs/ui-design.md`.
- [ ] HTTP-boundary Go tests use real loopback HTTP and TCP listeners, an injectable clock and run-now, covering CRUD/validation, threshold transitions, restart restoration, downtime gaps, and permissions; frontend Vitest + MSW tests cover the list and detail pages.
