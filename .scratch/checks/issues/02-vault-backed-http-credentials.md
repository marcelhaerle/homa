# 02: Vault-backed HTTP credentials

**What to build:** Operators can check authenticated HTTP endpoints. Authorization headers, basic-auth credentials and custom header values are stored in the existing encrypted secrets vault and never exposed in clear text.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP)

**Status:** ready-for-agent

- [x] An HTTP **Check** can have an Authorization header, basic-auth credentials and custom headers, entered in the UI and via the API.
- [x] Secret values are stored through the existing vault and masked in every API response and in the UI (as the webhook secrets are); editing without re-entering a value keeps the stored one.
- [x] The runner sends the stored credentials on each run, and a Check against a loopback endpoint that requires them passes only with the right credentials.
- [x] Deleting a Check removes its stored secrets.
- [x] Go tests at the HTTP boundary cover masking, retention of unchanged secrets, authenticated pass/fail against a loopback listener, and cleanup; frontend tests cover the masked inputs.
