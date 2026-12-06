package inventory

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"net"
	"net/netip"
	"strings"

	"homa/internal/db"
)

func parseSubnetPrefix(raw string) (netip.Prefix, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Prefix{}, 0, fmt.Errorf("%w: CIDR prefix is required", ErrValidation)
	}
	prefix, err := netip.ParsePrefix(trimmed)
	if err != nil || !prefix.IsValid() {
		return netip.Prefix{}, 0, fmt.Errorf("%w: invalid CIDR prefix %q", ErrValidation, raw)
	}
	addr := prefix.Addr()
	if addr.Zone() != "" || addr.Is4In6() {
		return netip.Prefix{}, 0, fmt.Errorf("%w: CIDR prefix %q must be a plain IPv4 or IPv6 network", ErrValidation, raw)
	}
	masked := prefix.Masked()
	if prefix != masked {
		return netip.Prefix{}, 0, fmt.Errorf("%w: CIDR prefix %q has host bits set; use network address %s", ErrValidation, raw, masked.String())
	}

	version := 6
	if addr.Is4() {
		version = 4
	}
	return masked, version, nil
}

func parsePlainIP(raw, fieldName string) (netip.Addr, error) {
	trimmed := strings.TrimSpace(raw)
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || !addr.IsValid() || addr.Zone() != "" || addr.Is4In6() {
		return netip.Addr{}, fmt.Errorf("%w: invalid %s IP address %q", ErrValidation, fieldName, raw)
	}
	return addr, nil
}

func validateHostInSubnet(prefix netip.Prefix, rawIP, fieldName string) (netip.Addr, error) {
	addr, err := parsePlainIP(rawIP, fieldName)
	if err != nil {
		return netip.Addr{}, err
	}
	if addr.Is4() != prefix.Addr().Is4() {
		return netip.Addr{}, fmt.Errorf("%w: %s address %q does not match subnet IP version", ErrValidation, fieldName, rawIP)
	}
	if !prefix.Contains(addr) {
		return netip.Addr{}, fmt.Errorf("%w: %s address %q is outside subnet %s", ErrValidation, fieldName, addr.String(), prefix.String())
	}

	firstUsable, lastUsable := usableBounds(prefix)
	if addr.Compare(firstUsable) < 0 || addr.Compare(lastUsable) > 0 {
		return netip.Addr{}, fmt.Errorf("%w: %s address %q is reserved as network or broadcast address in %s", ErrValidation, fieldName, addr.String(), prefix.String())
	}
	return addr, nil
}

func prefixLastAddr(prefix netip.Prefix) netip.Addr {
	masked := prefix.Masked()
	if masked.Addr().Is4() {
		raw := masked.Addr().As4()
		hostBits := uint(32 - masked.Bits())
		if hostBits == 32 {
			return netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})
		}
		v := uint32(raw[0])<<24 | uint32(raw[1])<<16 | uint32(raw[2])<<8 | uint32(raw[3])
		v |= (uint32(1) << hostBits) - 1
		return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
	}

	raw := masked.Addr().As16()
	bits := masked.Bits()
	for i := bits; i < 128; i++ {
		raw[i/8] |= 1 << uint(7-(i%8))
	}
	return netip.AddrFrom16(raw)
}

func usableBounds(prefix netip.Prefix) (netip.Addr, netip.Addr) {
	masked := prefix.Masked()
	first := masked.Addr()
	last := prefixLastAddr(masked)

	if masked.Addr().Is4() {
		if masked.Bits() <= 30 {
			return first.Next(), last.Prev()
		}
		return first, last
	}

	if masked.Bits() <= 126 {
		return first.Next(), last
	}
	return first, last
}

func addrToBigInt(addr netip.Addr) *big.Int {
	if addr.Is4() {
		b := addr.As4()
		return new(big.Int).SetBytes(b[:])
	}
	b := addr.As16()
	return new(big.Int).SetBytes(b[:])
}

func inclusiveRangeCount(start, end netip.Addr) *big.Int {
	if start.Compare(end) > 0 {
		return big.NewInt(0)
	}
	diff := new(big.Int).Sub(addrToBigInt(end), addrToBigInt(start))
	return diff.Add(diff, big.NewInt(1))
}

func subnetTotalUsable(prefix netip.Prefix) *big.Int {
	first, last := usableBounds(prefix)
	return inclusiveRangeCount(first, last)
}

func parseDHCPPool(startStr, endStr string) (netip.Addr, netip.Addr, bool) {
	if startStr == "" || endStr == "" {
		return netip.Addr{}, netip.Addr{}, false
	}
	start, err1 := netip.ParseAddr(startStr)
	end, err2 := netip.ParseAddr(endStr)
	if err1 != nil || err2 != nil || start.Compare(end) > 0 {
		return netip.Addr{}, netip.Addr{}, false
	}
	return start, end, true
}

func addrInRange(addr netip.Addr, startStr, endStr string) bool {
	start, end, ok := parseDHCPPool(startStr, endStr)
	if !ok {
		return false
	}
	return addr.Compare(start) >= 0 && addr.Compare(end) <= 0
}

func isAddrInDHCPRange(rawAddr, startStr, endStr string) bool {
	if startStr == "" || endStr == "" {
		return false
	}
	addr, err := netip.ParseAddr(rawAddr)
	if err != nil {
		return false
	}
	return addrInRange(addr, startStr, endStr)
}

func computeUtilization(prefix netip.Prefix, gateway, dhcpStart, dhcpEnd string, countDHCPPool bool, allocs []db.IPAllocationRecord) SubnetUtilization {
	totalUsable := subnetTotalUsable(prefix)
	allocatedCount := len(allocs)

	var (
		dhcpPoolSize  string
		dhcpAllocated int
		hasDHCPPool   bool
		poolStart     netip.Addr
		poolEnd       netip.Addr
		poolSizeBig   *big.Int
	)
	if start, end, ok := parseDHCPPool(dhcpStart, dhcpEnd); ok {
		hasDHCPPool = true
		poolStart = start
		poolEnd = end
		poolSizeBig = inclusiveRangeCount(start, end)
		dhcpPoolSize = poolSizeBig.String()
		for _, alloc := range allocs {
			addr, err := netip.ParseAddr(alloc.Address)
			if err == nil && addr.Compare(start) >= 0 && addr.Compare(end) <= 0 {
				dhcpAllocated++
			}
		}
	}

	occupied := big.NewInt(int64(allocatedCount))
	if countDHCPPool && hasDHCPPool {
		unallocatedPool := new(big.Int).Sub(poolSizeBig, big.NewInt(int64(dhcpAllocated)))
		if unallocatedPool.Sign() > 0 {
			occupied.Add(occupied, unallocatedPool)
		}
	}

	reservedGateway := int64(0)
	if gateway != "" {
		if gwAddr, err := netip.ParseAddr(gateway); err == nil {
			gwAllocated := false
			for _, alloc := range allocs {
				if addr, parseErr := netip.ParseAddr(alloc.Address); parseErr == nil && addr == gwAddr {
					gwAllocated = true
					break
				}
			}
			gwInCountedPool := countDHCPPool && hasDHCPPool && gwAddr.Compare(poolStart) >= 0 && gwAddr.Compare(poolEnd) <= 0
			if !gwAllocated && !gwInCountedPool {
				reservedGateway = 1
			}
		}
	}

	taken := new(big.Int).Add(occupied, big.NewInt(reservedGateway))
	available := new(big.Int).Sub(totalUsable, taken)
	if available.Sign() < 0 {
		available = big.NewInt(0)
	}

	var percent float64
	if totalUsable.Sign() > 0 && occupied.Sign() > 0 {
		num := new(big.Float).SetPrec(128).SetInt(new(big.Int).Mul(occupied, big.NewInt(100)))
		den := new(big.Float).SetPrec(128).SetInt(totalUsable)
		ratio, _ := new(big.Float).Quo(num, den).Float64()
		percent = math.Round(ratio*10) / 10
		if percent > 100 {
			percent = 100
		}
	}

	return SubnetUtilization{
		AllocatedCount:     allocatedCount,
		OccupiedCount:      occupied.String(),
		TotalUsable:        totalUsable.String(),
		AvailableCount:     available.String(),
		UtilizationPercent: percent,
		DHCPPoolSize:       dhcpPoolSize,
		DHCPAllocatedCount: dhcpAllocated,
	}
}

func findNextAvailableIP(prefix netip.Prefix, gateway, dhcpStart, dhcpEnd string, countDHCPPool bool, allocated []db.IPAllocationRecord) (netip.Addr, bool) {
	used := make(map[netip.Addr]struct{}, len(allocated)+1)
	if gateway != "" {
		if gw, err := netip.ParseAddr(gateway); err == nil {
			used[gw] = struct{}{}
		}
	}
	for _, alloc := range allocated {
		if addr, err := netip.ParseAddr(alloc.Address); err == nil {
			used[addr] = struct{}{}
		}
	}

	var (
		skipPool  bool
		poolStart netip.Addr
		poolEnd   netip.Addr
	)
	if countDHCPPool {
		poolStart, poolEnd, skipPool = parseDHCPPool(dhcpStart, dhcpEnd)
	}

	first, last := usableBounds(prefix)
	for curr := first; curr.IsValid() && curr.Compare(last) <= 0; curr = curr.Next() {
		if skipPool && curr.Compare(poolStart) >= 0 && curr.Compare(poolEnd) <= 0 {
			if poolEnd.Compare(last) >= 0 {
				break
			}
			curr = poolEnd
			continue
		}
		if _, taken := used[curr]; !taken {
			return curr, true
		}
		if curr == last {
			break
		}
	}
	return netip.Addr{}, false
}

func addressSortKey(addr netip.Addr) string {
	if addr.Is4() {
		b := addr.As4()
		return "4:" + hex.EncodeToString(b[:])
	}
	b := addr.As16()
	return "6:" + hex.EncodeToString(b[:])
}

func normalizeMAC(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	hw, err := net.ParseMAC(trimmed)
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("%w: invalid MAC address %q", ErrValidation, raw)
	}
	return strings.ToLower(hw.String()), nil
}

func sameVLANScope(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
