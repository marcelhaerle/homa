package inventory

import (
	"context"
	"time"

	"homa/internal/db"
)

// ReconcileSnapshot provides a lightweight read-only snapshot of inventory assets used
// by Discovery reconciliation to match scan findings against known Nodes, Subnets,
// IP Allocations, and Services without pagination limits.
type ReconcileSnapshot struct {
	Subnets       []db.SubnetRecord
	Nodes         []db.NodeRecord
	IPAllocations []db.IPAllocationRecord
	Services      []db.ServiceRecord
}

// SnapshotForReconciliation loads all subnets, nodes, IP allocations, and services.
func (s *Service) SnapshotForReconciliation(ctx context.Context) (ReconcileSnapshot, error) {
	subnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return ReconcileSnapshot{}, err
	}
	nodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return ReconcileSnapshot{}, err
	}
	allocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return ReconcileSnapshot{}, err
	}
	services, err := s.repo.ListAllServices(ctx)
	if err != nil {
		return ReconcileSnapshot{}, err
	}
	return ReconcileSnapshot{
		Subnets:       subnets,
		Nodes:         nodes,
		IPAllocations: allocs,
		Services:      services,
	}, nil
}

// RecordNodeTelemetry updates scan-observed online reachability and last_seen_at for a Node
// without mutating any operator-authored fields.
func (s *Service) RecordNodeTelemetry(ctx context.Context, nodeID string, online bool, lastSeenAt *time.Time) error {
	return s.repo.UpdateNodeTelemetry(ctx, nodeID, online, lastSeenAt)
}

// RecordIPAllocationTelemetry updates scan-observed online reachability and last_seen_at for
// an IP Allocation without mutating any operator-authored fields.
func (s *Service) RecordIPAllocationTelemetry(ctx context.Context, allocID string, online bool, lastSeenAt *time.Time) error {
	return s.repo.UpdateIPAllocationTelemetry(ctx, allocID, online, lastSeenAt)
}

// RecordServiceTelemetry updates scan-observed online reachability and last_seen_at for
// a Service without mutating any operator-authored fields.
func (s *Service) RecordServiceTelemetry(ctx context.Context, serviceID string, online bool, lastSeenAt *time.Time) error {
	return s.repo.UpdateServiceTelemetry(ctx, serviceID, online, lastSeenAt)
}
