# 04: Hierarchical Nodes, Shared Tags & Markdown Notes

**What to build:** The core homelab asset inventory experience: operators can create, inspect, organize, filter, and edit hierarchical Nodes (bare-metal servers, hypervisors, VMs, LXCs, routers, switches, appliances, IoT devices) with parent-child relationships (such as a Proxmox host owning multiple VMs and LXCs), annotate any entity with shared Tags and rendered Markdown Notes, and browse assets in a fast NetBox-style data table with multi-column filtering, sorting, and pagination.

**Blocked by:** 02: Local Authentication, First-Run Bootstrap & API Tokens

**Status:** ready-for-agent

- [x] Operators can create, view, update, and delete Nodes with name, node type (bare-metal, VM, LXC, network device, appliance, other), status, optional parent Node, tags, and Markdown notes.
- [x] Parent-child Node validation prevents self-parenting and cyclic hierarchies, and node detail views display both parent lineage and child nodes (plus a collapsible tree or hierarchy view alongside the table view).
- [x] Shared Tags can be created, colored, assigned to/removed from Nodes, and used as filters; Markdown Notes render safely on detail pages and persist edits cleanly.
- [x] The Nodes list page provides NetBox-style TanStack Table multi-column filtering (type, status, tag, parent, search text), sorting, and server-backed pagination.
- [x] HTTP-boundary Go tests verify Node CRUD, hierarchy cycle rejection, tag assignment/filtering, pagination/sorting, and Markdown note persistence against real SQLite.
- [x] Frontend Vitest + MSW tests verify creating/editing hierarchical Nodes, applying table filters/sorting, managing tags, and viewing Markdown notes.
