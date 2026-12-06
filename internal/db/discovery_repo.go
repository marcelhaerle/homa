package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// ScanProfileRecord represents a persisted network scan profile row.
type ScanProfileRecord struct {
	ID            string
	Name          string
	Description   string
	ProviderType  string
	SubnetIDsJSON string
	CIDRsJSON     string
	PortsJSON     string
	ICMPPing      bool
	Concurrency   int
	TimeoutMs     int
	CronExpr      string
	Enabled       bool
	ScheduleID    *string
	LastRunID     *string
	LastRunStatus string
	LastRunAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ScanRunRecord represents a persisted scan execution row.
type ScanRunRecord struct {
	ID                  string
	ProfileID           string
	ProfileName         string
	ProviderType        string
	JobRunID            *string
	Status              string
	TriggerSource       string
	TriggeredByName     string
	DiscoveryMode       string
	DiscoveryModeReason string
	TargetsJSON         string
	PortsJSON           string
	HostsTotal          int
	HostsChecked        int
	LiveHosts           int
	PortsTotal          int
	PortsChecked        int
	OpenPorts           int
	FindingsCount       int
	ErrorMessage        string
	StartedAt           *time.Time
	FinishedAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ScanFindingRecord represents a persisted raw host finding row for a scan run.
type ScanFindingRecord struct {
	ID                 string
	ScanRunID          string
	ProfileID          string
	ProviderType       string
	SubnetID           *string
	IPAddress          string
	MACAddress         string
	HostnamesJSON      string
	ReverseDNS         string
	MDNSHostname       string
	DiscoveryMethod    string
	RTTMs              *int64
	OpenPortsJSON      string
	TLSSANsJSON        string
	PrimaryApp         string
	FingerprintSummary string
	DiscoveredAt       time.Time
	CreatedAt          time.Time
}

// DiscoveryRepository abstracts persistence for scan profiles, scan runs, and raw scan findings.
type DiscoveryRepository interface {
	CreateScanProfile(ctx context.Context, profile ScanProfileRecord) (ScanProfileRecord, error)
	GetScanProfileByID(ctx context.Context, id string) (ScanProfileRecord, error)
	ListAllScanProfiles(ctx context.Context) ([]ScanProfileRecord, error)
	UpdateScanProfile(ctx context.Context, profile ScanProfileRecord) (ScanProfileRecord, error)
	UpdateScanProfileLastRun(ctx context.Context, id string, lastRunID *string, status string, lastRunAt *time.Time, updatedAt time.Time) (ScanProfileRecord, error)
	DeleteScanProfile(ctx context.Context, id string) (bool, error)

	CreateScanRun(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error)
	GetScanRunByID(ctx context.Context, id string) (ScanRunRecord, error)
	GetScanRunByJobRunID(ctx context.Context, jobRunID string) (ScanRunRecord, error)
	ListAllScanRuns(ctx context.Context) ([]ScanRunRecord, error)
	ListScanRunsByProfileID(ctx context.Context, profileID string) ([]ScanRunRecord, error)
	UpdateScanRunProgress(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error)
	CompleteScanRun(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error)
	RecoverInterruptedScanRuns(ctx context.Context, now time.Time) ([]ScanRunRecord, error)

	InsertScanFinding(ctx context.Context, finding ScanFindingRecord) (ScanFindingRecord, error)
	ListScanFindingsByRunID(ctx context.Context, scanRunID string) ([]ScanFindingRecord, error)

	CreateInboxItem(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error)
	GetInboxItemByID(ctx context.Context, id string) (DiscoveryInboxItemRecord, error)
	GetInboxItemByDedupeKey(ctx context.Context, dedupeKey string) (DiscoveryInboxItemRecord, error)
	FindHostInboxItemByIP(ctx context.Context, ipAddress string) (DiscoveryInboxItemRecord, error)
	ListAllInboxItems(ctx context.Context) ([]DiscoveryInboxItemRecord, error)
	UpdateInboxItemObservation(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error)
	UpdateInboxItemResolution(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error)
}

// SQLiteDiscoveryRepository implements DiscoveryRepository backed by SQLite and sqlc.
type SQLiteDiscoveryRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteDiscoveryRepository constructs a SQLite-backed DiscoveryRepository.
func NewSQLiteDiscoveryRepository(conn *sql.DB) *SQLiteDiscoveryRepository {
	return &SQLiteDiscoveryRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateScanProfile inserts a new scan profile row.
func (r *SQLiteDiscoveryRepository) CreateScanProfile(ctx context.Context, profile ScanProfileRecord) (ScanProfileRecord, error) {
	row, err := r.queries.CreateScanProfile(ctx, sqlc.CreateScanProfileParams{
		ID:            profile.ID,
		Name:          profile.Name,
		Description:   profile.Description,
		ProviderType:  profile.ProviderType,
		SubnetIdsJson: profile.SubnetIDsJSON,
		CidrsJson:     profile.CIDRsJSON,
		PortsJson:     profile.PortsJSON,
		IcmpPing:      boolToInt64(profile.ICMPPing),
		Concurrency:   int64(profile.Concurrency),
		TimeoutMs:     int64(profile.TimeoutMs),
		CronExpr:      profile.CronExpr,
		Enabled:       boolToInt64(profile.Enabled),
		ScheduleID:    nullableStringPtr(profile.ScheduleID),
		LastRunID:     nullableStringPtr(profile.LastRunID),
		LastRunStatus: profile.LastRunStatus,
		LastRunAt:     nullableTimePtr(profile.LastRunAt),
		CreatedAt:     profile.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:     profile.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ScanProfileRecord{}, ErrConflict
		}
		return ScanProfileRecord{}, fmt.Errorf("create scan profile: %w", err)
	}
	return mapScanProfileRow(row)
}

// GetScanProfileByID fetches a single scan profile by ID.
func (r *SQLiteDiscoveryRepository) GetScanProfileByID(ctx context.Context, id string) (ScanProfileRecord, error) {
	row, err := r.queries.GetScanProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfileRecord{}, sql.ErrNoRows
		}
		return ScanProfileRecord{}, fmt.Errorf("get scan profile by id: %w", err)
	}
	return mapScanProfileRow(row)
}

// ListAllScanProfiles returns all scan profiles sorted alphabetically by name.
func (r *SQLiteDiscoveryRepository) ListAllScanProfiles(ctx context.Context) ([]ScanProfileRecord, error) {
	rows, err := r.queries.ListAllScanProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list scan profiles: %w", err)
	}
	out := make([]ScanProfileRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapScanProfileRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// UpdateScanProfile persists changes to an existing scan profile.
func (r *SQLiteDiscoveryRepository) UpdateScanProfile(ctx context.Context, profile ScanProfileRecord) (ScanProfileRecord, error) {
	row, err := r.queries.UpdateScanProfile(ctx, sqlc.UpdateScanProfileParams{
		Name:          profile.Name,
		Description:   profile.Description,
		ProviderType:  profile.ProviderType,
		SubnetIdsJson: profile.SubnetIDsJSON,
		CidrsJson:     profile.CIDRsJSON,
		PortsJson:     profile.PortsJSON,
		IcmpPing:      boolToInt64(profile.ICMPPing),
		Concurrency:   int64(profile.Concurrency),
		TimeoutMs:     int64(profile.TimeoutMs),
		CronExpr:      profile.CronExpr,
		Enabled:       boolToInt64(profile.Enabled),
		ScheduleID:    nullableStringPtr(profile.ScheduleID),
		UpdatedAt:     profile.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:            profile.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfileRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return ScanProfileRecord{}, ErrConflict
		}
		return ScanProfileRecord{}, fmt.Errorf("update scan profile: %w", err)
	}
	return mapScanProfileRow(row)
}

// UpdateScanProfileLastRun updates the profile's last run pointer and outcome metadata.
func (r *SQLiteDiscoveryRepository) UpdateScanProfileLastRun(ctx context.Context, id string, lastRunID *string, status string, lastRunAt *time.Time, updatedAt time.Time) (ScanProfileRecord, error) {
	row, err := r.queries.UpdateScanProfileLastRun(ctx, sqlc.UpdateScanProfileLastRunParams{
		LastRunID:     nullableStringPtr(lastRunID),
		LastRunStatus: status,
		LastRunAt:     nullableTimePtr(lastRunAt),
		UpdatedAt:     updatedAt.UTC().Format(time.RFC3339Nano),
		ID:            id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfileRecord{}, sql.ErrNoRows
		}
		return ScanProfileRecord{}, fmt.Errorf("update scan profile last run: %w", err)
	}
	return mapScanProfileRow(row)
}

// DeleteScanProfile deletes a scan profile by ID.
func (r *SQLiteDiscoveryRepository) DeleteScanProfile(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteScanProfile(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete scan profile: %w", err)
	}
	return affected > 0, nil
}

// CreateScanRun inserts a new scan run record.
func (r *SQLiteDiscoveryRepository) CreateScanRun(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error) {
	row, err := r.queries.CreateScanRun(ctx, sqlc.CreateScanRunParams{
		ID:                  run.ID,
		ProfileID:           run.ProfileID,
		ProfileName:         run.ProfileName,
		ProviderType:        run.ProviderType,
		JobRunID:            nullableStringPtr(run.JobRunID),
		Status:              run.Status,
		TriggerSource:       run.TriggerSource,
		TriggeredByName:     run.TriggeredByName,
		DiscoveryMode:       run.DiscoveryMode,
		DiscoveryModeReason: run.DiscoveryModeReason,
		TargetsJson:         run.TargetsJSON,
		PortsJson:           run.PortsJSON,
		HostsTotal:          int64(run.HostsTotal),
		HostsChecked:        int64(run.HostsChecked),
		LiveHosts:           int64(run.LiveHosts),
		PortsTotal:          int64(run.PortsTotal),
		PortsChecked:        int64(run.PortsChecked),
		OpenPorts:           int64(run.OpenPorts),
		FindingsCount:       int64(run.FindingsCount),
		ErrorMessage:        run.ErrorMessage,
		StartedAt:           nullableTimePtr(run.StartedAt),
		FinishedAt:          nullableTimePtr(run.FinishedAt),
		CreatedAt:           run.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:           run.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return ScanRunRecord{}, fmt.Errorf("create scan run: %w", err)
	}
	return mapScanRunRow(row)
}

// GetScanRunByID loads a scan run by ID.
func (r *SQLiteDiscoveryRepository) GetScanRunByID(ctx context.Context, id string) (ScanRunRecord, error) {
	row, err := r.queries.GetScanRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanRunRecord{}, sql.ErrNoRows
		}
		return ScanRunRecord{}, fmt.Errorf("get scan run by id: %w", err)
	}
	return mapScanRunRow(row)
}

// GetScanRunByJobRunID loads a scan run by its parent background job run ID.
func (r *SQLiteDiscoveryRepository) GetScanRunByJobRunID(ctx context.Context, jobRunID string) (ScanRunRecord, error) {
	row, err := r.queries.GetScanRunByJobRunID(ctx, sql.NullString{String: jobRunID, Valid: jobRunID != ""})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanRunRecord{}, sql.ErrNoRows
		}
		return ScanRunRecord{}, fmt.Errorf("get scan run by job run id: %w", err)
	}
	return mapScanRunRow(row)
}

// ListAllScanRuns returns all scan runs ordered newest first.
func (r *SQLiteDiscoveryRepository) ListAllScanRuns(ctx context.Context) ([]ScanRunRecord, error) {
	rows, err := r.queries.ListAllScanRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all scan runs: %w", err)
	}
	return mapScanRunRows(rows)
}

// ListScanRunsByProfileID returns scan runs for a specific profile ordered newest first.
func (r *SQLiteDiscoveryRepository) ListScanRunsByProfileID(ctx context.Context, profileID string) ([]ScanRunRecord, error) {
	rows, err := r.queries.ListScanRunsByProfileID(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("list scan runs by profile: %w", err)
	}
	return mapScanRunRows(rows)
}

// UpdateScanRunProgress updates live counters and discovery mode for an in-flight scan run.
func (r *SQLiteDiscoveryRepository) UpdateScanRunProgress(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error) {
	row, err := r.queries.UpdateScanRunProgress(ctx, sqlc.UpdateScanRunProgressParams{
		Status:              run.Status,
		DiscoveryMode:       run.DiscoveryMode,
		DiscoveryModeReason: run.DiscoveryModeReason,
		TargetsJson:         run.TargetsJSON,
		PortsJson:           run.PortsJSON,
		HostsTotal:          int64(run.HostsTotal),
		HostsChecked:        int64(run.HostsChecked),
		LiveHosts:           int64(run.LiveHosts),
		PortsTotal:          int64(run.PortsTotal),
		PortsChecked:        int64(run.PortsChecked),
		OpenPorts:           int64(run.OpenPorts),
		FindingsCount:       int64(run.FindingsCount),
		StartedAt:           nullableTimePtr(run.StartedAt),
		UpdatedAt:           run.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                  run.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanRunRecord{}, sql.ErrNoRows
		}
		return ScanRunRecord{}, fmt.Errorf("update scan run progress: %w", err)
	}
	return mapScanRunRow(row)
}

// CompleteScanRun marks a scan run finished with final counters and error message.
func (r *SQLiteDiscoveryRepository) CompleteScanRun(ctx context.Context, run ScanRunRecord) (ScanRunRecord, error) {
	row, err := r.queries.CompleteScanRun(ctx, sqlc.CompleteScanRunParams{
		Status:              run.Status,
		DiscoveryMode:       run.DiscoveryMode,
		DiscoveryModeReason: run.DiscoveryModeReason,
		HostsTotal:          int64(run.HostsTotal),
		HostsChecked:        int64(run.HostsChecked),
		LiveHosts:           int64(run.LiveHosts),
		PortsTotal:          int64(run.PortsTotal),
		PortsChecked:        int64(run.PortsChecked),
		OpenPorts:           int64(run.OpenPorts),
		FindingsCount:       int64(run.FindingsCount),
		ErrorMessage:        run.ErrorMessage,
		FinishedAt:          nullableTimePtr(run.FinishedAt),
		UpdatedAt:           run.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                  run.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanRunRecord{}, sql.ErrNoRows
		}
		return ScanRunRecord{}, fmt.Errorf("complete scan run: %w", err)
	}
	return mapScanRunRow(row)
}

// RecoverInterruptedScanRuns marks any scan runs left in running state as interrupted on startup.
func (r *SQLiteDiscoveryRepository) RecoverInterruptedScanRuns(ctx context.Context, now time.Time) ([]ScanRunRecord, error) {
	rows, err := r.queries.ListScanRunsByStatus(ctx, "running")
	if err != nil {
		return nil, fmt.Errorf("list running scan runs for recovery: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	nowUTC := now.UTC()
	recovered := make([]ScanRunRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapScanRunRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		rec.Status = "interrupted"
		rec.ErrorMessage = "Scan interrupted by unexpected server restart"
		rec.FinishedAt = &nowUTC
		rec.UpdatedAt = nowUTC
		updated, updErr := r.CompleteScanRun(ctx, rec)
		if updErr != nil {
			return nil, updErr
		}
		recovered = append(recovered, updated)
	}
	return recovered, nil
}

// InsertScanFinding persists a single host discovery finding for a scan run.
func (r *SQLiteDiscoveryRepository) InsertScanFinding(ctx context.Context, finding ScanFindingRecord) (ScanFindingRecord, error) {
	row, err := r.queries.InsertScanFinding(ctx, sqlc.InsertScanFindingParams{
		ID:                 finding.ID,
		ScanRunID:          finding.ScanRunID,
		ProfileID:          finding.ProfileID,
		ProviderType:       finding.ProviderType,
		SubnetID:           nullableStringPtr(finding.SubnetID),
		IpAddress:          finding.IPAddress,
		MacAddress:         finding.MACAddress,
		HostnamesJson:      finding.HostnamesJSON,
		ReverseDns:         finding.ReverseDNS,
		MdnsHostname:       finding.MDNSHostname,
		DiscoveryMethod:    finding.DiscoveryMethod,
		RttMs:              nullableInt64Ptr(finding.RTTMs),
		OpenPortsJson:      finding.OpenPortsJSON,
		TlsSansJson:        finding.TLSSANsJSON,
		PrimaryApp:         finding.PrimaryApp,
		FingerprintSummary: finding.FingerprintSummary,
		DiscoveredAt:       finding.DiscoveredAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:          finding.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return ScanFindingRecord{}, fmt.Errorf("insert scan finding: %w", err)
	}
	return mapScanFindingRow(row)
}

// ListScanFindingsByRunID returns all persisted findings for a scan run ordered by IP.
func (r *SQLiteDiscoveryRepository) ListScanFindingsByRunID(ctx context.Context, scanRunID string) ([]ScanFindingRecord, error) {
	rows, err := r.queries.ListScanFindingsByRunID(ctx, scanRunID)
	if err != nil {
		return nil, fmt.Errorf("list scan findings: %w", err)
	}
	out := make([]ScanFindingRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapScanFindingRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

func mapScanProfileRow(row sqlc.ScanProfile) (ScanProfileRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return ScanProfileRecord{}, fmt.Errorf("parse scan profile created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return ScanProfileRecord{}, fmt.Errorf("parse scan profile updated_at: %w", err)
	}
	lastRunAt, err := parseOptionalTime(row.LastRunAt)
	if err != nil {
		return ScanProfileRecord{}, fmt.Errorf("parse scan profile last_run_at: %w", err)
	}
	return ScanProfileRecord{
		ID:            row.ID,
		Name:          row.Name,
		Description:   row.Description,
		ProviderType:  row.ProviderType,
		SubnetIDsJSON: row.SubnetIdsJson,
		CIDRsJSON:     row.CidrsJson,
		PortsJSON:     row.PortsJson,
		ICMPPing:      row.IcmpPing != 0,
		Concurrency:   int(row.Concurrency),
		TimeoutMs:     int(row.TimeoutMs),
		CronExpr:      row.CronExpr,
		Enabled:       row.Enabled != 0,
		ScheduleID:    nullStringToPtr(row.ScheduleID),
		LastRunID:     nullStringToPtr(row.LastRunID),
		LastRunStatus: row.LastRunStatus,
		LastRunAt:     lastRunAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func mapScanRunRow(row sqlc.ScanRun) (ScanRunRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return ScanRunRecord{}, fmt.Errorf("parse scan run created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return ScanRunRecord{}, fmt.Errorf("parse scan run updated_at: %w", err)
	}
	startedAt, err := parseOptionalTime(row.StartedAt)
	if err != nil {
		return ScanRunRecord{}, fmt.Errorf("parse scan run started_at: %w", err)
	}
	finishedAt, err := parseOptionalTime(row.FinishedAt)
	if err != nil {
		return ScanRunRecord{}, fmt.Errorf("parse scan run finished_at: %w", err)
	}
	return ScanRunRecord{
		ID:                  row.ID,
		ProfileID:           row.ProfileID,
		ProfileName:         row.ProfileName,
		ProviderType:        row.ProviderType,
		JobRunID:            nullStringToPtr(row.JobRunID),
		Status:              row.Status,
		TriggerSource:       row.TriggerSource,
		TriggeredByName:     row.TriggeredByName,
		DiscoveryMode:       row.DiscoveryMode,
		DiscoveryModeReason: row.DiscoveryModeReason,
		TargetsJSON:         row.TargetsJson,
		PortsJSON:           row.PortsJson,
		HostsTotal:          int(row.HostsTotal),
		HostsChecked:        int(row.HostsChecked),
		LiveHosts:           int(row.LiveHosts),
		PortsTotal:          int(row.PortsTotal),
		PortsChecked:        int(row.PortsChecked),
		OpenPorts:           int(row.OpenPorts),
		FindingsCount:       int(row.FindingsCount),
		ErrorMessage:        row.ErrorMessage,
		StartedAt:           startedAt,
		FinishedAt:          finishedAt,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
	}, nil
}

func mapScanRunRows(rows []sqlc.ScanRun) ([]ScanRunRecord, error) {
	out := make([]ScanRunRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapScanRunRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func mapScanFindingRow(row sqlc.ScanFinding) (ScanFindingRecord, error) {
	discoveredAt, err := time.Parse(time.RFC3339Nano, row.DiscoveredAt)
	if err != nil {
		return ScanFindingRecord{}, fmt.Errorf("parse scan finding discovered_at: %w", err)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return ScanFindingRecord{}, fmt.Errorf("parse scan finding created_at: %w", err)
	}
	var rttPtr *int64
	if row.RttMs.Valid {
		v := row.RttMs.Int64
		rttPtr = &v
	}
	return ScanFindingRecord{
		ID:                 row.ID,
		ScanRunID:          row.ScanRunID,
		ProfileID:          row.ProfileID,
		ProviderType:       row.ProviderType,
		SubnetID:           nullStringToPtr(row.SubnetID),
		IPAddress:          row.IpAddress,
		MACAddress:         row.MacAddress,
		HostnamesJSON:      row.HostnamesJson,
		ReverseDNS:         row.ReverseDns,
		MDNSHostname:       row.MdnsHostname,
		DiscoveryMethod:    row.DiscoveryMethod,
		RTTMs:              rttPtr,
		OpenPortsJSON:      row.OpenPortsJson,
		TLSSANsJSON:        row.TlsSansJson,
		PrimaryApp:         row.PrimaryApp,
		FingerprintSummary: row.FingerprintSummary,
		DiscoveredAt:       discoveredAt,
		CreatedAt:          createdAt,
	}, nil
}

func nullableInt64Ptr(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}
