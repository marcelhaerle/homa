# 03: DNS, ICMP and TLS-cert Check types

**What to build:** Operators can monitor DNS entries, host reachability and certificate expiry by adding DNS, ICMP ping and TLS-certificate **Checks**.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP)

**Status:** ready-for-agent

- [ ] DNS Checks query a name (record type, optional chosen resolver) and support Conditions on the answer (equals expected value, contains) and response time, with a default Condition.
- [ ] ICMP Checks ping a host using unprivileged mode, with Conditions on reachability and response time. When the environment doesn't allow it, the Check reports a clear, actionable error, and the privilege requirement is documented.
- [ ] TLS-certificate Checks connect to a host and port and support a days-remaining Condition (default 14 days).
- [ ] All three types work with the existing runner, Health, results, API and UI (type-specific form fields and Condition options).
- [ ] DNS and ICMP are tested through a fake network layer in the style of the existing `fakeNetProber`; TLS is tested against a loopback TLS listener with controlled certificate expiry. Tests run at the HTTP boundary, and frontend tests cover the new form fields.
