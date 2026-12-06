# 01: Per-Check TLS verification toggle for HTTP Checks

**What to build:** An operator can turn certificate verification off on an `http` **Check** to monitor `https://` targets with self-signed certificates. Verification defaults to on for new and existing Checks, is surfaced in the Check create/edit forms and detail view, and never changes automatically on failure.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [x] `http` **Checks** persist a `verify_tls` boolean defaulting to `true`; migrating existing Checks sets `verify_tls` to `true`.
- [x] Creating, fetching, and updating a Check round-trips `verify_tls`; omitting `verify_tls` on update preserves the stored value, and the field is ignored for non-`http` Check types.
- [x] When `verify_tls` is `false` on an `http` Check with an `https://` target, the HTTP probe skips certificate verification with a minimum TLS version of 1.2; plain `http://` targets and the `tls` Check type are unaffected.
- [x] The OpenAPI schema and generated web API client types include `verify_tls`.
- [x] The Check create and edit forms show the TLS verification toggle only for `http` Checks whose target uses `https://`, and pre-fill it as enabled (including when creating a Check from a **Suggestion**).
- [x] The Check detail page displays the current TLS verification state for applicable Checks.
- [x] Backend tests cover the HTTP probe against a self-signed TLS server (`verify_tls` true vs. false, plus plain HTTP), API create/get/update round-trip and omitted-field preservation, and the migration default; frontend tests cover conditional toggle visibility, Suggestion pre-fill, and Check detail display.
