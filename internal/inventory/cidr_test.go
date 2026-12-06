package inventory

import (
	"net/netip"
	"testing"

	"homa/internal/db"
)

func TestComputeUtilizationDHCPPoolDisabledOrUnconfigured(t *testing.T) {
	t.Parallel()

	prefix := netip.MustParsePrefix("10.0.10.0/24")
	allocs := []db.IPAllocationRecord{
		{Address: "10.0.10.10"},
		{Address: "10.0.10.105"},
	}

	// Disabled with DHCP pool configured: occupied_count == allocated_count.
	disabled := computeUtilization(prefix, "10.0.10.1", "10.0.10.100", "10.0.10.199", false, allocs)
	if disabled.AllocatedCount != 2 {
		t.Fatalf("expected allocated_count=2, got %d", disabled.AllocatedCount)
	}
	if disabled.OccupiedCount != "2" {
		t.Fatalf("expected occupied_count=2, got %q", disabled.OccupiedCount)
	}
	if disabled.AvailableCount != "251" {
		t.Fatalf("expected available_count=251 (254 - 2 - 1 unallocated gw), got %q", disabled.AvailableCount)
	}
	if disabled.UtilizationPercent != 0.8 {
		t.Fatalf("expected utilization_percent=0.8, got %v", disabled.UtilizationPercent)
	}
	if disabled.DHCPPoolSize != "100" || disabled.DHCPAllocatedCount != 1 {
		t.Fatalf("expected dhcp pool 1/100, got %d/%s", disabled.DHCPAllocatedCount, disabled.DHCPPoolSize)
	}

	// Enabled flag with no DHCP pool configured: behaves identically to disabled.
	noPool := computeUtilization(prefix, "10.0.10.1", "", "", true, allocs)
	if noPool.OccupiedCount != "2" || noPool.AvailableCount != "251" || noPool.UtilizationPercent != 0.8 {
		t.Fatalf("expected no-pool enabled utilization to match disabled, got %+v", noPool)
	}
}

func TestComputeUtilizationDHCPPoolEnabledWithoutOverlap(t *testing.T) {
	t.Parallel()

	prefix := netip.MustParsePrefix("10.0.10.0/24")
	allocs := []db.IPAllocationRecord{
		{Address: "10.0.10.10"},
		{Address: "10.0.10.11"},
	}

	// 2 allocations outside pool + 100 pool addresses = 102 occupied.
	// Unallocated gateway 10.0.10.1 is outside pool => available = 254 - 102 - 1 = 151.
	// Utilization = round((102 * 100 / 254) * 10) / 10 = round(401.57...) / 10 = 40.2.
	util := computeUtilization(prefix, "10.0.10.1", "10.0.10.100", "10.0.10.199", true, allocs)
	if util.AllocatedCount != 2 {
		t.Fatalf("expected allocated_count=2, got %d", util.AllocatedCount)
	}
	if util.OccupiedCount != "102" {
		t.Fatalf("expected occupied_count=102, got %q", util.OccupiedCount)
	}
	if util.AvailableCount != "151" {
		t.Fatalf("expected available_count=151, got %q", util.AvailableCount)
	}
	if util.UtilizationPercent != 40.2 {
		t.Fatalf("expected utilization_percent=40.2, got %v", util.UtilizationPercent)
	}
}

func TestComputeUtilizationDHCPPoolDeduplicatesAllocationsInsidePool(t *testing.T) {
	t.Parallel()

	prefix := netip.MustParsePrefix("10.0.10.0/24")
	allocs := []db.IPAllocationRecord{
		{Address: "10.0.10.10"},  // outside pool
		{Address: "10.0.10.100"}, // inside pool (start boundary)
		{Address: "10.0.10.150"}, // inside pool
		{Address: "10.0.10.199"}, // inside pool (end boundary)
	}

	// 4 total allocations (3 inside pool of 100): union is 1 + 100 = 101 occupied.
	// Unallocated gateway 10.0.10.1 outside pool => available = 254 - 101 - 1 = 152.
	// Utilization = round((101 * 100 / 254) * 10) / 10 = 39.8.
	util := computeUtilization(prefix, "10.0.10.1", "10.0.10.100", "10.0.10.199", true, allocs)
	if util.AllocatedCount != 4 {
		t.Fatalf("expected allocated_count=4, got %d", util.AllocatedCount)
	}
	if util.DHCPAllocatedCount != 3 {
		t.Fatalf("expected dhcp_allocated_count=3, got %d", util.DHCPAllocatedCount)
	}
	if util.OccupiedCount != "101" {
		t.Fatalf("expected occupied_count=101, got %q", util.OccupiedCount)
	}
	if util.AvailableCount != "152" {
		t.Fatalf("expected available_count=152, got %q", util.AvailableCount)
	}
	if util.UtilizationPercent != 39.8 {
		t.Fatalf("expected utilization_percent=39.8, got %v", util.UtilizationPercent)
	}
}

func TestComputeUtilizationGatewayInsideVsOutsideDHCPPool(t *testing.T) {
	t.Parallel()

	prefix := netip.MustParsePrefix("10.0.20.0/24")

	// Unallocated gateway inside the DHCP pool must not be double-subtracted.
	// Pool 10.0.20.1..10.0.20.100 = 100 occupied; available = 254 - 100 = 154.
	inside := computeUtilization(prefix, "10.0.20.1", "10.0.20.1", "10.0.20.100", true, nil)
	if inside.OccupiedCount != "100" {
		t.Fatalf("expected occupied_count=100, got %q", inside.OccupiedCount)
	}
	if inside.AvailableCount != "154" {
		t.Fatalf("expected available_count=154 when unallocated gateway is inside pool, got %q", inside.AvailableCount)
	}

	// Unallocated gateway outside the DHCP pool must still be subtracted.
	// Pool 10.0.20.101..10.0.20.200 = 100 occupied; available = 254 - 100 - 1 = 153.
	outside := computeUtilization(prefix, "10.0.20.1", "10.0.20.101", "10.0.20.200", true, nil)
	if outside.OccupiedCount != "100" {
		t.Fatalf("expected occupied_count=100, got %q", outside.OccupiedCount)
	}
	if outside.AvailableCount != "153" {
		t.Fatalf("expected available_count=153 when unallocated gateway is outside pool, got %q", outside.AvailableCount)
	}
}

func TestComputeUtilizationIPv6LargeDHCPPoolPrecision(t *testing.T) {
	t.Parallel()

	// /64 has 2^64 - 1 = 18446744073709551615 usable addresses (first usable ::1, last ::ffff:ffff:ffff:ffff).
	// DHCP pool fd00:10::8000:0:0:0 .. fd00:10::ffff:ffff:ffff:ffff has 2^63 = 9223372036854775808 addresses (> MaxInt64).
	prefix := netip.MustParsePrefix("fd00:10::/64")
	allocs := []db.IPAllocationRecord{
		{Address: "fd00:10::10"},          // outside pool
		{Address: "fd00:10::8000:0:0:42"}, // inside pool
	}

	util := computeUtilization(prefix, "fd00:10::1", "fd00:10::8000:0:0:0", "fd00:10::ffff:ffff:ffff:ffff", true, allocs)
	if util.AllocatedCount != 2 {
		t.Fatalf("expected allocated_count=2, got %d", util.AllocatedCount)
	}
	// Occupied = 2 + (9223372036854775808 - 1) = 9223372036854775809
	if util.OccupiedCount != "9223372036854775809" {
		t.Fatalf("expected occupied_count=9223372036854775809, got %q", util.OccupiedCount)
	}
	// Available = 18446744073709551615 - 9223372036854775809 - 1 (gw) = 9223372036854775805
	if util.AvailableCount != "9223372036854775805" {
		t.Fatalf("expected available_count=9223372036854775805, got %q", util.AvailableCount)
	}
	if util.UtilizationPercent != 50 {
		t.Fatalf("expected utilization_percent=50, got %v", util.UtilizationPercent)
	}
}

func TestFindNextAvailableIPSkipsOccupiedDHCPPool(t *testing.T) {
	t.Parallel()

	// /29 usable range: 10.0.30.1 .. 10.0.30.6
	prefix := netip.MustParsePrefix("10.0.30.0/29")
	allocs := []db.IPAllocationRecord{
		{Address: "10.0.30.2"},
	}

	// Gateway .1 and allocation .2 are taken; DHCP pool [.3, .5] is counted as occupied.
	// Next available IP must jump past the pool to .6.
	addr, ok := findNextAvailableIP(prefix, "10.0.30.1", "10.0.30.3", "10.0.30.5", true, allocs)
	if !ok {
		t.Fatalf("expected available IP outside DHCP pool, got none")
	}
	if addr.String() != "10.0.30.6" {
		t.Fatalf("expected 10.0.30.6 after skipping DHCP pool, got %s", addr.String())
	}

	// When .6 is also allocated, no address outside the pool remains -> false (no fallback into pool).
	allocsExhausted := append(allocs, db.IPAllocationRecord{Address: "10.0.30.6"})
	if got, ok := findNextAvailableIP(prefix, "10.0.30.1", "10.0.30.3", "10.0.30.5", true, allocsExhausted); ok {
		t.Fatalf("expected no available IP when non-pool addresses are exhausted, got %s", got.String())
	}

	// When countDHCPPool is false, existing behavior is preserved and .3 (inside pool) is suggested.
	disabledAddr, ok := findNextAvailableIP(prefix, "10.0.30.1", "10.0.30.3", "10.0.30.5", false, allocs)
	if !ok {
		t.Fatalf("expected available IP when countDHCPPool is false, got none")
	}
	if disabledAddr.String() != "10.0.30.3" {
		t.Fatalf("expected 10.0.30.3 when countDHCPPool is false, got %s", disabledAddr.String())
	}
}

func TestFindNextAvailableIPJumpsLargeIPv6DHCPPool(t *testing.T) {
	t.Parallel()

	// /64 usable range: fd00:20::1 .. fd00:20::ffff:ffff:ffff:ffff
	prefix := netip.MustParsePrefix("fd00:20::/64")

	// Pool covers 2^63 addresses from ::2 to ::8000:0:0:0; must jump straight to ::8000:0:0:1.
	addr, ok := findNextAvailableIP(prefix, "fd00:20::1", "fd00:20::2", "fd00:20::8000:0:0:0", true, nil)
	if !ok {
		t.Fatalf("expected available IP after large IPv6 DHCP pool, got none")
	}
	if addr.String() != "fd00:20::8000:0:0:1" {
		t.Fatalf("expected fd00:20::8000:0:0:1, got %s", addr.String())
	}

	// Pool covers every remaining usable address through the end of the /64; must terminate immediately with false.
	if got, ok := findNextAvailableIP(prefix, "fd00:20::1", "fd00:20::2", "fd00:20::ffff:ffff:ffff:ffff", true, nil); ok {
		t.Fatalf("expected no available IP when IPv6 DHCP pool reaches subnet end, got %s", got.String())
	}
}
