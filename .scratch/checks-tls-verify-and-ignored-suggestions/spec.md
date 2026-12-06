# Checks: TLS verification toggle and ignored Suggestions

Status: ready-for-agent

## Problem Statement

HTTP Checks against `https://` targets always verify the server certificate. Servers with self-signed certificates therefore fail with `tls: failed to verify certificate: x509: cannot validate certificate`, and the operator has no way to monitor them. Separately, **Suggestions** can only be accepted (creating a Check) or left in place. The operator cannot dismiss Suggestions they never want, so the review list never gets to empty.

## Solution

1. Add a per-Check `verify_tls` boolean for `http` Checks. It defaults to on. When off, the HTTP probe skips certificate verification for HTTPS targets.
2. Let the operator **ignore** a **Suggestion**. An **Ignored Suggestion** is hidden from the normal lists until restored. The Checks page offers a "Show ignored" view with a Restore action.

The `tls` Check type is unchanged: it already inspects certificates without verifying them, because it only measures expiry. Homa never guesses that verification should be off based on failures.

## User Stories

1. As an operator, I want to turn off certificate verification on an HTTP Check, so that I can monitor servers with self-signed certificates.
2. As an operator, I want verification on by default, so that skipping it is always a deliberate choice per Check.
3. As an operator, I want existing Checks to keep verifying after the upgrade, so that nothing changes unexpectedly.
4. As an operator, I want to see and edit the toggle in the Check create and edit forms and see its state on the Check detail page, so that I know which Checks skip verification.
5. As an operator, I want the toggle visible in the form when I create a Check from a Suggestion, so that I can turn verification off for Proxy Routes with self-signed certificates.
6. As an operator, I want the toggle only offered for `http` Checks with an `https://` target, so that the form is not cluttered with irrelevant options.
7. As an operator, I want to ignore a Suggestion from the Checks page or an Entity page, so that I can dismiss Suggestions I do not want.
8. As an operator, I want an Ignored Suggestion to stay hidden until I restore it, so that it does not come back.
9. As an operator, I want a new Suggestion if the target of an ignored Suggestion changes, so that real changes are not hidden.
10. As an operator, I want a "Show ignored" toggle on the Checks page listing Ignored Suggestions, so that I can review what I dismissed.
11. As an operator, I want to restore an Ignored Suggestion, so that I can undo a mistake.
12. As an operator, I want Entity pages to only hide ignored Suggestions, with no ignored list there, so that Entity pages stay focused.

## Implementation Decisions

### TLS verification

- Add `verify_tls` (bool, default `true`) to the Check model, the create and update request bodies, and the response. Persist it with a migration that sets existing rows to `true`.
- Applies to `type = http` only. It is ignored for other types. The update path must preserve the stored value when the field is omitted (pointer semantic, as with other optional update fields).
- In the HTTP probe, when `verify_tls` is false and the target scheme is `https`, build the transport with `InsecureSkipVerify: true` and `MinVersion: tls.VersionTLS12`. Annotate with `#nosec G402` / `nolint:gosec` in line with the existing opt-ins, as in `internal/automation/technitium.go` and `internal/checks/probe.go`.
- The `tls` Check type keeps its current behaviour (no verification, inspect expiry).
- Suggestions are created with `verify_tls = true`. A Suggestion carries no verification value of its own. The create form pre-fills `true`, and the operator can change it.
- Surface the setting in the Check create and edit forms (a toggle shown for `http` Checks with an `https://` target) and on the detail page.

### Ignored Suggestions

- Suggestions are still computed on demand. Ignoring stores a dismissal record in a new table, keyed by `entity_type`, `entity_id`, `type`, `target` and `dns_record_type` (empty string when not applicable). The key is unique.
- `computeSuggestions` excludes suggestions with a matching dismissal by default. Coverage by an existing Check still hides a Suggestion regardless of dismissals.
- A changed target yields a different key and therefore a new Suggestion. A dismissal whose Entity is deleted is removed (or becomes inert, and is not listed).
- Ignoring is permanent until restored. It has no expiry.
- It is a plain operator action: no audit event and no webhook or notification.

### API

- `POST /api/v1/checks/suggestions/ignore`: body is the Suggestion key (`entity_type`, `entity_id`, `type`, `target`, optional `dns_record_type`). Idempotent. Returns `204`.
- `DELETE /api/v1/checks/suggestions/ignore`: same body. Restores the Suggestion. Idempotent. Returns `204`.
- `GET /api/v1/checks/suggestions` gains an `ignored` query parameter: `false` (default) lists active Suggestions, `true` lists only Ignored Suggestions.
- The Entity health summary continues to list only non-ignored Suggestions.
- Regenerate the OpenAPI schema and the web client types (`web/src/lib/api/schema.d.ts`).

### UI

- Checks page, suggestions section: each Suggestion gets an Ignore action beside the create action. A "Show ignored" toggle switches the list to Ignored Suggestions, each with a Restore action.
- Entity pages (`EntityChecksPauseSection` and the Entity suggestions list): an Ignore action per Suggestion. No ignored view.
- Follow `docs/ui-design.md` (0px radius, tonal separation).

### Documentation

- `GLOSSARY.md` already defines **Suggestion** and **Ignored Suggestion**. No ADR: the decisions are cheap to reverse.

## Testing Decisions

Test-first, through public interfaces (HTTP API and rendered UI), in the style of the existing `internal/api/checks_test.go`, `checks_entities_test.go` and `web/src/test/checks*.test.tsx`.

- Probe: an HTTP Check against an `httptest` TLS server with a self-signed certificate fails with `verify_tls = true` and passes with `false`. A plain `http://` target is unaffected.
- API: create, update and get round-trip `verify_tls`. The default is `true`, and update preserves the value when the field is omitted.
- Migration: existing Checks end up with `verify_tls = true`.
- Suggestions: ignore removes a Suggestion from the default list and shows it with `ignored=true`. Restore reverses it. Both are idempotent. A changed target produces a new Suggestion. A Suggestion covered by an existing Check does not appear in either list. The Entity health summary omits ignored Suggestions.
- UI: the toggle shows only for `http` + `https://`, and pre-fills `true` when creating from a Suggestion. Ignore and Restore flows and the "Show ignored" toggle on the Checks page. Ignore is present on the Entity page and there is no ignored view.

## Out of Scope

- Verification toggle for the `tls` Check type, or custom CA bundles and certificate pinning.
- Automatically turning verification off after failures.
- Ignore expiry, ignore reasons, or bulk ignore and restore.
- An ignored view on Entity pages.
- Audit events or notifications for ignoring.

## Further Notes

- The existing spec is [.scratch/checks/spec.md](../checks/spec.md). This change extends its Checks and Suggestions stories (16 to 19).
