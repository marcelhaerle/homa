# 07: DNS Zones/Records & Reverse Proxy Routes Inventory

**What to build:** Desired-state inventory modeling for DNS and reverse proxy routing tied directly into the rest of the homelab inventory. Operators can manage DNS Zones and Records (A, AAAA, CNAME, TXT, SRV, etc.) linked to IP Allocations or Services—so updating an IP immediately surfaces affected DNS records—and manage Reverse Proxy Routes mapping external/internal domains to upstream Services (with TLS options and custom Caddy directive snippets), all integrated with tags, notes, and global search.

**Blocked by:** 06: Services Directory & Global Search

**Status:** ready-for-agent

- [x] Operators can create, view, update, and delete DNS Zones (zone name, default TTL, optional target assignment, tags, notes) and DNS Records (type, name, value or dynamic link to an IP Allocation/Service, TTL, managed ownership flag, notes).
- [x] When a DNS Record is linked to an IP Allocation or Service, Homa resolves its desired value dynamically from the linked asset and highlights impacted DNS records whenever the underlying IP address changes.
- [x] Operators can create, view, update, and delete Reverse Proxy Routes specifying hostname/domain, either a linked upstream Service or an explicit upstream URL, target assignment, TLS mode (auto, internal, off, custom), optional custom Caddy directive snippet, enabled toggle, tags, and notes.
- [x] Validation prevents conflicting duplicate hostnames on the same reverse proxy target and rejects malformed record values (e.g., invalid IPv4 for an A record or invalid IPv6 for an AAAA record).
- [x] DNS Zones/Records and Reverse Proxy Routes are searchable via global search, linked visibly from Service and IP detail pages, and manageable through filterable/sortable TanStack Tables.
- [x] HTTP-boundary Go tests verify DNS and Reverse Proxy Route CRUD, validation rules, dynamic IP-link resolution, and global search inclusion; frontend Vitest + MSW tests verify DNS record linking and Reverse Proxy Route management flows.
