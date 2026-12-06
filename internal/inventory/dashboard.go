package inventory

import (
	"context"
	"net/netip"
	"sort"
	"strings"

	"homa/internal/db"
)

// EntityHealthCounts aggregates total vs. online, offline, and never-scanned telemetry counts.
type EntityHealthCounts struct {
	Total   int `json:"total" doc:"Total inventory entities"`
	Online  int `json:"online" doc:"Entities last observed online"`
	Offline int `json:"offline" doc:"Entities last observed offline"`
	Unknown int `json:"unknown" doc:"Entities with no scan reachability telemetry yet"`
}

// SubnetUtilizationSummary represents a single subnet's IPAM utilization for operational dashboards.
type SubnetUtilizationSummary struct {
	ID          string            `json:"id" doc:"Subnet identifier"`
	Name        string            `json:"name" doc:"Human-readable subnet name"`
	CIDR        string            `json:"cidr" doc:"Canonical CIDR prefix"`
	VLANID      *int              `json:"vlan_id,omitempty" doc:"Optional VLAN ID"`
	IPVersion   int               `json:"ip_version" doc:"IP address family (4 or 6)"`
	Utilization SubnetUtilization `json:"utilization" doc:"Live IPAM utilization metrics"`
}

// DashboardInventorySummary aggregates node health, service health, and per-subnet IPAM utilization.
type DashboardInventorySummary struct {
	Nodes    EntityHealthCounts         `json:"nodes"`
	Services EntityHealthCounts         `json:"services"`
	Subnets  []SubnetUtilizationSummary `json:"subnets"`
}

// DashboardSummary computes live node/service online-offline counts and per-subnet IPAM utilization.
func (s *Service) DashboardSummary(ctx context.Context) (DashboardInventorySummary, error) {
	snap, err := s.SnapshotForReconciliation(ctx)
	if err != nil {
		return DashboardInventorySummary{}, err
	}

	nodes := EntityHealthCounts{Total: len(snap.Nodes)}
	for _, n := range snap.Nodes {
		switch {
		case n.Online == nil:
			nodes.Unknown++
		case *n.Online:
			nodes.Online++
		default:
			nodes.Offline++
		}
	}

	services := EntityHealthCounts{Total: len(snap.Services)}
	for _, svc := range snap.Services {
		switch {
		case svc.Online == nil:
			services.Unknown++
		case *svc.Online:
			services.Online++
		default:
			services.Offline++
		}
	}

	allocsBySubnet := make(map[string][]db.IPAllocationRecord, len(snap.Subnets))
	for _, alloc := range snap.IPAllocations {
		allocsBySubnet[alloc.SubnetID] = append(allocsBySubnet[alloc.SubnetID], alloc)
	}

	subnets := make([]SubnetUtilizationSummary, 0, len(snap.Subnets))
	for _, sub := range snap.Subnets {
		prefix, parseErr := netip.ParsePrefix(sub.CIDR)
		if parseErr != nil {
			continue
		}
		util := computeUtilization(prefix.Masked(), sub.Gateway, sub.DHCPStart, sub.DHCPEnd, sub.CountDHCPPool, allocsBySubnet[sub.ID])
		subnets = append(subnets, SubnetUtilizationSummary{
			ID:          sub.ID,
			Name:        sub.Name,
			CIDR:        sub.CIDR,
			VLANID:      sub.VLANID,
			IPVersion:   sub.IPVersion,
			Utilization: util,
		})
	}

	sort.Slice(subnets, func(i, j int) bool {
		if subnets[i].Utilization.UtilizationPercent != subnets[j].Utilization.UtilizationPercent {
			return subnets[i].Utilization.UtilizationPercent > subnets[j].Utilization.UtilizationPercent
		}
		return strings.ToLower(subnets[i].Name) < strings.ToLower(subnets[j].Name)
	})

	return DashboardInventorySummary{
		Nodes:    nodes,
		Services: services,
		Subnets:  subnets,
	}, nil
}
