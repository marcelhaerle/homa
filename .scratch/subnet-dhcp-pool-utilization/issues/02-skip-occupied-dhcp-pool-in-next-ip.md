# 02: Skip Occupied DHCP Pool in Next Available IP suggestions

**What to build:** When a **Subnet** counts its **DHCP Pool** as **Occupied**, requesting the next available IP skips addresses inside the **DHCP Pool** (failing with `409 Conflict` when no address outside the pool is free), while still allowing operators to manually create or edit **IP Allocations** inside the **DHCP Pool**.

**Blocked by:** 01: Count a Subnet's DHCP Pool as Occupied in utilization

**Status:** ready-for-agent

- [x] When `count_dhcp_pool` is `true` and a **DHCP Pool** is configured, `GET /api/v1/subnets/{id}/next-ip` skips all addresses inside `[dhcp_start, dhcp_end]` (jumping past the range efficiently so large IPv6 pools do not iterate address by address).
- [x] When `count_dhcp_pool` is `true` and all usable addresses outside the **DHCP Pool** (excluding the gateway and existing **IP Allocations**) are taken, `GET /api/v1/subnets/{id}/next-ip` returns `409 Conflict` rather than falling back into the **DHCP Pool**.
- [x] When `count_dhcp_pool` is `false`, `GET /api/v1/subnets/{id}/next-ip` retains its existing behavior (does not skip the **DHCP Pool** and reports `in_dhcp_range`).
- [x] Operators can still manually create and update **IP Allocations** inside `[dhcp_start, dhcp_end]` when `count_dhcp_pool` is `true`, keeping `in_dhcp_range: true` and without inflating `occupied_count`.
- [x] Unit and HTTP API tests cover skipping the **DHCP Pool**, jumping over large IPv6 pools, `409 Conflict` on non-pool exhaustion, unchanged behavior when disabled, and manual **IP Allocation** inside an **Occupied** **DHCP Pool**.
