# 05: Pause, snooze and bulk Entity actions

**What to build:** Operators can silence **Checks** for planned work, one at a time or for everything on an **Entity**, without alerts and without hurting statistics.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP)

**Status:** ready-for-agent

- [ ] Each Check has an enabled toggle and a snooze-until time; a disabled or snoozed Check does not run and sends no alerts, and its Health shows as Paused.
- [ ] A snoozed Check resumes by itself when the time passes.
- [ ] Pausing or snoozing all Checks of an **Entity** is a single action on the Entity page and via the API.
- [ ] Paused periods are recorded as gaps (no data), like Homa downtime, so they can be excluded from uptime.
- [ ] Go tests at the HTTP boundary (injectable clock) cover disable, snooze expiry, bulk action, no alerts while paused, and gap recording; frontend tests cover the controls.
