package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/secrets"
)

const (
	// SessionCookieName is the HTTP-only cookie carrying the active browser session token.
	SessionCookieName = "homa_session"

	// OIDCStateCookieName is the short-lived HTTP-only cookie binding an OIDC login flow to the initiating browser.
	OIDCStateCookieName = "homa_oidc_state"

	// DefaultSessionTTL is the default validity window for browser sessions.
	DefaultSessionTTL = 7 * 24 * time.Hour

	minPasswordLength = 8

	// AuthMethodSession indicates authentication via an HTTP-only session cookie.
	AuthMethodSession = "session"
	// AuthMethodAPIToken indicates authentication via an Authorization Bearer API token.
	AuthMethodAPIToken = "api_token"
	// AuthMethodForwardAuth indicates authentication via trusted reverse-proxy forward-auth headers.
	AuthMethodForwardAuth = "forward_auth"

	// ScopeRead grants read-only API access.
	ScopeRead = "read"
	// ScopeWrite grants inventory and discovery write access.
	ScopeWrite = "write"
	// ScopeAutomation grants Plan & Apply automation execution access.
	ScopeAutomation = "automation"
	// ScopeAdmin grants full administrative access including token management.
	ScopeAdmin = "admin"

	apiTokenPrefix = "homa_"
)

var validScopes = map[string]struct{}{
	ScopeRead:       {},
	ScopeWrite:      {},
	ScopeAutomation: {},
	ScopeAdmin:      {},
}

var (
	// ErrBootstrapLocked indicates initial admin setup has already completed.
	ErrBootstrapLocked = errors.New("initial administrator account has already been configured")
	// ErrInvalidCredentials indicates email/password verification failed.
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrUnauthorized indicates missing, expired, or invalid authentication credentials.
	ErrUnauthorized = errors.New("authentication required")
	// ErrForbidden indicates the authenticated principal lacks the required scope.
	ErrForbidden = errors.New("insufficient permissions")
	// ErrNotFound indicates a requested auth resource does not exist.
	ErrNotFound = errors.New("resource not found")
	// ErrValidation indicates invalid caller-supplied input.
	ErrValidation = errors.New("validation failed")
	// ErrVaultUnavailable indicates HOMA_MASTER_KEY is missing or invalid when storing/reading encrypted secrets.
	ErrVaultUnavailable = errors.New("secrets vault is unavailable")
	// ErrOIDCDisabled indicates OIDC SSO login is not enabled.
	ErrOIDCDisabled = errors.New("OIDC authentication is not enabled")
	// ErrOIDCFailed indicates an OIDC discovery, token exchange, state/nonce, or JWT verification failure.
	ErrOIDCFailed = errors.New("OIDC authentication failed")
	// ErrAutoProvisionDisabled indicates an external identity does not match an existing user and auto-provisioning is off.
	ErrAutoProvisionDisabled = errors.New("automatic user provisioning is disabled")
)

// OIDCStatus exposes safe, public SSO metadata for the login screen.
type OIDCStatus struct {
	Enabled     bool   `json:"enabled" doc:"True when OIDC SSO login is enabled"`
	DisplayName string `json:"display_name" doc:"Button label shown on the login screen"`
	LoginURL    string `json:"login_url,omitempty" doc:"Relative URL to initiate OIDC authorization-code login"`
}

// OIDCConfig represents operator-facing OpenID Connect settings (client secret is write-only).
type OIDCConfig struct {
	Enabled                bool       `json:"enabled" doc:"Whether OIDC authorization-code SSO is enabled"`
	DisplayName            string     `json:"display_name" doc:"Display label shown on the login screen (e.g. Pocket ID, Authentik, SSO)"`
	IssuerURL              string     `json:"issuer_url" doc:"OIDC provider issuer URL (base for /.well-known/openid-configuration)"`
	ClientID               string     `json:"client_id" doc:"OAuth2/OIDC client identifier"`
	ClientSecretConfigured bool       `json:"client_secret_configured" doc:"True when an encrypted OIDC client secret is stored"`
	ClientSecretUpdatedAt  *time.Time `json:"client_secret_updated_at,omitempty" doc:"Timestamp when the client secret was last updated"`
	Scopes                 string     `json:"scopes" doc:"Space-separated OIDC scopes requested during login"`
	AutoProvision          bool       `json:"auto_provision" doc:"Automatically create Homa users on first OIDC login"`
	DefaultRole            string     `json:"default_role" doc:"Role assigned to newly auto-provisioned OIDC users (user or admin)"`
	UpdatedAt              *time.Time `json:"updated_at,omitempty" doc:"Last configuration update timestamp"`
}

// Settings aggregates vault readiness, OIDC settings, and Forward-Auth settings for the Settings UI.
type Settings struct {
	VaultConfigured bool              `json:"vault_configured" doc:"True when HOMA_MASTER_KEY is configured for encrypting OIDC client secrets"`
	VaultError      string            `json:"vault_error,omitempty" doc:"Actionable vault configuration error when vault_configured is false"`
	OIDC            OIDCConfig        `json:"oidc" doc:"OpenID Connect SSO provider configuration"`
	ForwardAuth     ForwardAuthConfig `json:"forward_auth" doc:"Reverse-proxy forward-auth header configuration"`
}

// User represents the public profile of a Homa user account.
type User struct {
	ID          string    `json:"id" doc:"Unique user identifier"`
	Email       string    `json:"email" doc:"Normalized user email address"`
	DisplayName string    `json:"display_name" doc:"Display name shown in the UI"`
	Role        string    `json:"role" doc:"User role (admin or user)"`
	AuthSource  string    `json:"auth_source" doc:"Authentication provider (local, oidc, forward_auth)"`
	CreatedAt   time.Time `json:"created_at" doc:"UTC creation timestamp"`
}

// Status reports whether Homa has been initialized, whether the caller is authenticated, and public SSO status.
type Status struct {
	Initialized   bool        `json:"initialized" doc:"True once the initial administrator account exists"`
	Authenticated bool        `json:"authenticated" doc:"True when the request carries a valid session cookie or trusted forward-auth identity"`
	AuthMethod    string      `json:"auth_method,omitempty" doc:"Authentication mechanism when authenticated (session or forward_auth)"`
	User          *User       `json:"user,omitempty" doc:"Currently authenticated user, if signed in"`
	OIDC          *OIDCStatus `json:"oidc,omitempty" doc:"Public OIDC SSO sign-in metadata"`
}

// Principal represents the verified identity attached to an authenticated request.
type Principal struct {
	User       User     `json:"user" doc:"Authenticated user profile"`
	AuthMethod string   `json:"auth_method" doc:"Authentication mechanism (session, api_token, or forward_auth)"`
	Scopes     []string `json:"scopes" doc:"Effective permission scopes for this request"`
	SessionID  string   `json:"-"`
	TokenID    string   `json:"-"`
}

// HasScope returns true if the principal holds the requested scope (or admin).
func (p Principal) HasScope(required string) bool {
	if required == "" {
		return true
	}
	for _, s := range p.Scopes {
		if s == ScopeAdmin || s == required {
			return true
		}
	}
	return false
}

// SessionResult bundles an authenticated user with a freshly issued session cookie token.
type SessionResult struct {
	User         User
	SessionToken string
	ExpiresAt    time.Time
}

// BootstrapInput defines fields required to initialize the first administrator account.
type BootstrapInput struct {
	Email       string
	DisplayName string
	Password    string
	IPAddress   string
	UserAgent   string
}

// LoginInput defines credentials for local email/password sign-in.
type LoginInput struct {
	Email     string
	Password  string
	IPAddress string
	UserAgent string
}

// APIToken represents public metadata for a scoped API bearer token (never the raw secret).
type APIToken struct {
	ID          string     `json:"id" doc:"Unique API token identifier"`
	Name        string     `json:"name" doc:"Operator-chosen token label"`
	TokenPrefix string     `json:"token_prefix" doc:"Non-secret identifying prefix"`
	Scopes      []string   `json:"scopes" doc:"Granted permission scopes"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty" doc:"Most recent UTC timestamp when this token authenticated a request"`
	LastUsedIP  string     `json:"last_used_ip,omitempty" doc:"Most recent client IP that used this token"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty" doc:"Optional UTC expiration timestamp"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty" doc:"UTC timestamp when this token was revoked"`
	CreatedAt   time.Time  `json:"created_at" doc:"UTC creation timestamp"`
}

// CreatedAPIToken pairs persisted token metadata with the one-time raw bearer secret.
type CreatedAPIToken struct {
	Token  APIToken `json:"token" doc:"Created API token metadata"`
	Secret string   `json:"secret" doc:"One-time raw bearer secret; shown only at creation"`
}

// CreateAPITokenInput defines parameters for minting a new API bearer token.
type CreateAPITokenInput struct {
	Name   string
	Scopes []string
}

// Option configures optional dependencies on auth.Service.
type Option func(*Service)

// WithVault injects the AES-256-GCM secrets vault used to encrypt OIDC client secrets.
func WithVault(vault *secrets.Vault) Option {
	return func(s *Service) {
		s.vault = vault
	}
}

// Service coordinates local authentication, first-run bootstrap, sessions, API tokens, OIDC SSO, and Forward-Auth.
type Service struct {
	repo       db.AuthRepository
	vault      *secrets.Vault
	httpClient *http.Client
	sessionTTL time.Duration
	now        func() time.Time
}

// NewService creates an auth Service backed by repo.
func NewService(repo db.AuthRepository, opts ...Option) *Service {
	s := &Service{
		repo:       repo,
		vault:      secrets.NewVault(""),
		httpClient: &http.Client{Timeout: 10 * time.Second},
		sessionTTL: DefaultSessionTTL,
		now:        func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Status checks initialization state and optionally resolves the current session or trusted forward-auth principal.
func (s *Service) Status(ctx context.Context, sessionToken string, remoteIP string, headers http.Header) (Status, error) {
	initialized, err := s.repo.IsInitialized(ctx)
	if err != nil {
		return Status{}, err
	}

	oidcStatus := s.publicOIDCStatus(ctx)
	if !initialized {
		return Status{Initialized: false, Authenticated: false, OIDC: oidcStatus}, nil
	}

	if sessionToken != "" {
		principal, authErr := s.AuthenticateSession(ctx, sessionToken)
		if authErr == nil {
			user := principal.User
			return Status{
				Initialized:   true,
				Authenticated: true,
				AuthMethod:    principal.AuthMethod,
				User:          &user,
				OIDC:          oidcStatus,
			}, nil
		}
		if !errors.Is(authErr, ErrUnauthorized) {
			return Status{}, authErr
		}
	}

	if principal, fwErr := s.AuthenticateForwardAuth(ctx, remoteIP, headers); fwErr == nil {
		user := principal.User
		return Status{
			Initialized:   true,
			Authenticated: true,
			AuthMethod:    principal.AuthMethod,
			User:          &user,
			OIDC:          oidcStatus,
		}, nil
	} else if !errors.Is(fwErr, ErrUnauthorized) {
		return Status{}, fwErr
	}

	return Status{Initialized: true, Authenticated: false, OIDC: oidcStatus}, nil
}

// GetSettings returns the full OIDC and Forward-Auth settings for administrators.
func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	oidcCfg, err := s.GetOIDCConfig(ctx)
	if err != nil {
		return Settings{}, err
	}
	forwardCfg, err := s.GetForwardAuthConfig(ctx)
	if err != nil {
		return Settings{}, err
	}
	vaultConfigured := s.vault != nil && s.vault.Configured()
	vaultErr := ""
	if !vaultConfigured && s.vault != nil && s.vault.Err() != nil {
		vaultErr = s.vault.Err().Error()
	}
	return Settings{
		VaultConfigured: vaultConfigured,
		VaultError:      vaultErr,
		OIDC:            oidcCfg,
		ForwardAuth:     forwardCfg,
	}, nil
}

// GetOIDCConfig loads persisted OIDC provider settings or safe defaults.
func (s *Service) GetOIDCConfig(ctx context.Context) (OIDCConfig, error) {
	if s.repo == nil {
		return defaultOIDCConfig(), nil
	}
	rec, err := s.repo.GetOIDCConfig(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return defaultOIDCConfig(), nil
		}
		return OIDCConfig{}, err
	}
	return toOIDCConfig(rec), nil
}

func defaultOIDCConfig() OIDCConfig {
	return OIDCConfig{
		Enabled:       false,
		DisplayName:   "SSO",
		Scopes:        "openid profile email",
		AutoProvision: true,
		DefaultRole:   defaultProvisionedRole,
	}
}

func toOIDCConfig(rec db.OIDCConfigRecord) OIDCConfig {
	updatedAt := rec.UpdatedAt
	displayName := rec.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = "SSO"
	}
	return OIDCConfig{
		Enabled:                rec.Enabled,
		DisplayName:            displayName,
		IssuerURL:              rec.IssuerURL,
		ClientID:               rec.ClientID,
		ClientSecretConfigured: rec.ClientSecretCiphertext != "",
		ClientSecretUpdatedAt:  rec.ClientSecretUpdatedAt,
		Scopes:                 rec.Scopes,
		AutoProvision:          rec.AutoProvision,
		DefaultRole:            rec.DefaultRole,
		UpdatedAt:              &updatedAt,
	}
}

func (s *Service) publicOIDCStatus(ctx context.Context) *OIDCStatus {
	cfg, err := s.GetOIDCConfig(ctx)
	if err != nil || !cfg.Enabled {
		return &OIDCStatus{
			Enabled:     false,
			DisplayName: "SSO",
		}
	}
	return &OIDCStatus{
		Enabled:     true,
		DisplayName: cfg.DisplayName,
		LoginURL:    "/api/v1/auth/oidc/login",
	}
}

// Bootstrap creates the initial administrator account and establishes a session.
// Once an administrator exists, subsequent calls fail with ErrBootstrapLocked.
func (s *Service) Bootstrap(ctx context.Context, input BootstrapInput) (SessionResult, error) {
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return SessionResult{}, err
	}

	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		return SessionResult{}, fmt.Errorf("%w: display name is required", ErrValidation)
	}
	if len(input.Password) < minPasswordLength {
		return SessionResult{}, fmt.Errorf("%w: password must be at least %d characters", ErrValidation, minPasswordLength)
	}

	// Fast check before spending CPU on Argon2id when already initialized.
	initialized, err := s.repo.IsInitialized(ctx)
	if err != nil {
		return SessionResult{}, err
	}
	if initialized {
		return SessionResult{}, ErrBootstrapLocked
	}

	passwordHash, err := HashPassword(input.Password)
	if err != nil {
		return SessionResult{}, err
	}

	now := s.now()
	created, err := s.repo.BootstrapAdmin(ctx, db.UserRecord{
		ID:           uuid.NewString(),
		Email:        email,
		DisplayName:  displayName,
		PasswordHash: passwordHash,
		Role:         "admin",
		AuthSource:   "local",
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		if errors.Is(err, db.ErrBootstrapLocked) {
			return SessionResult{}, ErrBootstrapLocked
		}
		return SessionResult{}, err
	}

	return s.createSessionForUser(ctx, created, input.IPAddress, input.UserAgent)
}

// Login verifies email and password against the stored Argon2id hash and issues a new session.
func (s *Service) Login(ctx context.Context, input LoginInput) (SessionResult, error) {
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return SessionResult{}, ErrInvalidCredentials
	}
	if input.Password == "" {
		return SessionResult{}, ErrInvalidCredentials
	}

	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return SessionResult{}, ErrInvalidCredentials
		}
		return SessionResult{}, err
	}
	if user.PasswordHash == "" {
		return SessionResult{}, ErrInvalidCredentials
	}

	ok, err := VerifyPassword(input.Password, user.PasswordHash)
	if err != nil || !ok {
		return SessionResult{}, ErrInvalidCredentials
	}

	return s.createSessionForUser(ctx, user, input.IPAddress, input.UserAgent)
}

// Logout invalidates the session corresponding to rawSessionToken if present.
func (s *Service) Logout(ctx context.Context, rawSessionToken string) error {
	if strings.TrimSpace(rawSessionToken) == "" {
		return nil
	}
	return s.repo.DeleteSessionByTokenHash(ctx, HashToken(rawSessionToken))
}

// AuthenticateSession validates a raw session cookie token and returns the active Principal.
func (s *Service) AuthenticateSession(ctx context.Context, rawToken string) (Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Principal{}, ErrUnauthorized
	}

	tokenHash := HashToken(rawToken)
	row, err := s.repo.GetSessionWithUserByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, err
	}

	now := s.now()
	if !row.Session.ExpiresAt.After(now) {
		_ = s.repo.DeleteSessionByID(ctx, row.Session.ID)
		return Principal{}, ErrUnauthorized
	}

	_ = s.repo.TouchSession(ctx, row.Session.ID, now)

	return Principal{
		User:       toUser(row.User),
		AuthMethod: AuthMethodSession,
		Scopes:     scopesForRole(row.User.Role),
		SessionID:  row.Session.ID,
	}, nil
}

func scopesForRole(role string) []string {
	if role == "admin" {
		return []string{ScopeRead, ScopeWrite, ScopeAutomation, ScopeAdmin}
	}
	return []string{ScopeRead, ScopeWrite, ScopeAutomation}
}

// CreateAPIToken mints a new named, scoped API bearer token, stores only its SHA-256 hash,
// and returns the raw secret exactly once.
func (s *Service) CreateAPIToken(ctx context.Context, userID string, input CreateAPITokenInput) (CreatedAPIToken, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return CreatedAPIToken{}, fmt.Errorf("%w: token name is required", ErrValidation)
	}

	scopes, err := normalizeScopes(input.Scopes)
	if err != nil {
		return CreatedAPIToken{}, err
	}

	now := s.now()
	rawRandom, _, err := GenerateRandomToken(32)
	if err != nil {
		return CreatedAPIToken{}, err
	}
	rawSecret := apiTokenPrefix + rawRandom
	tokenPrefix := rawSecret
	if len(tokenPrefix) > 13 {
		tokenPrefix = tokenPrefix[:13]
	}

	rec, err := s.repo.CreateAPIToken(ctx, db.APITokenRecord{
		ID:          uuid.NewString(),
		UserID:      userID,
		Name:        name,
		TokenPrefix: tokenPrefix,
		TokenHash:   HashToken(rawSecret),
		Scopes:      scopes,
		CreatedAt:   now,
	})
	if err != nil {
		return CreatedAPIToken{}, err
	}

	return CreatedAPIToken{
		Token:  toAPIToken(rec),
		Secret: rawSecret,
	}, nil
}

// ListAPITokens lists all API tokens belonging to userID without exposing secrets or hashes.
func (s *Service) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	records, err := s.repo.ListAPITokensByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	tokens := make([]APIToken, 0, len(records))
	for _, rec := range records {
		tokens = append(tokens, toAPIToken(rec))
	}
	return tokens, nil
}

// RevokeAPIToken permanently revokes a user's API token.
func (s *Service) RevokeAPIToken(ctx context.Context, userID, tokenID string) error {
	if strings.TrimSpace(tokenID) == "" {
		return fmt.Errorf("%w: token id is required", ErrValidation)
	}
	if _, err := s.repo.GetAPITokenByIDForUser(ctx, tokenID, userID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	_, err := s.repo.RevokeAPIToken(ctx, tokenID, userID, s.now())
	return err
}

// AuthenticateBearerToken validates a raw API bearer token, checks revocation/expiration,
// records last-used metadata, and returns the resulting Principal.
func (s *Service) AuthenticateBearerToken(ctx context.Context, rawSecret, remoteIP string) (Principal, error) {
	if strings.TrimSpace(rawSecret) == "" {
		return Principal{}, ErrUnauthorized
	}

	row, err := s.repo.GetAPITokenWithUserByHash(ctx, HashToken(rawSecret))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, err
	}

	now := s.now()
	if row.Token.RevokedAt != nil {
		return Principal{}, ErrUnauthorized
	}
	if row.Token.ExpiresAt != nil && !row.Token.ExpiresAt.After(now) {
		return Principal{}, ErrUnauthorized
	}

	if err := s.repo.TouchAPITokenUsage(ctx, row.Token.ID, now, remoteIP); err != nil {
		return Principal{}, err
	}

	return Principal{
		User:       toUser(row.User),
		AuthMethod: AuthMethodAPIToken,
		Scopes:     row.Token.Scopes,
		TokenID:    row.Token.ID,
	}, nil
}

func (s *Service) createSessionForUser(ctx context.Context, user db.UserRecord, ipAddress, userAgent string) (SessionResult, error) {
	rawToken, tokenHash, err := GenerateRandomToken(32)
	if err != nil {
		return SessionResult{}, err
	}

	now := s.now()
	expiresAt := now.Add(s.sessionTTL)
	if _, err := s.repo.CreateSession(ctx, db.SessionRecord{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		TokenHash:  tokenHash,
		IPAddress:  ipAddress,
		UserAgent:  userAgent,
		ExpiresAt:  expiresAt,
		LastSeenAt: now,
		CreatedAt:  now,
	}); err != nil {
		return SessionResult{}, err
	}

	return SessionResult{
		User:         toUser(user),
		SessionToken: rawToken,
		ExpiresAt:    expiresAt,
	}, nil
}

func normalizeEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return "", fmt.Errorf("%w: email is required", ErrValidation)
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || parsed.Address != trimmed {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}
	return trimmed, nil
}

func toUser(rec db.UserRecord) User {
	return User{
		ID:          rec.ID,
		Email:       rec.Email,
		DisplayName: rec.DisplayName,
		Role:        rec.Role,
		AuthSource:  rec.AuthSource,
		CreatedAt:   rec.CreatedAt,
	}
}

func toAPIToken(rec db.APITokenRecord) APIToken {
	return APIToken{
		ID:          rec.ID,
		Name:        rec.Name,
		TokenPrefix: rec.TokenPrefix,
		Scopes:      rec.Scopes,
		LastUsedAt:  rec.LastUsedAt,
		LastUsedIP:  rec.LastUsedIP,
		ExpiresAt:   rec.ExpiresAt,
		RevokedAt:   rec.RevokedAt,
		CreatedAt:   rec.CreatedAt,
	}
}

func normalizeScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: at least one scope is required", ErrValidation)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		normalized := strings.TrimSpace(strings.ToLower(s))
		if _, ok := validScopes[normalized]; !ok {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrValidation, s)
		}
		if _, dup := seen[normalized]; dup {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	return out, nil
}
