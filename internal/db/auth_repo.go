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

// OIDCConfigRecord stores persisted OpenID Connect provider settings.
type OIDCConfigRecord struct {
	Enabled                bool
	DisplayName            string
	IssuerURL              string
	ClientID               string
	ClientSecretCiphertext string
	ClientSecretUpdatedAt  *time.Time
	Scopes                 string
	AutoProvision          bool
	DefaultRole            string
	UpdatedAt              time.Time
}

// OIDCStateRecord stores a single-use authorization-code flow state and nonce.
type OIDCStateRecord struct {
	StateHash    string
	Nonce        string
	CodeVerifier string
	RedirectURI  string
	ReturnTo     string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

// ForwardAuthConfigRecord stores persisted reverse-proxy forward-auth settings.
type ForwardAuthConfigRecord struct {
	Enabled           bool
	UserHeader        string
	EmailHeader       string
	NameHeader        string
	TrustedProxyCIDRs []string
	AutoProvision     bool
	DefaultRole       string
	UpdatedAt         time.Time
}

// AuthRepository abstracts persistence for users, sessions, API tokens, OIDC, and Forward-Auth settings.
type AuthRepository interface {
	IsInitialized(ctx context.Context) (bool, error)
	BootstrapAdmin(ctx context.Context, user UserRecord) (UserRecord, error)
	CreateUser(ctx context.Context, user UserRecord) (UserRecord, error)
	GetUserByEmail(ctx context.Context, email string) (UserRecord, error)
	GetUserByExternalSubject(ctx context.Context, subject string) (UserRecord, error)
	LinkUserExternalSubject(ctx context.Context, id, externalSubject string, updatedAt time.Time) (UserRecord, error)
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
	GetOIDCConfig(ctx context.Context) (OIDCConfigRecord, error)
	UpsertOIDCConfig(ctx context.Context, cfg OIDCConfigRecord) (OIDCConfigRecord, error)
	CreateOIDCState(ctx context.Context, state OIDCStateRecord) error
	ConsumeOIDCState(ctx context.Context, stateHash string) (OIDCStateRecord, error)
	DeleteExpiredOIDCStates(ctx context.Context, now time.Time) error
	GetForwardAuthConfig(ctx context.Context) (ForwardAuthConfigRecord, error)
	UpsertForwardAuthConfig(ctx context.Context, cfg ForwardAuthConfigRecord) (ForwardAuthConfigRecord, error)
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

// CreateUser persists a new user account.
func (r *SQLiteAuthRepository) CreateUser(ctx context.Context, user UserRecord) (UserRecord, error) {
	row, err := r.queries.CreateUser(ctx, sqlc.CreateUserParams{
		ID:              user.ID,
		Email:           user.Email,
		DisplayName:     user.DisplayName,
		PasswordHash:    nullableString(user.PasswordHash),
		Role:            user.Role,
		AuthSource:      user.AuthSource,
		ExternalSubject: nullableString(user.ExternalSubject),
		CreatedAt:       user.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:       user.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return UserRecord{}, ErrConflict
		}
		return UserRecord{}, fmt.Errorf("create user: %w", err)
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

// GetUserByExternalSubject fetches a user account by its external SSO/forward-auth subject identifier.
func (r *SQLiteAuthRepository) GetUserByExternalSubject(ctx context.Context, subject string) (UserRecord, error) {
	row, err := r.queries.GetUserByExternalSubject(ctx, nullableString(subject))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return UserRecord{}, ErrNotFound
		}
		return UserRecord{}, fmt.Errorf("get user by external subject: %w", err)
	}
	return mapUserRow(row)
}

// LinkUserExternalSubject records an external_subject on an existing user if not already set,
// preserving existing password hash, role, and auth_source.
func (r *SQLiteAuthRepository) LinkUserExternalSubject(ctx context.Context, id, externalSubject string, updatedAt time.Time) (UserRecord, error) {
	row, err := r.queries.UpdateUserExternalIdentity(ctx, sqlc.UpdateUserExternalIdentityParams{
		ExternalSubject: nullableString(externalSubject),
		UpdatedAt:       updatedAt.UTC().Format(time.RFC3339Nano),
		ID:              id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return UserRecord{}, ErrNotFound
		}
		if isUniqueConstraintErr(err) {
			return UserRecord{}, ErrConflict
		}
		return UserRecord{}, fmt.Errorf("link user external subject: %w", err)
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

// GetOIDCConfig loads persisted OIDC provider settings.
func (r *SQLiteAuthRepository) GetOIDCConfig(ctx context.Context) (OIDCConfigRecord, error) {
	row, err := r.queries.GetOIDCConfig(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OIDCConfigRecord{}, ErrNotFound
		}
		return OIDCConfigRecord{}, fmt.Errorf("get oidc config: %w", err)
	}
	return mapOIDCConfigRow(row)
}

// UpsertOIDCConfig saves the singleton OIDC provider configuration.
func (r *SQLiteAuthRepository) UpsertOIDCConfig(ctx context.Context, cfg OIDCConfigRecord) (OIDCConfigRecord, error) {
	row, err := r.queries.UpsertOIDCConfig(ctx, sqlc.UpsertOIDCConfigParams{
		Enabled:                boolToInt64(cfg.Enabled),
		DisplayName:            cfg.DisplayName,
		IssuerUrl:              cfg.IssuerURL,
		ClientID:               cfg.ClientID,
		ClientSecretCiphertext: cfg.ClientSecretCiphertext,
		ClientSecretUpdatedAt:  nullableTime(cfg.ClientSecretUpdatedAt),
		Scopes:                 cfg.Scopes,
		AutoProvision:          boolToInt64(cfg.AutoProvision),
		DefaultRole:            cfg.DefaultRole,
		UpdatedAt:              cfg.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return OIDCConfigRecord{}, fmt.Errorf("upsert oidc config: %w", err)
	}
	return mapOIDCConfigRow(row)
}

// CreateOIDCState persists a single-use OIDC authorization state record.
func (r *SQLiteAuthRepository) CreateOIDCState(ctx context.Context, state OIDCStateRecord) error {
	if err := r.queries.CreateOIDCState(ctx, sqlc.CreateOIDCStateParams{
		StateHash:    state.StateHash,
		Nonce:        state.Nonce,
		CodeVerifier: state.CodeVerifier,
		RedirectUri:  state.RedirectURI,
		ReturnTo:     state.ReturnTo,
		ExpiresAt:    state.ExpiresAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:    state.CreatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("create oidc state: %w", err)
	}
	return nil
}

// ConsumeOIDCState atomically retrieves and deletes a single-use OIDC state record by hash.
func (r *SQLiteAuthRepository) ConsumeOIDCState(ctx context.Context, stateHash string) (OIDCStateRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return OIDCStateRecord{}, fmt.Errorf("begin oidc state consume tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.GetOIDCStateByHash(ctx, stateHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OIDCStateRecord{}, ErrNotFound
		}
		return OIDCStateRecord{}, fmt.Errorf("get oidc state: %w", err)
	}

	deleted, err := qtx.DeleteOIDCStateByHash(ctx, stateHash)
	if err != nil {
		return OIDCStateRecord{}, fmt.Errorf("delete oidc state: %w", err)
	}
	if deleted == 0 {
		return OIDCStateRecord{}, ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return OIDCStateRecord{}, fmt.Errorf("commit oidc state consume tx: %w", err)
	}
	return mapOIDCStateRow(row)
}

// DeleteExpiredOIDCStates removes expired OIDC authorization state records.
func (r *SQLiteAuthRepository) DeleteExpiredOIDCStates(ctx context.Context, now time.Time) error {
	if err := r.queries.DeleteExpiredOIDCStates(ctx, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("delete expired oidc states: %w", err)
	}
	return nil
}

// GetForwardAuthConfig loads persisted forward-auth settings.
func (r *SQLiteAuthRepository) GetForwardAuthConfig(ctx context.Context) (ForwardAuthConfigRecord, error) {
	row, err := r.queries.GetForwardAuthConfig(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ForwardAuthConfigRecord{}, ErrNotFound
		}
		return ForwardAuthConfigRecord{}, fmt.Errorf("get forward auth config: %w", err)
	}
	return mapForwardAuthConfigRow(row)
}

// UpsertForwardAuthConfig saves the singleton forward-auth configuration.
func (r *SQLiteAuthRepository) UpsertForwardAuthConfig(ctx context.Context, cfg ForwardAuthConfigRecord) (ForwardAuthConfigRecord, error) {
	cidrs := cfg.TrustedProxyCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	cidrsJSON, err := json.Marshal(cidrs)
	if err != nil {
		return ForwardAuthConfigRecord{}, fmt.Errorf("marshal trusted proxy cidrs: %w", err)
	}

	row, err := r.queries.UpsertForwardAuthConfig(ctx, sqlc.UpsertForwardAuthConfigParams{
		Enabled:               boolToInt64(cfg.Enabled),
		UserHeader:            cfg.UserHeader,
		EmailHeader:           cfg.EmailHeader,
		NameHeader:            cfg.NameHeader,
		TrustedProxyCidrsJson: string(cidrsJSON),
		AutoProvision:         boolToInt64(cfg.AutoProvision),
		DefaultRole:           cfg.DefaultRole,
		UpdatedAt:             cfg.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return ForwardAuthConfigRecord{}, fmt.Errorf("upsert forward auth config: %w", err)
	}
	return mapForwardAuthConfigRow(row)
}

func mapOIDCConfigRow(row sqlc.AuthOidcConfig) (OIDCConfigRecord, error) {
	secretUpdatedAt, err := parseNullTimestamp(row.ClientSecretUpdatedAt)
	if err != nil {
		return OIDCConfigRecord{}, fmt.Errorf("parse oidc client_secret_updated_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return OIDCConfigRecord{}, fmt.Errorf("parse oidc updated_at: %w", err)
	}
	return OIDCConfigRecord{
		Enabled:                row.Enabled != 0,
		DisplayName:            row.DisplayName,
		IssuerURL:              row.IssuerUrl,
		ClientID:               row.ClientID,
		ClientSecretCiphertext: row.ClientSecretCiphertext,
		ClientSecretUpdatedAt:  secretUpdatedAt,
		Scopes:                 row.Scopes,
		AutoProvision:          row.AutoProvision != 0,
		DefaultRole:            row.DefaultRole,
		UpdatedAt:              updatedAt,
	}, nil
}

func mapOIDCStateRow(row sqlc.AuthOidcState) (OIDCStateRecord, error) {
	expiresAt, err := parseTimestamp(row.ExpiresAt)
	if err != nil {
		return OIDCStateRecord{}, fmt.Errorf("parse oidc state expires_at: %w", err)
	}
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return OIDCStateRecord{}, fmt.Errorf("parse oidc state created_at: %w", err)
	}
	return OIDCStateRecord{
		StateHash:    row.StateHash,
		Nonce:        row.Nonce,
		CodeVerifier: row.CodeVerifier,
		RedirectURI:  row.RedirectUri,
		ReturnTo:     row.ReturnTo,
		ExpiresAt:    expiresAt,
		CreatedAt:    createdAt,
	}, nil
}

func mapForwardAuthConfigRow(row sqlc.AuthForwardAuthConfig) (ForwardAuthConfigRecord, error) {
	var cidrs []string
	if err := json.Unmarshal([]byte(row.TrustedProxyCidrsJson), &cidrs); err != nil {
		return ForwardAuthConfigRecord{}, fmt.Errorf("unmarshal trusted_proxy_cidrs: %w", err)
	}
	if cidrs == nil {
		cidrs = []string{}
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return ForwardAuthConfigRecord{}, fmt.Errorf("parse forward auth updated_at: %w", err)
	}
	return ForwardAuthConfigRecord{
		Enabled:           row.Enabled != 0,
		UserHeader:        row.UserHeader,
		EmailHeader:       row.EmailHeader,
		NameHeader:        row.NameHeader,
		TrustedProxyCIDRs: cidrs,
		AutoProvision:     row.AutoProvision != 0,
		DefaultRole:       row.DefaultRole,
		UpdatedAt:         updatedAt,
	}, nil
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
