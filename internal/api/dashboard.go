package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/checks"
	"homa/internal/discovery"
	"homa/internal/inventory"
	"homa/internal/jobs"
)

// DashboardLastScan summarizes the most recent network discovery scan run.
type DashboardLastScan struct {
	ID            string     `json:"id" doc:"Scan run identifier"`
	ProfileName   string     `json:"profile_name" doc:"Scan profile name"`
	Status        string     `json:"status" doc:"Scan run status"`
	LiveHosts     int        `json:"live_hosts" doc:"Number of live hosts observed"`
	FindingsCount int        `json:"findings_count" doc:"Number of persisted findings"`
	FinishedAt    *time.Time `json:"finished_at,omitempty" doc:"UTC completion timestamp"`
	CreatedAt     time.Time  `json:"created_at" doc:"UTC creation timestamp"`
}

// DashboardDiscoverySummary summarizes Discovery Inbox triage counts and latest scan status.
type DashboardDiscoverySummary struct {
	PendingCount  int                `json:"pending_count" doc:"Pending Discovery Inbox items awaiting triage"`
	IgnoredCount  int                `json:"ignored_count" doc:"Suppressed Discovery Inbox items"`
	PromotedCount int                `json:"promoted_count" doc:"Promoted Discovery Inbox items"`
	MergedCount   int                `json:"merged_count" doc:"Merged Discovery Inbox items"`
	LastScan      *DashboardLastScan `json:"last_scan,omitempty" doc:"Most recent scan run, if any"`
}

// DashboardAutomationTarget summarizes sync/drift status for an individual Automation Target.
type DashboardAutomationTarget struct {
	ID                  string     `json:"id" doc:"Automation target identifier"`
	Name                string     `json:"name" doc:"Human-readable target name"`
	ProviderType        string     `json:"provider_type" doc:"Provider identifier (technitium_dns, caddy)"`
	ProviderDisplayName string     `json:"provider_display_name" doc:"Human-readable provider name"`
	Category            string     `json:"category" doc:"Provider category (dns, reverse_proxy)"`
	Enabled             bool       `json:"enabled" doc:"Whether target automation is enabled"`
	AutoSync            bool       `json:"auto_sync" doc:"Whether Auto-Sync is enabled"`
	LastSyncStatus      string     `json:"last_sync_status" doc:"Latest sync/drift posture (never, ok, drift, error)"`
	LastSyncedAt        *time.Time `json:"last_synced_at,omitempty" doc:"UTC timestamp of most recent successful sync"`
	LastTestStatus      string     `json:"last_test_status" doc:"Latest connectivity test status (untested, ok, error)"`
}

// DashboardAutomationSummary aggregates Automation Target sync/drift counts and per-target cards.
type DashboardAutomationSummary struct {
	TotalTargets     int                         `json:"total_targets" doc:"Total configured automation targets"`
	InSyncCount      int                         `json:"in_sync_count" doc:"Targets currently in sync (ok)"`
	DriftCount       int                         `json:"drift_count" doc:"Targets with pending changes or detected drift"`
	ErrorCount       int                         `json:"error_count" doc:"Targets whose most recent apply failed"`
	NeverSyncedCount int                         `json:"never_synced_count" doc:"Targets never synced yet"`
	Targets          []DashboardAutomationTarget `json:"targets" doc:"Per-target sync and drift summary cards"`
}

// DashboardSummary aggregates operational lab status for the Home Dashboard.
type DashboardSummary struct {
	GeneratedAt time.Time                            `json:"generated_at" doc:"UTC timestamp when this summary was computed"`
	Nodes       inventory.EntityHealthCounts         `json:"nodes" doc:"Total vs. online/offline Node telemetry counts"`
	Services    inventory.EntityHealthCounts         `json:"services" doc:"Total vs. online/offline Service telemetry counts"`
	Checks      checks.DashboardChecksSummary        `json:"checks" doc:"Monitoring Check Health counts and currently Unhealthy Checks"`
	Subnets     []inventory.SubnetUtilizationSummary `json:"subnets" doc:"Per-subnet IPAM utilization metrics ordered by highest utilization"`
	Discovery   DashboardDiscoverySummary            `json:"discovery" doc:"Discovery Inbox pending counts and latest scan status"`
	Automation  DashboardAutomationSummary           `json:"automation" doc:"Automation Target sync and drift summary"`
	RecentJobs  []jobs.JobRun                        `json:"recent_jobs" doc:"Most recent background Job History activity"`
	ActiveJobs  jobs.ActiveJobsSummary               `json:"active_jobs" doc:"Currently queued and running jobs"`
}

type dashboardSummaryOutput struct {
	Body DashboardSummary
}

func registerDashboardRoutes(humaAPI huma.API, deps Dependencies) {
	if deps.Inventory == nil && deps.Discovery == nil && deps.Automation == nil && deps.Jobs == nil && deps.Checks == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-dashboard-summary",
		Method:      http.MethodGet,
		Path:        "/api/v1/dashboard/summary",
		Summary:     "Get operational dashboard summary",
		Description: "Aggregates live Node/Service online health, per-subnet IPAM utilization, pending Discovery Inbox counts, Automation Target sync/drift cards, and recent Job History activity.",
		Tags:        []string{"Dashboard"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, deps.Auth, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*dashboardSummaryOutput, error) {
		summary := DashboardSummary{
			GeneratedAt: time.Now().UTC(),
			Checks: checks.DashboardChecksSummary{
				UnhealthyChecks: []checks.DashboardUnhealthyCheck{},
			},
			Subnets: []inventory.SubnetUtilizationSummary{},
			Automation: DashboardAutomationSummary{
				Targets: []DashboardAutomationTarget{},
			},
			RecentJobs: []jobs.JobRun{},
			ActiveJobs: jobs.ActiveJobsSummary{
				ActiveRuns: []jobs.JobRun{},
			},
		}

		if deps.Inventory != nil {
			invSummary, err := deps.Inventory.DashboardSummary(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to aggregate inventory dashboard summary", err)
			}
			summary.Nodes = invSummary.Nodes
			summary.Services = invSummary.Services
			summary.Subnets = invSummary.Subnets
		}

		if deps.Checks != nil {
			checkSummary, err := deps.Checks.DashboardSummary(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to aggregate check health dashboard summary", err)
			}
			summary.Checks = checkSummary
		}

		if deps.Discovery != nil {
			counts, err := deps.Discovery.InboxSummary(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to load discovery inbox summary", err)
			}
			summary.Discovery.PendingCount = counts.Pending
			summary.Discovery.IgnoredCount = counts.Ignored
			summary.Discovery.PromotedCount = counts.Promoted
			summary.Discovery.MergedCount = counts.Merged

			if scanPage, scanErr := deps.Discovery.ListRuns(ctx, discovery.ListRunsInput{Page: 1, PageSize: 1}); scanErr == nil && len(scanPage.Items) > 0 {
				latest := scanPage.Items[0]
				summary.Discovery.LastScan = &DashboardLastScan{
					ID:            latest.ID,
					ProfileName:   latest.ProfileName,
					Status:        latest.Status,
					LiveHosts:     latest.LiveHosts,
					FindingsCount: latest.FindingsCount,
					FinishedAt:    latest.FinishedAt,
					CreatedAt:     latest.CreatedAt,
				}
			}
		}

		if deps.Automation != nil {
			targetPage, err := deps.Automation.ListTargets(ctx, automation.ListTargetsInput{
				Page:     1,
				PageSize: 100,
				SortBy:   "name",
				SortDir:  "asc",
			})
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to load automation target summary", err)
			}
			summary.Automation.TotalTargets = targetPage.Total
			cards := make([]DashboardAutomationTarget, 0, len(targetPage.Items))
			for _, t := range targetPage.Items {
				switch t.LastSyncStatus {
				case automation.SyncStatusOK:
					summary.Automation.InSyncCount++
				case automation.SyncStatusDrift:
					summary.Automation.DriftCount++
				case automation.SyncStatusError:
					summary.Automation.ErrorCount++
				default:
					summary.Automation.NeverSyncedCount++
				}
				cards = append(cards, DashboardAutomationTarget{
					ID:                  t.ID,
					Name:                t.Name,
					ProviderType:        t.ProviderType,
					ProviderDisplayName: t.ProviderDisplayName,
					Category:            t.Category,
					Enabled:             t.Enabled,
					AutoSync:            t.AutoSync,
					LastSyncStatus:      t.LastSyncStatus,
					LastSyncedAt:        t.LastSyncedAt,
					LastTestStatus:      t.LastTestStatus,
				})
			}
			summary.Automation.Targets = cards
		}

		if deps.Jobs != nil {
			recent, err := deps.Jobs.ListRuns(ctx, jobs.ListRunsInput{
				Page:     1,
				PageSize: 8,
				SortBy:   "created_at",
				SortDir:  "desc",
			})
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to load recent job history", err)
			}
			summary.RecentJobs = recent.Items

			active, err := deps.Jobs.ActiveSummary(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("failed to load active jobs summary", err)
			}
			summary.ActiveJobs = active
		}

		return &dashboardSummaryOutput{Body: summary}, nil
	})
}
