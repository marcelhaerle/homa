# 08: Encrypted Secrets Vault & Automation Target Registry

**What to build:** Secure credential storage and the Automation Targets management experience. Operators supply a master encryption key via environment variable so Homa encrypts all provider credentials (Technitium API tokens, Caddy Admin API tokens, SSH private keys/passphrases) at rest in SQLite with AES-256-GCM, masks secrets in all API responses and UI screens, and exposes a compiled-in Automation Provider registry with target CRUD, per-target Auto-Sync toggling, and a "Test Connection" check.

**Blocked by:** 02: Local Authentication, First-Run Bootstrap & API Tokens

**Status:** ready-for-agent

- [ ] Provider credentials stored in SQLite are encrypted at rest with AES-256-GCM using a master key configured via environment variable; attempting to store secrets without a valid master key fails cleanly with an actionable error.
- [ ] API responses and UI forms treat stored secrets as write-only/masked (never returning plaintext credentials after save) while allowing operators to update non-secret target fields without re-entering existing credentials or explicitly rotate a secret.
- [ ] A compiled-in Go Automation Provider registry defines clean interfaces for desired-state rendering, remote inspection, plan/diff computation, apply execution, and connectivity testing, ready for Technitium DNS, Caddy, and future providers.
- [ ] Operators can create, view, update, enable/disable, toggle per-target Auto-Sync, and delete Automation Targets (Technitium DNS and Caddy target configurations) from the Automation Targets UI.
- [ ] Operators can trigger "Test Connection" on any configured Automation Target and see clear reachability/authentication feedback without mutating remote infrastructure.
- [ ] HTTP-boundary Go tests verify AES-256-GCM ciphertext persistence (confirming plaintext never appears in SQLite rows or API responses), secret preservation on partial updates, target CRUD, and connectivity testing against `httptest.Server` doubles; frontend Vitest + MSW tests verify target configuration, masked secret UX, and connection testing.
