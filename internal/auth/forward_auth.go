package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"homa/internal/db"
)

const (
	defaultForwardAuthUserHeader  = "Remote-User"
	defaultForwardAuthEmailHeader = "Remote-Email"
	defaultForwardAuthNameHeader  = "Remote-Name"
	forwardAuthEmailDomain        = "forward-auth.local"
)

// ForwardAuthConfig represents the public configuration for reverse-proxy forward-auth headers.
type ForwardAuthConfig struct {
	Enabled           bool       `json:"enabled" doc:"Whether trusted reverse-proxy forward-auth header authentication is enabled"`
	UserHeader        string     `json:"user_header" doc:"HTTP header supplying the authenticated username (e.g. Remote-User)"`
	EmailHeader       string     `json:"email_header" doc:"HTTP header supplying the authenticated user email (e.g. Remote-Email)"`
	NameHeader        string     `json:"name_header" doc:"Optional HTTP header supplying the display name (e.g. Remote-Name)"`
	TrustedProxyCIDRs []string   `json:"trusted_proxy_cidrs" doc:"Explicit list of IPv4/IPv6 proxy CIDRs allowed to assert forward-auth headers"`
	AutoProvision     bool       `json:"auto_provision" doc:"Automatically create Homa users when a trusted forward-auth identity is unseen"`
	DefaultRole       string     `json:"default_role" doc:"Role assigned to auto-provisioned forward-auth users (user or admin)"`
	UpdatedAt         *time.Time `json:"updated_at,omitempty" doc:"Last configuration update timestamp"`
}

// UpdateForwardAuthConfigInput defines validated input for updating forward-auth settings.
type UpdateForwardAuthConfigInput struct {
	Enabled           bool
	UserHeader        string
	EmailHeader       string
	NameHeader        string
	TrustedProxyCIDRs []string
	AutoProvision     bool
	DefaultRole       string
}

func defaultForwardAuthConfig() ForwardAuthConfig {
	return ForwardAuthConfig{
		Enabled:           false,
		UserHeader:        defaultForwardAuthUserHeader,
		EmailHeader:       defaultForwardAuthEmailHeader,
		NameHeader:        defaultForwardAuthNameHeader,
		TrustedProxyCIDRs: []string{},
		AutoProvision:     true,
		DefaultRole:       defaultProvisionedRole,
	}
}

// GetForwardAuthConfig loads the configured forward-auth settings or returns safe defaults.
func (s *Service) GetForwardAuthConfig(ctx context.Context) (ForwardAuthConfig, error) {
	if s.repo == nil {
		return defaultForwardAuthConfig(), nil
	}
	rec, err := s.repo.GetForwardAuthConfig(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return defaultForwardAuthConfig(), nil
		}
		return ForwardAuthConfig{}, err
	}
	return toForwardAuthConfig(rec), nil
}

// UpdateForwardAuthConfig validates and persists reverse-proxy forward-auth settings.
func (s *Service) UpdateForwardAuthConfig(ctx context.Context, input UpdateForwardAuthConfigInput) (ForwardAuthConfig, error) {
	userHeader, err := validateHeaderName(input.UserHeader, "user_header")
	if err != nil {
		return ForwardAuthConfig{}, err
	}
	emailHeader, err := validateHeaderName(input.EmailHeader, "email_header")
	if err != nil {
		return ForwardAuthConfig{}, err
	}
	nameHeader, err := validateHeaderName(input.NameHeader, "name_header")
	if err != nil {
		return ForwardAuthConfig{}, err
	}

	if input.Enabled && userHeader == "" && emailHeader == "" {
		return ForwardAuthConfig{}, fmt.Errorf("%w: at least one of user_header or email_header is required when forward-auth is enabled", ErrValidation)
	}
	if !input.Enabled && userHeader == "" && emailHeader == "" && nameHeader == "" {
		userHeader = defaultForwardAuthUserHeader
		emailHeader = defaultForwardAuthEmailHeader
		nameHeader = defaultForwardAuthNameHeader
	}

	cidrs, err := normalizeCIDRList(input.TrustedProxyCIDRs)
	if err != nil {
		return ForwardAuthConfig{}, err
	}
	if input.Enabled && len(cidrs) == 0 {
		return ForwardAuthConfig{}, fmt.Errorf("%w: at least one trusted_proxy_cidrs entry is required when forward-auth is enabled", ErrValidation)
	}

	role, err := normalizeDefaultRole(input.DefaultRole)
	if err != nil {
		return ForwardAuthConfig{}, err
	}

	saved, err := s.repo.UpsertForwardAuthConfig(ctx, db.ForwardAuthConfigRecord{
		Enabled:           input.Enabled,
		UserHeader:        userHeader,
		EmailHeader:       emailHeader,
		NameHeader:        nameHeader,
		TrustedProxyCIDRs: cidrs,
		AutoProvision:     input.AutoProvision,
		DefaultRole:       role,
		UpdatedAt:         s.now(),
	})
	if err != nil {
		return ForwardAuthConfig{}, err
	}
	return toForwardAuthConfig(saved), nil
}

// AuthenticateForwardAuth authenticates a request using configured forward-auth headers
// strictly when remoteIP (the TCP peer address) falls inside a configured trusted proxy CIDR.
func (s *Service) AuthenticateForwardAuth(ctx context.Context, remoteIP string, headers http.Header) (Principal, error) {
	if s.repo == nil || headers == nil {
		return Principal{}, ErrUnauthorized
	}

	rec, err := s.repo.GetForwardAuthConfig(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, err
	}
	if !rec.Enabled || len(rec.TrustedProxyCIDRs) == 0 {
		return Principal{}, ErrUnauthorized
	}

	if !isTrustedProxyIP(remoteIP, rec.TrustedProxyCIDRs) {
		return Principal{}, ErrUnauthorized
	}

	var userHeaderVal, emailHeaderVal, nameHeaderVal string
	if rec.UserHeader != "" {
		userHeaderVal = strings.TrimSpace(headers.Get(rec.UserHeader))
	}
	if rec.EmailHeader != "" {
		emailHeaderVal = strings.TrimSpace(headers.Get(rec.EmailHeader))
	}
	if rec.NameHeader != "" {
		nameHeaderVal = strings.TrimSpace(headers.Get(rec.NameHeader))
	}

	if userHeaderVal == "" && emailHeaderVal == "" {
		return Principal{}, ErrUnauthorized
	}

	email, err := resolveForwardAuthEmail(userHeaderVal, emailHeaderVal)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}

	subjectSeed := strings.ToLower(userHeaderVal)
	if subjectSeed == "" {
		subjectSeed = email
	}
	externalSubject := "forward_auth|" + subjectSeed

	displayName := nameHeaderVal
	if displayName == "" {
		displayName = userHeaderVal
	}
	if displayName == "" {
		displayName = localPartOfEmail(email)
	}

	userRec, err := s.resolveOrProvisionExternalUser(ctx, externalUserInput{
		AuthSource:      AuthMethodForwardAuth,
		ExternalSubject: externalSubject,
		Email:           email,
		DisplayName:     displayName,
		AutoProvision:   rec.AutoProvision,
		DefaultRole:     rec.DefaultRole,
	})
	if err != nil {
		if errors.Is(err, ErrAutoProvisionDisabled) || errors.Is(err, ErrUnauthorized) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, err
	}

	return Principal{
		User:       toUser(userRec),
		AuthMethod: AuthMethodForwardAuth,
		Scopes:     scopesForRole(userRec.Role),
	}, nil
}

func isTrustedProxyIP(remoteIP string, cidrs []string) bool {
	trimmed := strings.TrimSpace(remoteIP)
	if trimmed == "" {
		return false
	}
	if zoneIdx := strings.IndexByte(trimmed, '%'); zoneIdx >= 0 {
		trimmed = trimmed[:zoneIdx]
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return false
	}
	addr = addr.Unmap()

	for _, rawCIDR := range cidrs {
		prefix, parseErr := netip.ParsePrefix(rawCIDR)
		if parseErr != nil {
			continue
		}
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func resolveForwardAuthEmail(userVal, emailVal string) (string, error) {
	if emailVal != "" {
		return normalizeEmail(emailVal)
	}
	if normalized, err := normalizeEmail(userVal); err == nil {
		return normalized, nil
	}
	sanitized := sanitizeLocalPart(userVal)
	if sanitized == "" {
		return "", fmt.Errorf("%w: forward-auth identity header cannot be normalized to an email", ErrValidation)
	}
	return normalizeEmail(sanitized + "@" + forwardAuthEmailDomain)
}

func sanitizeLocalPart(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-', r == '+':
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), ".")
}

func normalizeCIDRList(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid trusted proxy CIDR %q (expected CIDR notation like 10.0.0.0/24 or 127.0.0.1/32)", ErrValidation, trimmed)
		}
		canonical := prefix.Masked().String()
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	return out, nil
}

func validateHeaderName(raw, fieldName string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 80 {
		return "", fmt.Errorf("%w: %s must be 80 characters or fewer", ErrValidation, fieldName)
	}
	for _, r := range trimmed {
		valid := (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '-' || r == '_'
		if !valid {
			return "", fmt.Errorf("%w: %s contains invalid HTTP header character %q", ErrValidation, fieldName, r)
		}
	}
	return http.CanonicalHeaderKey(trimmed), nil
}

func toForwardAuthConfig(rec db.ForwardAuthConfigRecord) ForwardAuthConfig {
	cidrs := rec.TrustedProxyCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	updatedAt := rec.UpdatedAt
	return ForwardAuthConfig{
		Enabled:           rec.Enabled,
		UserHeader:        rec.UserHeader,
		EmailHeader:       rec.EmailHeader,
		NameHeader:        rec.NameHeader,
		TrustedProxyCIDRs: cidrs,
		AutoProvision:     rec.AutoProvision,
		DefaultRole:       rec.DefaultRole,
		UpdatedAt:         &updatedAt,
	}
}
