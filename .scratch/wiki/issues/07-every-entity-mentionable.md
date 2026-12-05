# 07: Every Entity Type Mentionable

**What to build:** Operators can mention any part of their lab in a **Page**. Subnets, IP Allocations, Services, DNS Zones, DNS Records, Proxy Routes, and Automation Targets join Nodes and Pages in the mentionable registry, so they appear in the `[[`/`@` autocomplete and render as chips. A **completeness test** makes "all future Entities are mentionable" an enforced rule: adding an Entity type without registering it fails the build.

**Blocked by:** 06: Mentions Tracer Bullet: Nodes & Pages

**Status:** ready-for-agent

- [x] The registry covers `subnet`, `ip`, `service`, `dns_zone`, `dns_record`, `proxy_route`, and `automation_target`, each with label resolution, autocomplete search, and a detail URL.
- [x] Labels are meaningful for types without a unique name, for example a Service with its hosting node (`pve01 / ssh`), an IP Allocation with its subnet, and a DNS Record with its type and zone.
- [x] Types without a dedicated detail page (DNS Records, Proxy Routes, Automation Targets) get a detail URL that opens their list page with that item's drawer open.
- [x] Autocomplete results are grouped or labeled by type, and context disambiguates results with the same label.
- [x] A completeness test enumerates every Entity type known to the inventory and fails if any is missing from the registry.
- [x] HTTP-boundary Go tests cover autocomplete, label resolution, and deleted-target handling for each newly registered type, plus the completeness test.
- [x] Vitest + MSW tests cover mentioning at least one type without a detail page and following its chip to the item's drawer.
