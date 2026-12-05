# 07: Rollups, retention and charts

**What to build:** Operators see how reliable each **Check** is over time, while storage stays bounded and configurable. See ADR 0004.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP)

**Status:** ready-for-agent

- [x] Raw **Check Results** are rolled up into hourly aggregates (counts, pass rate, min/avg/max latency) and pruned automatically.
- [x] Retention is an operator setting for the raw window and the rollup window (defaults 48 hours and 90 days), and rollups can be turned off. Health state and transitions are never pruned.
- [x] Each Check shows uptime for 24h, 7d and 30d and a response-time sparkline; windows beyond the raw retention are computed from the rollups.
- [x] Gap periods (Homa downtime, and paused periods once recorded) are excluded from uptime.
- [x] The queries and rollup logic use plain portable SQL (ADR 0004).
- [x] Go tests at the HTTP boundary (injectable clock) cover rollup and pruning, setting changes, uptime figures across raw and rolled-up data, and gap exclusion; frontend tests cover the charts and settings.
