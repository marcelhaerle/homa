# 06: Linked Entities, Entity Health and suggestions

**What to build:** Checks tie into the inventory. A **Check** can link to an **Entity**, Entities show their **Health**, Homa suggests Checks for them, and a Check tells the operator when its target has drifted from the linked Entity.

**Blocked by:** 01: Check Entity, runner and Health (HTTP + TCP), 03: DNS, ICMP and TLS-cert Check types

**Status:** ready-for-agent

- [x] A Check can optionally link to one Entity (Node, Service, DNS Record, Proxy Route or other); an Entity can have many Checks; the Check keeps its own target value.
- [x] Deleting the linked Entity unlinks the Check, keeps it running, and flags it as orphaned.
- [x] Entity pages show a Checks section and a derived **Health**: the worst of the enabled linked Checks (Healthy, Unhealthy, Unknown when no Checks or none has run, Paused). It does not cascade between Entities.
- [x] Homa suggests Checks per Entity type (Node → ICMP to its primary IP; Service with a URL → HTTP 2xx; Service with only a TCP port → TCP; DNS Record A/AAAA/CNAME → DNS query for its value; Proxy Route → HTTPS plus TLS expiry of 14 days; DNS Zone → none), shown on the Entity page and in a review list with one-click create. Suggestions are never created automatically and disappear once a Check covers the target.
- [x] When the linked Entity's address differs from the Check's target, the Check shows a drift hint with a one-click update to the current value; nothing changes silently.
- [x] Go tests at the HTTP boundary cover linking, orphaning, Health roll-up states, suggestion rules and hiding, and drift and update; frontend tests cover the Entity page section, review list and drift hint.
