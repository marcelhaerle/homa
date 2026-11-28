# 10: Plan & Apply Engine + Technitium DNS Provider

**What to build:** End-to-end Terraform-style Plan & Apply infrastructure automation, proved out with the Technitium DNS HTTP REST API provider. Operators can run a **Plan** against a Technitium DNS target to inspect live zones, review a structured diff (creates, updates, deletes, and external drift) in a preview drawer, explicitly **Apply** the reviewed plan while streaming live SSE execution logs, and optionally enable per-target **Auto-Sync**—while Homa safely leaves unmanaged DNS records untouched.

**Blocked by:** 07: DNS Zones/Records & Reverse Proxy Routes Inventory, 08: Encrypted Secrets Vault & Automation Target Registry, 09: In-Process Job Runner, Cron Scheduler, Audit History & SSE Live Logs

**Status:** ready-for-agent

- [x] Running **Plan** on an Automation Target executes via the job runner, fetches live remote state from the target provider, compares it against Homa's desired state, and persists an immutable Plan snapshot detailing creates, updates, deletes, no-ops, and detected external drift.
- [x] The Technitium DNS provider communicates with Technitium's HTTP REST API using encrypted credentials to read configured zones and apply record additions, updates, and deletions strictly for Homa-managed records while leaving unmanaged records untouched (and optionally surfacing them as unmanaged/drift).
- [x] Operators can inspect the generated Plan diff in a Plan/Apply review drawer UI and explicitly click **Apply** to execute that plan; applying a stale plan when desired or remote state has changed since planning is detected and blocked with a prompt to re-plan.
- [x] Applying a plan streams step-by-step per-resource progress and logs over SSE, records full diff + log audit history, and updates target sync/drift status upon completion.
- [x] When per-target **Auto-Sync** is enabled on a target, saving changes to managed DNS records triggers an asynchronous Plan & Apply run automatically without manual approval.
- [x] HTTP-boundary Go tests verify full Plan, external drift detection, Apply, unmanaged-record preservation, stale-plan rejection, and Auto-Sync against an in-process fake Technitium `httptest.Server`; frontend Vitest + MSW tests verify the Plan diff preview drawer, Apply confirmation, and live log display.
