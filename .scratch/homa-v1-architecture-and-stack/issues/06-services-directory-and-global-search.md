# 06: Services Directory & Global Search

**What to build:** A searchable homelab Services and Applications directory plus global cross-entity search. Operators can catalog every application running on their nodes (linking each service to its hosting Node and optional IP Allocation with port, transport protocol, URL, status, app type/signature, tags, and notes) and jump instantly to any Node, Subnet, IP, or Service from a global search bar.

**Blocked by:** 05: Networks, VLANs, Subnets & IPAM Allocations

**Status:** ready-for-agent

- [x] Operators can create, view, update, and delete Services with name, linked Node, optional linked IP Allocation, port, protocol (TCP/UDP/HTTP/HTTPS), URL/path, application type/signature, status, tags, and Markdown notes.
- [x] Service validation ensures any linked IP Allocation belongs to the selected Node (when the IP is node-bound) and validates port ranges cleanly.
- [x] Node detail pages list all Services running on that Node with quick-launch external links where a URL is configured, and the Services directory provides filterable/sortable/paginated TanStack Table browsing by node, status, protocol, app type, and tags.
- [x] A global search API and command-palette/header search bar searches across Nodes, Subnets, IP Allocations (IP and MAC), Services (name, port, URL), and Tags, returning grouped results that navigate directly to the selected entity.
- [x] HTTP-boundary Go tests verify Service CRUD, node/IP relationship integrity, filtering, and cross-entity global search relevance; frontend Vitest + MSW tests verify the Services directory, creation form, and global search navigation.
