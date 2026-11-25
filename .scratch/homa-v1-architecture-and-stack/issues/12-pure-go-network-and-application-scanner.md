# 12: Pure-Go Network & Application Scanner

**What to build:** Active, zero-external-binary network and homelab application scanning. Operators can configure scan profiles targeting specific subnets/CIDRs on demand or on a recurring cron schedule, run Homa's pure-Go scanner (ARP/ICMP host discovery with automatic graceful fallback to TCP connect probes when unprivileged, concurrent port scanning, reverse DNS/mDNS, TLS certificate SAN inspection, and HTTP title/header/favicon app fingerprinting), and watch live progress and raw discoveries stream in real time via SSE.

**Blocked by:** 05: Networks, VLANs, Subnets & IPAM Allocations, 09: In-Process Job Runner, Cron Scheduler, Audit History & SSE Live Logs

**Status:** ready-for-agent

- [ ] A compiled-in Discovery Provider interface abstracts scan execution and normalized discovery findings (hosts, MACs, IPs, open ports, hostnames, TLS SANs, application fingerprints) so future API collectors (Docker, Proxmox) and remote VLAN agents fit the same pipeline.
- [ ] Operators can create, edit, delete, schedule (cron), and manually trigger Scan Profiles targeting one or more inventory Subnets or explicit CIDRs with configurable port sets and concurrency limits.
- [ ] The built-in pure-Go active scanner discovers live hosts via ARP/ICMP when permitted and falls back automatically to concurrent TCP connect scanning when running without `CAP_NET_RAW`, logging the active discovery mode clearly.
- [ ] For each discovered live host and open port, the scanner extracts hostnames (reverse DNS/mDNS), TLS certificate SANs, and HTTP headers/HTML titles/favicons to fingerprint common homelab applications (e.g., Proxmox, Home Assistant, Grafana, Jellyfin, Technitium, Portainer, Caddy).
- [ ] Scan runs persist structured findings per run and stream live host/port progress counters and log events over SSE to the Scan UI.
- [ ] HTTP-boundary Go tests exercise scan profile CRUD, scheduled/on-demand scan execution, unprivileged fallback, and HTTP/TLS app fingerprinting deterministically via a thin network-probe edge seam and loopback TCP/HTTP/TLS test listeners; frontend Vitest + MSW tests verify scan profile configuration, manual scan triggering, and live SSE progress display.
