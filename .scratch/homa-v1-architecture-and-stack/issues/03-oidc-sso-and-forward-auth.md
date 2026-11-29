# 03: OIDC SSO & Forward-Auth Header Authentication

**What to build:** Seamless homelab SSO integration so operators using identity providers like Pocket ID, Authentik, or Authelia can sign into Homa via OpenID Connect (authorization code flow) or authenticate transparently via trusted reverse-proxy forward-auth headers, with strict trusted-proxy CIDR enforcement so forged headers from untrusted clients are rejected.

**Blocked by:** 02: Local Authentication, First-Run Bootstrap & API Tokens

**Status:** ready-for-agent

- [x] Operators can configure an OIDC provider (issuer URL, client ID, client secret, display name, auto-provision behavior) and sign in via a "Sign in with SSO" option on the login screen using the OIDC authorization-code flow with state/nonce validation.
- [x] OIDC login maps or provisions the corresponding Homa user account and issues a normal Homa session while keeping local admin login available as a fallback.
- [x] Operators can enable Forward-Auth header authentication with configurable identity headers (user/email/display name) and an explicit list of trusted proxy CIDRs.
- [x] Forward-Auth headers are accepted only when the request originates from a configured trusted proxy CIDR; identical headers sent from an untrusted source IP are ignored and cannot bypass authentication.
- [x] HTTP-boundary Go tests verify the complete OIDC authorization-code flow against an in-process fake OIDC `httptest.Server` (discovery, token exchange, JWKS verification) as well as Forward-Auth acceptance from trusted CIDRs and rejection from untrusted IPs.
- [x] Frontend Vitest + MSW tests verify SSO login button rendering when OIDC is enabled and Settings UI controls for OIDC and Forward-Auth configuration.
