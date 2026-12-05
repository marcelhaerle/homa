# 04: Webhook alerts for Health changes

**What to build:** Operators are alerted through their existing webhook destinations when a **Check** becomes Unhealthy or recovers, with enough detail to diagnose it.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP)

**Status:** ready-for-agent

- [x] `check.unhealthy` and `check.recovered` are new webhook events that can be subscribed to, with all existing formats (generic JSON, ntfy, Discord, Gotify).
- [x] An event fires only when a Health threshold is crossed, never for a single failed run.
- [x] The payload includes the Check, the linked **Entity** (if any), the failing **Conditions** with their observed values, and on recovery the downtime duration.
- [x] An optional per-Check reminder interval (off by default) repeats `check.unhealthy` while the Check stays Unhealthy.
- [x] A restart does not re-fire alerts for a Check whose state hasn't changed.
- [x] Go tests at the HTTP boundary, with a local `httptest.Server` receiver, cover threshold-only firing, payload content, reminders and restart behaviour; the webhook settings UI lists the new events.
