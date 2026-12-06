# 01: Count a Subnet's DHCP Pool as Occupied in utilization

**What to build:** An operator can enable a per-**Subnet** setting so that the **Subnet**'s **DHCP Pool** counts as **Occupied** in utilization and availability metrics across the API, Overview dashboard, Networks list, and **Subnet** detail page, without double-counting tracked **IP Allocations** inside the pool or altering the **IP Allocations** record count.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] A **Subnet** persists a `count_dhcp_pool` boolean defaulting to `false` for both existing and newly created **Subnets**; omitting `count_dhcp_pool` on partial update preserves its stored value.
- [ ] When a **Subnet** has no **DHCP Pool** configured (on creation or when the pool is cleared on update), `count_dhcp_pool` is automatically stored as `false` rather than failing validation.
- [ ] Subnet utilization exposes `occupied_count` (decimal string for IPv6 precision) alongside `allocated_count`; `allocated_count` remains strictly the count of **IP Allocation** records.
- [ ] When `count_dhcp_pool` is `false` or no **DHCP Pool** is configured, `occupied_count` equals `allocated_count` and existing utilization and `available_count` calculations are unchanged.
- [ ] When `count_dhcp_pool` is `true` with a **DHCP Pool**, `occupied_count` is the deduplicated union of all **IP Allocations** and the **DHCP Pool** (`allocated_count + (dhcp_pool_size - dhcp_allocated_count)`), `utilization_percent` is computed from `occupied_count / total_usable`, and `available_count` subtracts `occupied_count` plus an unallocated gateway only when the gateway is outside the **DHCP Pool**.
- [ ] The Overview dashboard summary reflects `occupied_count` and sorts **Subnets** by the updated `utilization_percent`.
- [ ] The OpenAPI schema and generated web API client types include `count_dhcp_pool` on **Subnets** and `occupied_count` on utilization.
- [ ] The Create/Edit **Subnet** drawer includes a `Count DHCP pool as occupied` toggle directly below DHCP Start / End that is disabled and unchecked whenever no **DHCP Pool** is entered.
- [ ] The utilization bar on the Networks list, **Subnet** detail page, and Overview dashboard displays `occupied_count / total_usable · pct` as a single combined bar, while the **Subnet** detail page keeps `IP Allocations (N)` showing `allocated_count`, unifies the card label to **DHCP Pool**, and shows a read-only `Counted in utilization` indicator when enabled.
- [ ] Unit, HTTP API, and frontend tests cover migration defaults, round-trip create/update/clear behavior, deduplication, gateway inside vs. outside the pool, IPv6 precision, dashboard summary sorting, drawer toggle state, and **Subnet** detail rendering.
