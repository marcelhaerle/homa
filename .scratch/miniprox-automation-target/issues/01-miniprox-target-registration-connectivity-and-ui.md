# 01: Register miniprox Automation Target with Connectivity Test and Target UI

**What to build:** Enable operators to register, configure, edit, view, and test connectivity against a `miniprox Reverse Proxy` **Automation Target** end-to-end across Homa's backend provider registry, Automation API, and Automation Targets UI.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Register a compiled-in `miniprox` **Automation Provider** in the default provider registry with type `miniprox`, display name `"miniprox Reverse Proxy"`, category `reverse_proxy`, and `SupportsAutoSync: true`.
- [ ] Expose `miniprox` configuration fields (`base_url` required URL, optional `insecure_skip_verify` boolean defaulting to `false`, optional `timeout_seconds` number `1–120` defaulting to `10`) and a required write-only encrypted `api_token` secret field.
- [ ] Validate `miniprox` target configuration on create and update (`base_url` must be a valid HTTP/HTTPS URL, `timeout_seconds` in bounds, `api_token` present) while allowing non-secret edits without re-entering `api_token`.
- [ ] Implement read-only `TestConnection` calling `GET /api/v1/routes` with `Authorization: Bearer <api_token>` (without mutating remote state), reporting latency, endpoint host, and visible `routes_count` on success, and clear, token-sanitized errors for unreachable host, `401 Unauthorized` (including `ErrorResponse.error` when present), unexpected HTTP status, or invalid JSON.
- [ ] Update the Automation Targets UI (provider options, target form drawer, and target list endpoint formatter) so operators can create and edit `miniprox` targets with masked `api_token`, see `base_url` in the targets table, and trigger connectivity tests.
- [ ] Keep `RenderDesiredState`, `InspectRemoteState`, `ComputePlan`, and `ApplyPlan` safely stubbed (returning not-implemented) until Ticket 02.
- [ ] Verify end-to-end via full-stack HTTP API integration tests (against an in-process fake `miniprox` Control-Plane `httptest.Server`) and React Testing Library + MSW UI tests.
