# 09: In-Process Job Runner, Cron Scheduler, Audit History & SSE Live Logs

**What to build:** The SQLite-backed background execution and real-time observability backbone shared by both automation runs and network scans—without Redis or external queues. Operators can inspect persistent audit history for every background run (triggering actor, timestamps, status, structured summary, and logs) and watch live progress and log lines stream in real time in the browser via Server-Sent Events (SSE).

**Blocked by:** 02: Local Authentication, First-Run Bootstrap & API Tokens

**Status:** ready-for-agent

- [x] An in-process Go worker pool executes asynchronous jobs backed by SQLite job/run/log tables, persisting status transitions (`queued`, `running`, `succeeded`, `failed`, `interrupted`), triggering user/schedule metadata, timestamps, and structured log entries.
- [x] On application startup, any persisted runs left in `running` state from an unclean shutdown are automatically transitioned to `interrupted` with an audit log note.
- [x] An in-process cron scheduler evaluates recurring schedules stored in SQLite, prevents overlapping duplicate executions for the same target/profile, and records each scheduled run in the job history.
- [x] An authenticated Server-Sent Events (SSE) endpoint streams live job status updates, progress counters, and log lines to subscribed browsers and cleans up subscriptions cleanly when clients disconnect.
- [x] A Job History UI lists past and active runs with filtering by type and status, and clicking any run opens a detail view that replays stored logs and tails live SSE logs while a run is active.
- [x] HTTP-boundary Go tests verify job execution, SQLite persistence, startup `interrupted` recovery, cron scheduling trigger behavior, and real-time SSE event delivery; frontend Vitest + MSW tests verify the Job History list and live/replayed log viewer.
