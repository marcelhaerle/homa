# 05: Networks, VLANs, Subnets & IPAM Allocations

**What to build:** Homelab IP Address Management (IPAM) supporting both IPv4 and IPv6. Operators can define Networks/VLANs with CIDR subnets, gateways, and optional DHCP range bounds, inspect real-time subnet utilization, allocate static/DHCP/reserved/VIP IP addresses linked to Nodes and MAC addresses, and let Homa validate CIDR boundaries/overlaps and suggest the next available IP automatically.

**Blocked by:** 04: Hierarchical Nodes, Shared Tags & Markdown Notes

**Status:** ready-for-agent

- [ ] Operators can create, view, update, and delete Networks/Subnets with name, VLAN ID, IPv4 or IPv6 CIDR prefix, gateway, optional DHCP pool start/end, description, tags, and Markdown notes.
- [ ] Subnet creation and updates validate CIDR syntax via Go's `net/netip`, enforce gateway/DHCP range containment within the subnet, and reject overlapping subnets within the same network/VLAN scope (or warn/block consistently per uniqueness rules).
- [ ] Operators can create, update, and delete IP Allocations within a subnet (address, MAC address, allocation type: static, DHCP, reserved, VIP, optional linked Node, status, notes), with automatic validation rejecting duplicate IPs in a subnet or addresses outside the subnet CIDR.
- [ ] Subnet views display utilization summaries (allocated vs. total usable addresses, DHCP range indicators) and provide a one-click "Next Available IP" endpoint and UI action that skips network/broadcast/gateway/allocated addresses.
- [ ] Node detail pages display all IP allocations assigned to that Node, and IPAM grids support filtering by subnet, status, allocation type, and search by IP or MAC.
- [ ] HTTP-boundary Go tests verify IPv4 and IPv6 CIDR math, overlap/containment validation, duplicate IP rejection, utilization counts, and next-available-IP selection; frontend Vitest + MSW tests verify subnet creation, IP allocation with next-free-IP prefill, and IPAM grid filtering.
