# Homa

A self-hosted homelab inventory, discovery, and automation control plane. This glossary covers the language used for the inventory and the documentation that lives alongside it.

## Inventory

**Entity**:
Any object tracked in the inventory, such as a Node, Subnet, IP Allocation, Service, DNS Zone, DNS Record, Proxy Route, or Automation Target, including entity types added in the future.
_Avoid_: Object, item, asset, resource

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
