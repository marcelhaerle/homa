# Homa

A self-hosted homelab inventory, discovery, and automation control plane. This glossary covers the language used for the inventory and the documentation that lives alongside it.

## Inventory

**Entity**:
Any object tracked in the inventory, such as a Node, **Subnet**, **IP Allocation**, Service, DNS Zone, DNS Record, **Proxy Route**, **Automation Target**, or **Check**, including entity types added in the future.
_Avoid_: Object, item, asset, resource

## Networking

**Subnet**:
A CIDR network block tracked as an **Entity**, with an optional gateway and optional **DHCP Pool**.
_Avoid_: Network, CIDR block, VLAN

**IP Allocation**:
A tracked IP address record within a **Subnet** (static, DHCP, reserved, or VIP).
_Avoid_: Lease, IP entry, host IP

**DHCP Pool**:
The contiguous range of usable addresses in a **Subnet** set aside for dynamic assignment.
_Avoid_: DHCP range, lease pool, dynamic range

**Occupied**:
The count of usable addresses in a **Subnet** treated as taken for utilization — all **IP Allocations**, plus the unallocated portion of the **DHCP Pool** when the **Subnet** counts its **DHCP Pool** as occupied. Distinct from the count of **IP Allocations**.
_Avoid_: Used, consumed

## Discovery

**Scan Profile**:
A saved discovery configuration targeting one or more **Subnets** or explicit CIDRs, with optional **ICMP Ping** host discovery, an optional TCP port list, concurrency and timeout limits, and an optional schedule.
_Avoid_: Scanner config, discovery job

**Scan Run**:
One execution of a **Scan Profile**, recording its active discovery mode, progress counters, and resulting **Scan Findings**.
_Avoid_: Scan job, sweep

**Scan Finding**:
A live host observed during a **Scan Run**, including its IP address, optional MAC address, hostnames, discovery method, and any open TCP ports and application fingerprints.
_Avoid_: Host result, discovered asset

**ICMP Ping**:
Host liveness discovery using ICMP Echo requests before optional TCP port scanning.
_Avoid_: Ping sweep, raw probe

## Monitoring

**Check**:
An operator-defined, recurring probe with a type, a target, an interval, and one or more **Conditions**. It is itself an **Entity** (so it can be mentioned and searched). Its target is its own value, not derived from the linked **Entity**. It exists independently and may optionally link to one **Entity**; an **Entity** can have many **Checks**. Homa may suggest a **Check** for an **Entity**, but only the operator creates it.
_Avoid_: Monitor, probe, test, endpoint

**Suggestion**:
A **Check** Homa proposes for an **Entity** that no existing **Check** covers. It is computed on demand and never becomes a **Check** unless the operator creates it.
_Avoid_: Recommendation, auto-check

**Ignored Suggestion**:
A **Suggestion** the operator has dismissed. It stays hidden until the operator restores it, and is identified by its **Entity**, type, and target. A changed target yields a new **Suggestion**.
_Avoid_: Dismissed, muted, snoozed

**Condition**:
One typed criterion a **Check** evaluates on each run (a field, an operator, and a value). A **Check** passes only when all of its **Conditions** hold.
_Avoid_: Assertion, rule, expression

**Check Result**:
The recorded outcome of one run of a **Check**: pass or fail, plus its response time. Distinct from the scan-observed online state and last-seen time on an **Entity**.
_Avoid_: Heartbeat, ping, status

**Health**:
The state of a **Check** (Healthy or Unhealthy), derived from its **Check Results**. It flips to Unhealthy only after a set number of consecutive failures and back to Healthy after a set number of consecutive successes. An **Entity**'s **Health** is derived from its linked **Checks**.
_Avoid_: Uptime (a percentage of time Healthy over a window), online (scan-observed, separate)

## Documentation

**Page**:
A first-class, long-form Markdown document in the **Wiki**. It exists independently of any **Entity** and may have one optional parent **Page**, which forms a tree.
_Avoid_: Article, document, wiki entry

**Wiki**:
The collection of all **Pages**.
_Avoid_: Knowledge base, docs

**Path**:
A **Page**'s address in the **Wiki**, made of its own slug and the slugs of its ancestor **Pages** (e.g. `network/vlans/iot`). It changes when the **Page** or an ancestor is renamed or moved.
_Avoid_: URL, route, slug (a slug is one segment of a Path)

**Mention**:
A link inside a **Page**'s content that points at an **Entity** or another **Page**. Mentions are the only way a **Page** relates to anything else.
_Avoid_: Reference, related entity, attachment

**Backlink**:
A **Mention** seen from the target's side: the list of **Pages** that mention a given **Entity** or **Page**.
_Avoid_: Referenced by, related pages

**Notes**:
The short, single Markdown field on an individual **Entity**, kept separate from the **Wiki**.
_Avoid_: Description, comments

## Automation

**Automation Provider**:
A compiled-in integration for a specific infrastructure system (such as Technitium DNS, Caddy, or miniprox) that knows how to validate configuration, test connectivity, render desired state, inspect live remote state, compute a plan, and apply changes.
_Avoid_: Driver, plugin, adapter, integration

**Automation Target**:
A configured instance of an **Automation Provider** tracked as an **Entity**, holding its connection settings, encrypted credentials, sync status, and optional Auto-Sync preference.
_Avoid_: Destination, endpoint, sync target, server config

**Proxy Route**:
An **Entity** mapping an external or internal hostname (exact or leading wildcard) to an upstream Service or explicit URL, optionally assigned to a reverse-proxy **Automation Target**.
_Avoid_: Virtual host, ingress, site block, reverse proxy rule

**Unmanaged Resource**:
A live entry present on a remote **Automation Target** that was not created by Homa and is preserved untouched during reconciliation.
_Avoid_: External entry, orphan, manual override
