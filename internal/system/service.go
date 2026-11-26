package system

import (
	"context"
	"time"

	"homa/internal/db"
)

// DatabaseStatus represents the runtime health of Homa's persistence engine.
type DatabaseStatus struct {
	Status        string `json:"status" doc:"Database readiness status"`
	Driver        string `json:"driver" doc:"Active database driver"`
	JournalMode   string `json:"journal_mode" doc:"SQLite journal mode"`
	SchemaVersion int64  `json:"schema_version" doc:"Latest applied migration version"`
}

// Health represents overall Homa server and persistence health.
type Health struct {
	Status    string         `json:"status" doc:"Overall service status"`
	Version   string         `json:"version" doc:"Running Homa build version"`
	Timestamp string         `json:"timestamp" doc:"UTC server timestamp in RFC3339 format"`
	Database  DatabaseStatus `json:"database" doc:"Embedded database health details"`
}

// Service provides system-level operational status.
type Service struct {
	repo    db.SystemRepository
	version string
}

// NewService creates a system Service backed by repo.
func NewService(repo db.SystemRepository, version string) *Service {
	if version == "" {
		version = "dev"
	}
	return &Service{
		repo:    repo,
		version: version,
	}
}

// Health inspects database readiness and builds the system status payload.
func (s *Service) Health(ctx context.Context) (Health, error) {
	dbHealth, err := s.repo.Check(ctx)
	if err != nil {
		return Health{}, err
	}

	return Health{
		Status:    "ok",
		Version:   s.version,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Database: DatabaseStatus{
			Status:        "ok",
			Driver:        dbHealth.Driver,
			JournalMode:   dbHealth.JournalMode,
			SchemaVersion: dbHealth.SchemaVersion,
		},
	}, nil
}
