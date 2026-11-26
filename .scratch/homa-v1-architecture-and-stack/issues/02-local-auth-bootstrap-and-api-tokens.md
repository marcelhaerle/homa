# 02: Local Authentication, First-Run Bootstrap & API Tokens

**What to build:** First-run security and access control for Homa. On a fresh database with no users, opening the web UI guides the operator through creating the initial local administrator account. Once initialized, all inventory, discovery, and automation endpoints and pages require authentication—either via an email/password web login session or via revocable API bearer tokens created and managed from a Settings page for homelab scripting and CLI workflows.

**Blocked by:** 01: Single-Binary Tracer Bullet & Test Harness

**Status:** ready-for-agent

- [x] On a fresh SQLite database with zero users, the UI redirects to a first-launch setup flow allowing creation of the initial administrator account, and the setup endpoint locks itself permanently once an admin exists.
- [x] Passwords are hashed using Argon2id; signing in establishes an HTTP-only session cookie, signing out invalidates the session, and unauthenticated requests to protected API routes return `401 Unauthorized` while the UI redirects to the login screen.
- [x] Authenticated users can create named, scoped API bearer tokens in Settings; the raw token secret is displayed exactly once at creation and stored hashed in SQLite.
- [x] Requests presenting a valid `Authorization: Bearer <token>` header authenticate against protected API endpoints and record last-used metadata, while revoked or invalid tokens are rejected with `401 Unauthorized`.
- [x] HTTP-boundary Go tests verify first-run bootstrap locking, login/logout session lifecycle, protected-route enforcement, and API token creation, usage, and revocation against real SQLite.
- [x] Frontend Vitest + MSW tests verify the first-run bootstrap flow, login screen error/success states, and API token creation/revocation UI.
