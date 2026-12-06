# 03: Unprivileged datagram ICMP Ping for IPv4 and IPv6

**What to build:** Operators running Homa without `CAP_NET_RAW` (such as rootless containers on Linux with `ping_group_range` enabled, or macOS) get automatic **ICMP Ping** host discovery via unprivileged datagram ICMP sockets (`SOCK_DGRAM`) for both IPv4 and IPv6 targets, matching the approach used by Homa's ICMP **Checks**. The scanner tries privileged raw IPv4 ICMP first, then unprivileged `SOCK_DGRAM` ICMP (IPv4 and IPv6), and only treats ICMP as unavailable when neither mechanism is permitted. In both raw and unprivileged modes, IPv4 targets retain local ARP neighbor cache lookup for MAC enrichment and L2 liveness fallback when ICMP times out. When raw IPv4 ICMP is selected on a **Scan Run** that also includes IPv6 **Subnets** or explicit IPv6 CIDRs, IPv6 targets are probed via unprivileged `SOCK_DGRAM` ICMPv6 (falling back to TCP connect if ICMPv6 is unavailable and ports are configured).

**Blocked by:** 01: Configurable ICMP Ping toggle on Scan Profiles

**Status:** ready-for-agent

- [x] When **ICMP Ping** is enabled, the active scanner checks ICMP capability in order: (1) privileged raw IPv4 ICMP, (2) unprivileged `SOCK_DGRAM` ICMP (IPv4 and IPv6 on Linux and macOS), (3) unavailable.
- [x] When privileged raw ICMP is denied but unprivileged `SOCK_DGRAM` ICMP is permitted, **Scan Runs** discover live IPv4 and IPv6 hosts via unprivileged ICMP and only port-scan hosts confirmed alive.
- [x] In both privileged raw and unprivileged `SOCK_DGRAM` ICMP modes, IPv4 targets perform local ARP neighbor lookup for MAC enrichment on replies and treat complete local-subnet ARP entries as alive (`arp`) when ICMP times out.
- [x] When privileged raw IPv4 ICMP is selected and targets include IPv6 addresses, IPv6 targets are probed via unprivileged `SOCK_DGRAM` ICMPv6 when available (falling back to TCP connect if ICMPv6 is unavailable and TCP ports are configured).
- [x] When both raw and unprivileged ICMP are unavailable (at capability check or during probing), a **Scan Run** with configured TCP ports emits a warning progress event and falls back to concurrent TCP connect discovery (`discovery_mode: "tcp_connect"` with permission-fallback reason); if no TCP ports are configured, the **Scan Run** fails with a clear permission error.
- [x] The active discovery provider descriptor capabilities and description reflect configurable **ICMP Ping** (raw and unprivileged) with optional TCP port scanning.
- [x] Backend HTTP integration tests (isolating only the network-edge prober seam) verify privileged raw ICMP, unprivileged `SOCK_DGRAM` ICMP for IPv4 and IPv6, ARP fallback on ICMP timeout, and dual-unavailable fallback/failure behavior.
