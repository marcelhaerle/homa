package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"homa/internal/db/sqlc"
)

var (
	// ErrNotFound indicates a requested record does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrBootstrapLocked indicates initial administrator setup has already completed.
	ErrBootstrapLocked = errors.New("initial bootstrap is locked")
)

// UserRecord represents a persisted user account.
type UserRecord struct {
	ID              string
	Email           string
	DisplayName     string
	PasswordHash    string
	Role            string
	AuthSource      string
	ExternalSubject string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// SessionRecord represents a persisted authenticated browser session.
type SessionRecord struct {
	ID         string
	UserID     string
	TokenHash  string
	IPAddress  string
	UserAgent  string
	ExpiresAt  time.Time
	LastSeenAt time.Time
	CreatedAt  time.Time
}

// SessionWithUser pairs an active session with its owning user account.
type SessionWithUser struct {
	Session SessionRecord
	User    UserRecord
}

// APITokenRecord represents a persisted hashed API bearer token.
type APITokenRecord struct {
	ID          string
	UserID      string
	Name        string
	TokenPrefix string
	TokenHash   string
	Scopes      []string
	LastUsedAt  *time.Time
	LastUsedIP  string
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

// APITokenWithUser pairs a stored API token with its owning user account.
type APITokenWithUser struct {
	Token APITokenRecord
	User  UserRecord
}

// AuthRepository abstracts persistence for users, sessions, and API tokens.
type AuthRepository interface {
	IsInitialized(ctx context.Context) (bool, error)
	BootstrapAdmin(ctx context.Context, user UserRecord) (UserRecord, error)
	GetUserByEmail(ctx context.Context, email string) (UserRecord, error)
	CreateSession(ctx context.Context, session SessionRecord) (SessionRecord, error)
	GetSessionWithUserByTokenHash(ctx context.Context, tokenHash string) (SessionWithUser, error)
	TouchSession(ctx context.Context, id string, lastSeenAt time.Time) error
	DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error
	DeleteSessionByID(ctx context.Context, id string) error
	CreateAPIToken(ctx context.Context, token APITokenRecord) (APITokenRecord, error)
	ListAPITokensByUserID(ctx context.Context, userID string) ([]APITokenRecord, error)
	GetAPITokenByIDForUser(ctx context.Context, id, userID string) (APITokenRecord, error)
	GetAPITokenWithUserByHash(ctx context.Context, tokenHash string) (APITokenWithUser, error)
	TouchAPITokenUsage(ctx context.Context, id string, usedAt time.Time, ip string) error
	RevokeAPIToken(ctx context.Context, id, userID string, revokedAt time.Time) (bool, error)
}

// SQLiteAuthRepository implements AuthRepository against SQLite via sqlc.
type SQLiteAuthRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteAuthRepository constructs a SQLite-backed AuthRepository.
func NewSQLiteAuthRepository(conn *sql.DB) *SQLiteAuthRepository {
	return &SQLiteAuthRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// IsInitialized returns true once the bootstrap lock exists or any user has been created.
func (r *SQLiteAuthRepository) IsInitialized(ctx context.Context) (bool, error) {
	if _, err := r.queries.GetSystemMeta(ctx, "bootstrap_completed"); err == nil {
		return true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("check bootstrap lock: %w", err)
	}

	count, err := r.queries.CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("count users: %w", err)
	}
	return count > 0, nil
}

// BootstrapAdmin atomically creates the first admin user and permanently records the bootstrap lock.
func (r *SQLiteAuthRepository) BootstrapAdmin(ctx context.Context, user UserRecord) (UserRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return UserRecord{}, fmt.Errorf("begin bootstrap tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)

	count, err := qtx.CountUsers(ctx)
	if err != nil {
		return UserRecord{}, fmt.Errorf("count users during bootstrap: %w", err)
	}
	if count > 0 {
		return UserRecord{}, ErrBootstrapLocked
	}

	nowStr := user.CreatedAt.UTC().Format(time.RFC3339Nano)
	if err := qtx.InsertBootstrapLock(ctx, nowStr); err != nil {
		if isUniqueConstraintErr(err) {
			return UserRecord{}, ErrBootstrapLocked
		}
		return UserRecord{}, fmt.Errorf("record bootstrap lock: %w", err)
	}

	row, err := qtx.CreateUser(ctx, sqlc.CreateUserParams{
		ID:              user.ID,
		Email:           user.Email,
		DisplayName:     user.DisplayName,
		PasswordHash:    nullableString(user.PasswordHash),
		Role:            user.Role,
		AuthSource:      user.AuthSource,
		ExternalSubject: nullableString(user.ExternalSubject),
		CreatedAt:       nowStr,
		UpdatedAt:       user.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return UserRecord{}, fmt.Errorf("create initial admin user: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return UserRecord{}, fmt.Errorf("commit bootstrap tx: %w", err)
	}

	return mapUserRow(row)
}

// GetUserByEmail fetches a user account by normalized email address.
func (r *SQLiteAuthRepository) GetUserByEmail(ctx context.Context, email string) (UserRecord, error) {
	row, err := r.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return UserRecord{}, ErrNotFound
		}
		return UserRecord{}, fmt.Errorf("get user by email: %w", err)
	}
	return mapUserRow(row)
}

// CreateSession stores a hashed session token.
func (r *SQLiteAuthRepository) CreateSession(ctx context.Context, session SessionRecord) (SessionRecord, error) {
	row, err := r.queries.CreateSession(ctx, sqlc.CreateSessionParams{
		ID:         session.ID,
		UserID:     session.UserID,
		TokenHash:  session.TokenHash,
		IpAddress:  session.IPAddress,
		UserAgent:  session.UserAgent,
		ExpiresAt:  session.ExpiresAt.UTC().Format(time.RFC3339Nano),
		LastSeenAt: session.LastSeenAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:  session.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return SessionRecord{}, fmt.Errorf("create session: %w", err)
	}
	return mapSessionRow(row)
}

// GetSessionWithUserByTokenHash loads a session and its associated user by SHA-256 token hash.
func (r *SQLiteAuthRepository) GetSessionWithUserByTokenHash(ctx context.Context, tokenHash string) (SessionWithUser, error) {
	row, err := r.queries.GetSessionWithUserByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SessionWithUser{}, ErrNotFound
		}
		return SessionWithUser{}, fmt.Errorf("get session by token hash: %w", err)
	}

	session, err := mapSessionRow(sqlc.Session{
		ID:         row.SessionID,
		UserID:     row.SessionUserID,
		TokenHash:  tokenHash,
		ExpiresAt:  row.SessionExpiresAt,
		LastSeenAt: row.SessionLastSeenAt,
		CreatedAt:  row.SessionCreatedAt,
	})
	if err != nil {
		return SessionWithUser{}, err
	}

	user, err := mapUserRow(sqlc.User{
		ID:          row.UserID,
		Email:       row.UserEmail,
		DisplayName: row.UserDisplayName,
		Role:        row.UserRole,
		AuthSource:  row.UserAuthSource,
		CreatedAt:   row.UserCreatedAt,
		UpdatedAt:   row.UserUpdatedAt,
	})
	if err != nil {
		return SessionWithUser{}, err
	}

	return SessionWithUser{Session: session, User: user}, nil
}

// TouchSession updates the last_seen_at timestamp for a session.
func (r *SQLiteAuthRepository) TouchSession(ctx context.Context, id string, lastSeenAt time.Time) error {
	if err := r.queries.TouchSession(ctx, sqlc.TouchSessionParams{
		LastSeenAt: lastSeenAt.UTC().Format(time.RFC3339Nano),
		ID:         id,
	}); err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

// DeleteSessionByTokenHash removes a session matching tokenHash.
func (r *SQLiteAuthRepository) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	if err := r.queries.DeleteSessionByTokenHash(ctx, tokenHash); err != nil {
		return fmt.Errorf("delete session by token hash: %w", err)
	}
	return nil
}

// DeleteSessionByID removes a session by ID.
func (r *SQLiteAuthRepository) DeleteSessionByID(ctx context.Context, id string) error {
	if err := r.queries.DeleteSessionByID(ctx, id); err != nil {
		return fmt.Errorf("delete session by id: %w", err)
	}
	return nil
}

// CreateAPIToken persists a new hashed API token.
func (r *SQLiteAuthRepository) CreateAPIToken(ctx context.Context, token APITokenRecord) (APITokenRecord, error) {
	scopesJSON, err := json.Marshal(token.Scopes)
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("marshal token scopes: %w", err)
	}

	row, err := r.queries.CreateAPIToken(ctx, sqlc.CreateAPITokenParams{
		ID:          token.ID,
		UserID:      token.UserID,
		Name:        token.Name,
		TokenPrefix: token.TokenPrefix,
		TokenHash:   token.TokenHash,
		Scopes:      string(scopesJSON),
		LastUsedAt:  nullableTime(token.LastUsedAt),
		LastUsedIp:  nullableString(token.LastUsedIP),
		ExpiresAt:   nullableTime(token.ExpiresAt),
		RevokedAt:   nullableTime(token.RevokedAt),
		CreatedAt:   token.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("create api token: %w", err)
	}
	return mapAPITokenRow(row)
}

// ListAPITokensByUserID returns all API tokens created by userID.
func (r *SQLiteAuthRepository) ListAPITokensByUserID(ctx context.Context, userID string) ([]APITokenRecord, error) {
	rows, err := r.queries.ListAPITokensByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	tokens := make([]APITokenRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapAPITokenRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		tokens = append(tokens, rec)
	}
	return tokens, nil
}

// GetAPITokenByIDForUser fetches an API token belonging to userID.
func (r *SQLiteAuthRepository) GetAPITokenByIDForUser(ctx context.Context, id, userID string) (APITokenRecord, error) {
	row, err := r.queries.GetAPITokenByIDForUser(ctx, sqlc.GetAPITokenByIDForUserParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return APITokenRecord{}, ErrNotFound
		}
		return APITokenRecord{}, fmt.Errorf("get api token: %w", err)
	}
	return mapAPITokenRow(row)
}

// GetAPITokenWithUserByHash loads an API token and its owning user by SHA-256 hash.
func (r *SQLiteAuthRepository) GetAPITokenWithUserByHash(ctx context.Context, tokenHash string) (APITokenWithUser, error) {
	row, err := r.queries.GetAPITokenWithUserByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return APITokenWithUser{}, ErrNotFound
		}
		return APITokenWithUser{}, fmt.Errorf("get api token by hash: %w", err)
	}

	token, err := mapAPITokenRow(sqlc.ApiToken{
		ID:          row.TokenID,
		UserID:      row.TokenUserID,
		Name:        row.TokenName,
		TokenPrefix: row.TokenPrefix,
		TokenHash:   tokenHash,
		Scopes:      row.TokenScopes,
		LastUsedAt:  row.TokenLastUsedAt,
		LastUsedIp:  row.TokenLastUsedIp,
		ExpiresAt:   row.TokenExpiresAt,
		RevokedAt:   row.TokenRevokedAt,
		CreatedAt:   row.TokenCreatedAt,
	})
	if err != nil {
		return APITokenWithUser{}, err
	}

	user, err := mapUserRow(sqlc.User{
		ID:          row.UserID,
		Email:       row.UserEmail,
		DisplayName: row.UserDisplayName,
		Role:        row.UserRole,
		AuthSource:  row.UserAuthSource,
		CreatedAt:   row.UserCreatedAt,
		UpdatedAt:   row.UserUpdatedAt,
	})
	if err != nil {
		return APITokenWithUser{}, err
	}

	return APITokenWithUser{Token: token, User: user}, nil
}

// TouchAPITokenUsage records last-used timestamp and remote IP metadata.
func (r *SQLiteAuthRepository) TouchAPITokenUsage(ctx context.Context, id string, usedAt time.Time, ip string) error {
	if err := r.queries.TouchAPITokenUsage(ctx, sqlc.TouchAPITokenUsageParams{
		LastUsedAt: sql.NullString{String: usedAt.UTC().Format(time.RFC3339Nano), Valid: true},
		LastUsedIp: nullableString(ip),
		ID:         id,
	}); err != nil {
		return fmt.Errorf("touch api token usage: %w", err)
	}
	return nil
}

// RevokeAPIToken marks an API token revoked if it belongs to userID and is not already revoked.
func (r *SQLiteAuthRepository) RevokeAPIToken(ctx context.Context, id, userID string, revokedAt time.Time) (bool, error) {
	affected, err := r.queries.RevokeAPIToken(ctx, sqlc.RevokeAPITokenParams{
		RevokedAt: sql.NullString{String: revokedAt.UTC().Format(time.RFC3339Nano), Valid: true},
		ID:        id,
		UserID:    userID,
	})
	if err != nil {
		return false, fmt.Errorf("revoke api token: %w", err)
	}
	return affected > 0, nil
}

func mapUserRow(row sqlc.User) (UserRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return UserRecord{}, fmt.Errorf("parse user created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return UserRecord{}, fmt.Errorf("parse user updated_at: %w", err)
	}
	return UserRecord{
		ID:              row.ID,
		Email:           row.Email,
		DisplayName:     row.DisplayName,
		PasswordHash:    row.PasswordHash.String,
		Role:            row.Role,
		AuthSource:      row.AuthSource,
		ExternalSubject: row.ExternalSubject.String,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func mapSessionRow(row sqlc.Session) (SessionRecord, error) {
	expiresAt, err := parseTimestamp(row.ExpiresAt)
	if err != nil {
		return SessionRecord{}, fmt.Errorf("parse session expires_at: %w", err)
	}
	lastSeenAt, err := parseTimestamp(row.LastSeenAt)
	if err != nil {
		return SessionRecord{}, fmt.Errorf("parse session last_seen_at: %w", err)
	}
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return SessionRecord{}, fmt.Errorf("parse session created_at: %w", err)
	}
	return SessionRecord{
		ID:         row.ID,
		UserID:     row.UserID,
		TokenHash:  row.TokenHash,
		IPAddress:  row.IpAddress,
		UserAgent:  row.UserAgent,
		ExpiresAt:  expiresAt,
		LastSeenAt: lastSeenAt,
		CreatedAt:  createdAt,
	}, nil
}

func mapAPITokenRow(row sqlc.ApiToken) (APITokenRecord, error) {
	var scopes []string
	if err := json.Unmarshal([]byte(row.Scopes), &scopes); err != nil {
		return APITokenRecord{}, fmt.Errorf("unmarshal api token scopes: %w", err)
	}
	lastUsedAt, err := parseNullTimestamp(row.LastUsedAt)
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("parse token last_used_at: %w", err)
	}
	expiresAt, err := parseNullTimestamp(row.ExpiresAt)
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("parse token expires_at: %w", err)
	}
	revokedAt, err := parseNullTimestamp(row.RevokedAt)
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("parse token revoked_at: %w", err)
	}
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return APITokenRecord{}, fmt.Errorf("parse token created_at: %w", err)
	}
	return APITokenRecord{
		ID:          row.ID,
		UserID:      row.UserID,
		Name:        row.Name,
		TokenPrefix: row.TokenPrefix,
		TokenHash:   row.TokenHash,
		Scopes:      scopes,
		LastUsedAt:  lastUsedAt,
		LastUsedIP:  row.LastUsedIp.String,
		ExpiresAt:   expiresAt,
		RevokedAt:   revokedAt,
		CreatedAt:   createdAt,
	}, nil
}

func nullableString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullableTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339Nano), Valid: true}
}

func parseTimestamp(raw string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, raw)
}

func parseNullTimestamp(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	parsed, err := parseTimestamp(ns.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func isUniqueConstraintErr(err error) bool {
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}
