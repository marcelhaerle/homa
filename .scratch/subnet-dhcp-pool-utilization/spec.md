# Subnets: Count DHCP Pool as Occupied in Utilization

Status: ready-for-agent

## Problem Statement

A **Subnet**'s utilization currently counts only tracked **IP Allocation** records (`allocated_count / total_usable`). On subnets with a large **DHCP Pool** where dynamic leases are not individually tracked, utilization looks artificially low, `available_count` includes the pool's free addresses, and `next-ip` suggests addresses inside the **DHCP Pool**.

## Solution

Add a per-**Subnet** boolean option (`count_dhcp_pool`, default `false`) that treats the **Subnet**'s **DHCP Pool** as **Occupied**.

When enabled on a **Subnet** that has a **DHCP Pool**:

1. **Occupied** count (`occupied_count`) equals the deduplicated union of all **IP Allocations** and the **DHCP Pool**.
2. `utilization_percent` is computed from `occupied_count / total_usable`, and `available_count` shrinks by the unallocated portion of the **DHCP Pool** (without double-subtracting a gateway that falls inside the pool).
3. `GET /api/v1/subnets/{id}/next-ip` skips addresses inside the **DHCP Pool** and returns `409 Conflict` if no address outside the pool is free.
4. `allocated_count` continues to reflect strictly the count of **IP Allocation** records, and operators may still manually create/edit **IP Allocations** inside the **DHCP Pool**.

## User Stories

1. As an operator, I want to enable counting a **Subnet**'s **DHCP Pool** as **Occupied** on a per-**Subnet** basis, so that unmanaged or dynamic VLANs reflect their true reserved capacity while subnets where I track individual DHCP reservations keep current behavior.
2. As an operator, I want existing **Subnets** to keep `count_dhcp_pool = false` after the upgrade, so that existing utilization metrics do not change unexpectedly.
3. As an operator, I want **IP Allocations** that fall inside the **DHCP Pool** to never be double-counted, so that utilization remains accurate when I document reservations or leases inside the pool.
4. As an operator, I want `available_count` and "Next available IP" (`next-ip`) to treat an enabled **DHCP Pool** as unavailable, so that Homa does not suggest pool addresses for static assignments.
5. As an operator, I want to still be allowed to manually create or edit **IP Allocations** inside the **DHCP Pool** (with the existing `in_dhcp_range` warning), so that I can still document DHCP reservations or discovered leases.
6. As an operator, I want the toggle in the Create/Edit **Subnet** drawer directly below the DHCP Start / End fields, disabled when no **DHCP Pool** is entered, so that it is only offered when relevant.
7. As an operator, I want a read-only indicator on the **Subnet** detail page's **DHCP Pool** card when the option is enabled, so that I can see at a glance whether the pool is included in utilization.
8. As an operator, I want the utilization bar on the Networks list, **Subnet** detail page, and Overview dashboard to show the combined **Occupied** count and percentage, while the `IP Allocations (N)` heading continues showing the count of **IP Allocation** records.

## Implementation Decisions

### Database & Domain Model

- Add a migration adding `count_dhcp_pool INTEGER NOT NULL DEFAULT 0` to the `subnets` table. Existing rows default to `0` (`false`).
- Add `CountDHCPPool bool` (`json:"count_dhcp_pool"`) to `Subnet`, `CreateSubnetInput`, and `UpdateSubnetInput` (`*bool`, preserving the stored value when omitted on partial update).
- When `dhcp_start` and `dhcp_end` are empty (either on create or when cleared via update), automatically normalize `count_dhcp_pool` to `false` rather than returning a validation error, so a stale flag never silently re-activates if a **DHCP Pool** is added later.

### Utilization & Next-IP Math

- Add `OccupiedCount string` (`json:"occupied_count"`) to `SubnetUtilization` (decimal string via `big.Int` for IPv6 precision, matching `total_usable`, `available_count`, and `dhcp_pool_size`).
- Keep `AllocatedCount int` (`json:"allocated_count"`) strictly as `len(allocs)` (all **IP Allocation** types and statuses, unchanged).
- In `computeUtilization`:
  - When `count_dhcp_pool` is `false` or no **DHCP Pool** is configured: `occupied = allocatedCount`, and `reservedGateway` behaves as today (`1` if `gateway != ""` and no allocation exists for it, else `0`).
  - When `count_dhcp_pool` is `true` and a **DHCP Pool** `[dhcp_start, dhcp_end]` is configured:
    - `unallocatedPool = dhcpPoolSize - dhcpAllocatedCount` (clamped `>= 0`).
    - `occupied = allocatedCount + unallocatedPool` (equivalently the union of all **IP Allocations** and the **DHCP Pool**).
    - `reservedGateway = 1` only when `gateway != ""`, no **IP Allocation** exists for it, **and** `gateway` is not inside `[dhcp_start, dhcp_end]`.
  - `available = max(0, totalUsable - occupied - reservedGateway)`.
  - `utilization_percent` = `math.Round((occupied * 100 / totalUsable) * 10) / 10`, clamped to `<= 100` (computed with 128-bit `big.Float`).
- In `findNextAvailableIP`:
  - Pass `dhcpStart`, `dhcpEnd`, and `countDHCPPool`.
  - When `countDHCPPool` is `true` and a **DHCP Pool** is configured, skip any address inside `[dhcp_start, dhcp_end]` (jumping past `dhcpEnd` for efficiency on large ranges, especially IPv6).
  - If no address outside the **DHCP Pool** is free, return `false` so the API returns `409 Conflict` (no fallback into the pool).
- `DashboardSummary` (`internal/inventory/dashboard.go`) passes `sub.CountDHCPPool` to `computeUtilization` so Overview utilization and sorting automatically reflect the setting.

### API

- `POST /api/v1/subnets` accepts optional `count_dhcp_pool` (bool, default `false`).
- `PATCH /api/v1/subnets/{id}` accepts optional `count_dhcp_pool` (`*bool`).
- `GET /api/v1/subnets`, `GET /api/v1/subnets/{id}`, and `GET /api/v1/dashboard/summary` include `occupied_count` in `utilization`, and subnet responses include `count_dhcp_pool`.
- Regenerate the OpenAPI schema and web API types (`web/src/lib/api/schema.d.ts`).

### UI

- **Create/Edit Subnet drawer**: add a `Count DHCP pool as occupied` checkbox/toggle directly beneath `DHCP Start` / `DHCP End`. Disable and uncheck it when `DHCP Start` / `DHCP End` are empty.
- **UtilizationBar & helpers (`web/src/lib/ipam.ts`, `web/src/components/ipam/UtilizationBar.tsx`)**: display `{occupied_count} / {total_usable} · {pct}` with a single combined progress bar across Networks list, **Subnet** detail, and Overview dashboard.
- **Subnet Detail page (`web/src/routes/SubnetDetailPage.tsx`)**:
  - Unify the "DHCP Range" summary card heading to **DHCP Pool** (matching `GLOSSARY.md` and the Networks table).
  - Show a subtle read-only indicator (`Counted in utilization`) on the **DHCP Pool** card when `subnet.count_dhcp_pool` is `true`.
  - Keep `IP Allocations ({subnet.utilization.allocated_count})` showing the record count.
- Follow `docs/ui-design.md` (`0px` radius, tonal separation).

### Documentation

- `GLOSSARY.md` defines **Subnet**, **IP Allocation**, **DHCP Pool**, and **Occupied** under `## Networking`. No ADR is required.

## Testing Decisions

Test-first, through public interfaces (unit tests on CIDR math, HTTP API integration tests, and rendered UI tests):

- **CIDR / Utilization math** (`internal/inventory/cidr_test.go`):
  - Disabled flag preserves existing counts (`occupied_count == allocated_count`).
  - Enabled flag with zero allocations inside pool: `occupied_count = allocated + pool_size`, `available_count` reduced accordingly.
  - Enabled flag with allocations inside pool: deduplicated union (no double-counting).
  - Enabled flag with unallocated gateway inside pool vs. outside pool: gateway is not double-subtracted when inside the pool.
  - IPv6 subnet with a large **DHCP Pool** exceeding `int64` computes `occupied_count`, `available_count`, and `utilization_percent` without overflow.
  - `findNextAvailableIP` skips `[dhcp_start, dhcp_end]` when enabled, jumps over large pools efficiently, and returns `false` when only pool addresses remain.
- **API** (`internal/api/ipam_test.go`, `internal/api/dashboard_test.go`):
  - Create, get, list, and partial update round-trip `count_dhcp_pool`; omitted field on `PATCH` preserves stored value.
  - Clearing `dhcp_start`/`dhcp_end` automatically resets `count_dhcp_pool` to `false`.
  - `GET /api/v1/subnets/{id}/next-ip` skips the **DHCP Pool** when enabled and returns `409 Conflict` when non-pool addresses are exhausted.
  - Manual `POST /api/v1/subnets/{id}/ips` inside the **DHCP Pool** still succeeds with `in_dhcp_range: true` and does not inflate `occupied_count`.
  - `GET /api/v1/dashboard/summary` reflects `occupied_count` and sorts by updated `utilization_percent`.
- **UI** (`web/src/test/`):
  - Subnet form drawer disables/unchecks the toggle when DHCP fields are empty and submits `count_dhcp_pool` when enabled.
  - Subnet detail page shows `Counted in utilization` on the **DHCP Pool** card when enabled, renders `occupied_count` in the utilization bar, and keeps `IP Allocations ({allocated_count})` unchanged.

## Out of Scope

- Global IPAM setting or global default with per-**Subnet** override.
- Segmented/stacked utilization bar visually splitting **IP Allocations** from **DHCP Pool** capacity.
- Inline toggle switch directly on the **Subnet** detail page or Networks table.
- Blocking manual **IP Allocations** inside the **DHCP Pool** or changing which allocation types/statuses count toward utilization.
- Multiple **DHCP Pools** per **Subnet**.
