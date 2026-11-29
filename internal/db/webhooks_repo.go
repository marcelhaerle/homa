package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// WebhookRecord represents a persisted outgoing webhook subscription row.
type WebhookRecord struct {
	ID                 string
	Name               string
	URL                string
	PayloadFormat      string
	EventsJSON         string
	AuthHeaderName     string
	SecretCiphertext   string
	SecretUpdatedAt    *time.Time
	Enabled            bool
	TimeoutSeconds     int
	MaxRetries         int
	LastDeliveryStatus string
	LastDeliveryAt     *time.Time
	LastError          string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// WebhookDeliveryRecord represents a persisted webhook delivery audit record.
type WebhookDeliveryRecord struct {
	ID            string
	WebhookID     string
	WebhookName   string
	EventType     string
	PayloadFormat string
	Status        string
	Attempts      int
	HTTPStatus    *int
	RequestBody   string
	ResponseBody  string
	ErrorMessage  string
	DurationMs    int64
	IsTest        bool
	TriggeredAt   time.Time
	CompletedAt   *time.Time
	CreatedAt     time.Time
}

// WebhookDeliveryOutcome captures the final persisted result of a delivery attempt sequence.
type WebhookDeliveryOutcome struct {
	Status       string
	Attempts     int
	HTTPStatus   *int
	ResponseBody string
	ErrorMessage string
	DurationMs   int64
	CompletedAt  *time.Time
}

// WebhookRepository abstracts persistence for outgoing webhook subscriptions and delivery history.
type WebhookRepository interface {
	CreateWebhook(ctx context.Context, rec WebhookRecord) (WebhookRecord, error)
	GetWebhookByID(ctx context.Context, id string) (WebhookRecord, error)
	ListAllWebhooks(ctx context.Context) ([]WebhookRecord, error)
	ListEnabledWebhooks(ctx context.Context) ([]WebhookRecord, error)
	UpdateWebhook(ctx context.Context, rec WebhookRecord) (WebhookRecord, error)
	UpdateWebhookDeliveryStatus(ctx context.Context, id, status string, deliveredAt *time.Time, lastError string, updatedAt time.Time) (WebhookRecord, error)
	DeleteWebhook(ctx context.Context, id string) (bool, error)

	CreateDelivery(ctx context.Context, rec WebhookDeliveryRecord) (WebhookDeliveryRecord, error)
	UpdateDeliveryOutcome(ctx context.Context, id string, outcome WebhookDeliveryOutcome) (WebhookDeliveryRecord, error)
	ListDeliveriesByWebhookID(ctx context.Context, webhookID string, limit, offset int) ([]WebhookDeliveryRecord, int, error)
}

// SQLiteWebhookRepository implements WebhookRepository against SQLite via sqlc.
type SQLiteWebhookRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteWebhookRepository constructs a SQLite-backed WebhookRepository.
func NewSQLiteWebhookRepository(conn *sql.DB) *SQLiteWebhookRepository {
	return &SQLiteWebhookRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateWebhook inserts a new webhook subscription row.
func (r *SQLiteWebhookRepository) CreateWebhook(ctx context.Context, rec WebhookRecord) (WebhookRecord, error) {
	enabled := int64(0)
	if rec.Enabled {
		enabled = 1
	}
	row, err := r.queries.CreateWebhook(ctx, sqlc.CreateWebhookParams{
		ID:                 rec.ID,
		Name:               rec.Name,
		Url:                rec.URL,
		PayloadFormat:      rec.PayloadFormat,
		EventsJson:         rec.EventsJSON,
		AuthHeaderName:     rec.AuthHeaderName,
		SecretCiphertext:   rec.SecretCiphertext,
		SecretUpdatedAt:    nullableTimePtr(rec.SecretUpdatedAt),
		Enabled:            enabled,
		TimeoutSeconds:     int64(rec.TimeoutSeconds),
		MaxRetries:         int64(rec.MaxRetries),
		LastDeliveryStatus: rec.LastDeliveryStatus,
		LastDeliveryAt:     nullableTimePtr(rec.LastDeliveryAt),
		LastError:          rec.LastError,
		CreatedAt:          rec.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:          rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return WebhookRecord{}, ErrConflict
		}
		return WebhookRecord{}, err
	}
	return mapWebhookRow(row)
}

// GetWebhookByID fetches a single webhook by ID.
func (r *SQLiteWebhookRepository) GetWebhookByID(ctx context.Context, id string) (WebhookRecord, error) {
	row, err := r.queries.GetWebhookByID(ctx, id)
	if err != nil {
		return WebhookRecord{}, err
	}
	return mapWebhookRow(row)
}

// ListAllWebhooks returns all webhooks ordered alphabetically by name.
func (r *SQLiteWebhookRepository) ListAllWebhooks(ctx context.Context) ([]WebhookRecord, error) {
	rows, err := r.queries.ListAllWebhooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookRecord, 0, len(rows))
	for _, row := range rows {
		mapped, mapErr := mapWebhookRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, mapped)
	}
	return out, nil
}

// ListEnabledWebhooks returns only enabled webhooks for event dispatch.
func (r *SQLiteWebhookRepository) ListEnabledWebhooks(ctx context.Context) ([]WebhookRecord, error) {
	rows, err := r.queries.ListEnabledWebhooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookRecord, 0, len(rows))
	for _, row := range rows {
		mapped, mapErr := mapWebhookRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, mapped)
	}
	return out, nil
}

// UpdateWebhook updates a webhook subscription row.
func (r *SQLiteWebhookRepository) UpdateWebhook(ctx context.Context, rec WebhookRecord) (WebhookRecord, error) {
	enabled := int64(0)
	if rec.Enabled {
		enabled = 1
	}
	row, err := r.queries.UpdateWebhook(ctx, sqlc.UpdateWebhookParams{
		Name:             rec.Name,
		Url:              rec.URL,
		PayloadFormat:    rec.PayloadFormat,
		EventsJson:       rec.EventsJSON,
		AuthHeaderName:   rec.AuthHeaderName,
		SecretCiphertext: rec.SecretCiphertext,
		SecretUpdatedAt:  nullableTimePtr(rec.SecretUpdatedAt),
		Enabled:          enabled,
		TimeoutSeconds:   int64(rec.TimeoutSeconds),
		MaxRetries:       int64(rec.MaxRetries),
		UpdatedAt:        rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:               rec.ID,
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return WebhookRecord{}, ErrConflict
		}
		return WebhookRecord{}, err
	}
	return mapWebhookRow(row)
}

// UpdateWebhookDeliveryStatus records the latest delivery status and error message on a webhook.
func (r *SQLiteWebhookRepository) UpdateWebhookDeliveryStatus(
	ctx context.Context,
	id, status string,
	deliveredAt *time.Time,
	lastError string,
	updatedAt time.Time,
) (WebhookRecord, error) {
	row, err := r.queries.UpdateWebhookDeliveryStatus(ctx, sqlc.UpdateWebhookDeliveryStatusParams{
		LastDeliveryStatus: status,
		LastDeliveryAt:     nullableTimePtr(deliveredAt),
		LastError:          lastError,
		UpdatedAt:          updatedAt.UTC().Format(time.RFC3339Nano),
		ID:                 id,
	})
	if err != nil {
		return WebhookRecord{}, err
	}
	return mapWebhookRow(row)
}

// DeleteWebhook deletes a webhook and its cascaded deliveries.
func (r *SQLiteWebhookRepository) DeleteWebhook(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteWebhook(ctx, id)
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// CreateDelivery inserts a new webhook delivery audit record.
func (r *SQLiteWebhookRepository) CreateDelivery(ctx context.Context, rec WebhookDeliveryRecord) (WebhookDeliveryRecord, error) {
	isTest := int64(0)
	if rec.IsTest {
		isTest = 1
	}
	var httpStatus sql.NullInt64
	if rec.HTTPStatus != nil {
		httpStatus = sql.NullInt64{Int64: int64(*rec.HTTPStatus), Valid: true}
	}
	row, err := r.queries.CreateWebhookDelivery(ctx, sqlc.CreateWebhookDeliveryParams{
		ID:            rec.ID,
		WebhookID:     rec.WebhookID,
		WebhookName:   rec.WebhookName,
		EventType:     rec.EventType,
		PayloadFormat: rec.PayloadFormat,
		Status:        rec.Status,
		Attempts:      int64(rec.Attempts),
		HttpStatus:    httpStatus,
		RequestBody:   rec.RequestBody,
		ResponseBody:  rec.ResponseBody,
		ErrorMessage:  rec.ErrorMessage,
		DurationMs:    rec.DurationMs,
		IsTest:        isTest,
		TriggeredAt:   rec.TriggeredAt.UTC().Format(time.RFC3339Nano),
		CompletedAt:   nullableTimePtr(rec.CompletedAt),
		CreatedAt:     rec.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return WebhookDeliveryRecord{}, err
	}
	return mapWebhookDeliveryRow(row)
}

// UpdateDeliveryOutcome updates the final outcome of a webhook delivery attempt sequence.
func (r *SQLiteWebhookRepository) UpdateDeliveryOutcome(
	ctx context.Context,
	id string,
	outcome WebhookDeliveryOutcome,
) (WebhookDeliveryRecord, error) {
	var statusNull sql.NullInt64
	if outcome.HTTPStatus != nil {
		statusNull = sql.NullInt64{Int64: int64(*outcome.HTTPStatus), Valid: true}
	}
	row, err := r.queries.UpdateWebhookDeliveryOutcome(ctx, sqlc.UpdateWebhookDeliveryOutcomeParams{
		Status:       outcome.Status,
		Attempts:     int64(outcome.Attempts),
		HttpStatus:   statusNull,
		ResponseBody: outcome.ResponseBody,
		ErrorMessage: outcome.ErrorMessage,
		DurationMs:   outcome.DurationMs,
		CompletedAt:  nullableTimePtr(outcome.CompletedAt),
		ID:           id,
	})
	if err != nil {
		return WebhookDeliveryRecord{}, err
	}
	return mapWebhookDeliveryRow(row)
}

// ListDeliveriesByWebhookID returns paginated delivery audit history for a specific webhook.
func (r *SQLiteWebhookRepository) ListDeliveriesByWebhookID(
	ctx context.Context,
	webhookID string,
	limit, offset int,
) ([]WebhookDeliveryRecord, int, error) {
	total, err := r.queries.CountWebhookDeliveriesByWebhookID(ctx, webhookID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListWebhookDeliveriesByWebhookID(ctx, sqlc.ListWebhookDeliveriesByWebhookIDParams{
		WebhookID: webhookID,
		Limit:     int64(limit),
		Offset:    int64(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]WebhookDeliveryRecord, 0, len(rows))
	for _, row := range rows {
		mapped, mapErr := mapWebhookDeliveryRow(row)
		if mapErr != nil {
			return nil, 0, mapErr
		}
		out = append(out, mapped)
	}
	return out, int(total), nil
}

func mapWebhookRow(row sqlc.Webhook) (WebhookRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return WebhookRecord{}, fmt.Errorf("parse webhook created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return WebhookRecord{}, fmt.Errorf("parse webhook updated_at: %w", err)
	}
	secretUpdatedAt, err := parseOptionalTime(row.SecretUpdatedAt)
	if err != nil {
		return WebhookRecord{}, fmt.Errorf("parse webhook secret_updated_at: %w", err)
	}
	lastDeliveryAt, err := parseOptionalTime(row.LastDeliveryAt)
	if err != nil {
		return WebhookRecord{}, fmt.Errorf("parse webhook last_delivery_at: %w", err)
	}

	return WebhookRecord{
		ID:                 row.ID,
		Name:               row.Name,
		URL:                row.Url,
		PayloadFormat:      row.PayloadFormat,
		EventsJSON:         row.EventsJson,
		AuthHeaderName:     row.AuthHeaderName,
		SecretCiphertext:   row.SecretCiphertext,
		SecretUpdatedAt:    secretUpdatedAt,
		Enabled:            row.Enabled != 0,
		TimeoutSeconds:     int(row.TimeoutSeconds),
		MaxRetries:         int(row.MaxRetries),
		LastDeliveryStatus: row.LastDeliveryStatus,
		LastDeliveryAt:     lastDeliveryAt,
		LastError:          row.LastError,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func mapWebhookDeliveryRow(row sqlc.WebhookDelivery) (WebhookDeliveryRecord, error) {
	triggeredAt, err := time.Parse(time.RFC3339Nano, row.TriggeredAt)
	if err != nil {
		return WebhookDeliveryRecord{}, fmt.Errorf("parse webhook delivery triggered_at: %w", err)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return WebhookDeliveryRecord{}, fmt.Errorf("parse webhook delivery created_at: %w", err)
	}
	completedAt, err := parseOptionalTime(row.CompletedAt)
	if err != nil {
		return WebhookDeliveryRecord{}, fmt.Errorf("parse webhook delivery completed_at: %w", err)
	}
	var httpStatus *int
	if row.HttpStatus.Valid {
		v := int(row.HttpStatus.Int64)
		httpStatus = &v
	}

	return WebhookDeliveryRecord{
		ID:            row.ID,
		WebhookID:     row.WebhookID,
		WebhookName:   row.WebhookName,
		EventType:     row.EventType,
		PayloadFormat: row.PayloadFormat,
		Status:        row.Status,
		Attempts:      int(row.Attempts),
		HTTPStatus:    httpStatus,
		RequestBody:   row.RequestBody,
		ResponseBody:  row.ResponseBody,
		ErrorMessage:  row.ErrorMessage,
		DurationMs:    row.DurationMs,
		IsTest:        row.IsTest != 0,
		TriggeredAt:   triggeredAt,
		CompletedAt:   completedAt,
		CreatedAt:     createdAt,
	}, nil
}
