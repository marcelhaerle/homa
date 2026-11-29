package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"homa/internal/db"
)

const (
	oidcSecretAAD          = "auth:oidc:client_secret"
	oidcStateTTL           = 10 * time.Minute
	oidcClockSkewTolerance = 30 * time.Second
	maxOIDCResponseBytes   = 1 << 20 // 1 MiB
	defaultOIDCScopes      = "openid profile email"
)

type jwsAlgSpec struct {
	kty     string
	hash    crypto.Hash
	pss     bool
	curve   elliptic.Curve
	crvName string
	keySize int
}

var supportedJWSAlgs = map[string]jwsAlgSpec{
	"RS256": {kty: "RSA", hash: crypto.SHA256},
	"RS384": {kty: "RSA", hash: crypto.SHA384},
	"RS512": {kty: "RSA", hash: crypto.SHA512},
	"PS256": {kty: "RSA", hash: crypto.SHA256, pss: true},
	"PS384": {kty: "RSA", hash: crypto.SHA384, pss: true},
	"PS512": {kty: "RSA", hash: crypto.SHA512, pss: true},
	"ES256": {kty: "EC", hash: crypto.SHA256, curve: elliptic.P256(), crvName: "P-256", keySize: 32},
	"ES384": {kty: "EC", hash: crypto.SHA384, curve: elliptic.P384(), crvName: "P-384", keySize: 48},
	"ES512": {kty: "EC", hash: crypto.SHA512, curve: elliptic.P521(), crvName: "P-521", keySize: 66},
	"EdDSA": {kty: "OKP", crvName: "Ed25519"},
}

// UpdateOIDCConfigInput defines operator input for updating OIDC provider settings.
type UpdateOIDCConfigInput struct {
	Enabled           bool
	DisplayName       string
	IssuerURL         string
	ClientID          string
	ClientSecret      string
	ClearClientSecret bool
	Scopes            string
	AutoProvision     bool
	DefaultRole       string
}

// OIDCLoginStart holds the authorization redirect URL and CSRF binding state token.
type OIDCLoginStart struct {
	AuthorizationURL string
	State            string
	ExpiresAt        time.Time
}

// CompleteOIDCLoginInput captures parameters from the OIDC callback request.
type CompleteOIDCLoginInput struct {
	Code        string
	State       string
	StateCookie string
	IPAddress   string
	UserAgent   string
}

// OIDCLoginResult bundles the issued Homa session and safe post-login redirect path.
type OIDCLoginResult struct {
	Session  SessionResult
	ReturnTo string
}

type oidcDiscoveryDocument struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	JWKSURI                           string   `json:"jwks_uri"`
	UserInfoEndpoint                  string   `json:"userinfo_endpoint"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

type oidcTokenExchangeInput struct {
	TokenEndpoint string
	ClientID      string
	ClientSecret  string
	Code          string
	RedirectURI   string
	CodeVerifier  string
	UseBasicAuth  bool
}

type oidcTokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	IDToken          string `json:"id_token"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

type oidcJWKS struct {
	Keys []oidcJWK `json:"keys"`
}

type oidcJWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type oidcIDTokenClaims struct {
	Iss               string          `json:"iss"`
	Sub               string          `json:"sub"`
	Aud               json.RawMessage `json:"aud"`
	Exp               int64           `json:"exp"`
	Iat               int64           `json:"iat"`
	Nbf               int64           `json:"nbf"`
	Nonce             string          `json:"nonce"`
	Azp               string          `json:"azp"`
	Email             string          `json:"email"`
	EmailVerified     *bool           `json:"email_verified"`
	Name              string          `json:"name"`
	PreferredUsername string          `json:"preferred_username"`
	GivenName         string          `json:"given_name"`
	FamilyName        string          `json:"family_name"`
}

type oidcUserInfoClaims struct {
	Sub               string `json:"sub"`
	Email             string `json:"email"`
	EmailVerified     *bool  `json:"email_verified"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
}

// UpdateOIDCConfig validates and persists OIDC provider configuration, encrypting client_secret via Vault.
func (s *Service) UpdateOIDCConfig(ctx context.Context, input UpdateOIDCConfigInput) (OIDCConfig, error) {
	existing, err := s.repo.GetOIDCConfig(ctx)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return OIDCConfig{}, err
	}

	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = "SSO"
	}
	if len(displayName) > 80 {
		return OIDCConfig{}, fmt.Errorf("%w: display_name must be 80 characters or fewer", ErrValidation)
	}

	issuerURL := strings.TrimSpace(input.IssuerURL)
	if issuerURL != "" {
		normalizedIssuer, urlErr := validateHTTPURL(issuerURL, "issuer_url")
		if urlErr != nil {
			return OIDCConfig{}, urlErr
		}
		issuerURL = normalizedIssuer
	} else if input.Enabled {
		return OIDCConfig{}, fmt.Errorf("%w: issuer_url is required when OIDC is enabled", ErrValidation)
	}

	clientID := strings.TrimSpace(input.ClientID)
	if input.Enabled && clientID == "" {
		return OIDCConfig{}, fmt.Errorf("%w: client_id is required when OIDC is enabled", ErrValidation)
	}
	if len(clientID) > 256 {
		return OIDCConfig{}, fmt.Errorf("%w: client_id must be 256 characters or fewer", ErrValidation)
	}

	scopes, err := normalizeOIDCScopes(input.Scopes)
	if err != nil {
		return OIDCConfig{}, err
	}

	role, err := normalizeDefaultRole(input.DefaultRole)
	if err != nil {
		return OIDCConfig{}, err
	}

	now := s.now()
	ciphertext := existing.ClientSecretCiphertext
	secretUpdatedAt := existing.ClientSecretUpdatedAt

	switch {
	case input.ClearClientSecret:
		ciphertext = ""
		secretUpdatedAt = nil
	case input.ClientSecret != "":
		if s.vault == nil || !s.vault.Configured() {
			if s.vault != nil && s.vault.Err() != nil {
				return OIDCConfig{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, s.vault.Err())
			}
			return OIDCConfig{}, ErrVaultUnavailable
		}
		sealed, encErr := s.vault.Encrypt(input.ClientSecret, oidcSecretAAD)
		if encErr != nil {
			return OIDCConfig{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, encErr)
		}
		ciphertext = sealed
		t := now
		secretUpdatedAt = &t
	}

	saved, err := s.repo.UpsertOIDCConfig(ctx, db.OIDCConfigRecord{
		Enabled:                input.Enabled,
		DisplayName:            displayName,
		IssuerURL:              issuerURL,
		ClientID:               clientID,
		ClientSecretCiphertext: ciphertext,
		ClientSecretUpdatedAt:  secretUpdatedAt,
		Scopes:                 scopes,
		AutoProvision:          input.AutoProvision,
		DefaultRole:            role,
		UpdatedAt:              now,
	})
	if err != nil {
		return OIDCConfig{}, err
	}
	return toOIDCConfig(saved), nil
}

// StartOIDCLogin discovers the configured OIDC provider, persists single-use state/nonce/PKCE,
// and returns the authorization-code redirect URL.
func (s *Service) StartOIDCLogin(ctx context.Context, redirectURI, returnTo string) (OIDCLoginStart, error) {
	initialized, err := s.repo.IsInitialized(ctx)
	if err != nil {
		return OIDCLoginStart{}, err
	}
	if !initialized {
		return OIDCLoginStart{}, ErrOIDCDisabled
	}

	cfg, err := s.repo.GetOIDCConfig(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return OIDCLoginStart{}, ErrOIDCDisabled
		}
		return OIDCLoginStart{}, err
	}
	if !cfg.Enabled || cfg.IssuerURL == "" || cfg.ClientID == "" {
		return OIDCLoginStart{}, ErrOIDCDisabled
	}

	discovery, err := s.fetchOIDCDiscovery(ctx, cfg.IssuerURL)
	if err != nil {
		return OIDCLoginStart{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
	}

	state, stateHash, err := GenerateRandomToken(32)
	if err != nil {
		return OIDCLoginStart{}, err
	}
	nonce, _, err := GenerateRandomToken(24)
	if err != nil {
		return OIDCLoginStart{}, err
	}
	codeVerifier, _, err := GenerateRandomToken(32)
	if err != nil {
		return OIDCLoginStart{}, err
	}

	now := s.now()
	expiresAt := now.Add(oidcStateTTL)
	_ = s.repo.DeleteExpiredOIDCStates(ctx, now)

	safeReturnTo := sanitizeReturnTo(returnTo)
	if err := s.repo.CreateOIDCState(ctx, db.OIDCStateRecord{
		StateHash:    stateHash,
		Nonce:        nonce,
		CodeVerifier: codeVerifier,
		RedirectURI:  redirectURI,
		ReturnTo:     safeReturnTo,
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
	}); err != nil {
		return OIDCLoginStart{}, err
	}

	challengeSum := sha256.Sum256([]byte(codeVerifier))
	codeChallenge := base64.RawURLEncoding.EncodeToString(challengeSum[:])

	authURL, err := url.Parse(discovery.AuthorizationEndpoint)
	if err != nil {
		return OIDCLoginStart{}, fmt.Errorf("%w: invalid authorization_endpoint", ErrOIDCFailed)
	}
	query := authURL.Query()
	query.Set("response_type", "code")
	query.Set("client_id", cfg.ClientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("scope", cfg.Scopes)
	query.Set("state", state)
	query.Set("nonce", nonce)
	query.Set("code_challenge", codeChallenge)
	query.Set("code_challenge_method", "S256")
	authURL.RawQuery = query.Encode()

	return OIDCLoginStart{
		AuthorizationURL: authURL.String(),
		State:            state,
		ExpiresAt:        expiresAt,
	}, nil
}

// CompleteOIDCLogin validates state/nonce, exchanges the authorization code, verifies the ID token
// signature against the provider JWKS, maps or provisions the Homa user, and issues a normal session.
func (s *Service) CompleteOIDCLogin(ctx context.Context, input CompleteOIDCLoginInput) (OIDCLoginResult, error) {
	if strings.TrimSpace(input.Code) == "" || strings.TrimSpace(input.State) == "" {
		return OIDCLoginResult{}, fmt.Errorf("%w: missing code or state parameter", ErrOIDCFailed)
	}
	if strings.TrimSpace(input.StateCookie) == "" ||
		subtle.ConstantTimeCompare([]byte(input.State), []byte(input.StateCookie)) != 1 {
		return OIDCLoginResult{}, fmt.Errorf("%w: state validation failed", ErrOIDCFailed)
	}

	stateRec, err := s.repo.ConsumeOIDCState(ctx, HashToken(input.State))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return OIDCLoginResult{}, fmt.Errorf("%w: invalid or already used login state", ErrOIDCFailed)
		}
		return OIDCLoginResult{}, err
	}
	if !stateRec.ExpiresAt.After(s.now()) {
		return OIDCLoginResult{}, fmt.Errorf("%w: login state has expired", ErrOIDCFailed)
	}

	cfg, err := s.repo.GetOIDCConfig(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return OIDCLoginResult{}, ErrOIDCDisabled
		}
		return OIDCLoginResult{}, err
	}
	if !cfg.Enabled {
		return OIDCLoginResult{}, ErrOIDCDisabled
	}

	clientSecret := ""
	if cfg.ClientSecretCiphertext != "" {
		if s.vault == nil || !s.vault.Configured() {
			return OIDCLoginResult{}, fmt.Errorf("%w: cannot decrypt OIDC client secret", ErrVaultUnavailable)
		}
		decrypted, decErr := s.vault.Decrypt(cfg.ClientSecretCiphertext, oidcSecretAAD)
		if decErr != nil {
			return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, decErr)
		}
		clientSecret = decrypted
	}

	discovery, err := s.fetchOIDCDiscovery(ctx, cfg.IssuerURL)
	if err != nil {
		return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
	}

	tokenResp, err := s.exchangeOIDCCode(ctx, oidcTokenExchangeInput{
		TokenEndpoint: discovery.TokenEndpoint,
		ClientID:      cfg.ClientID,
		ClientSecret:  clientSecret,
		Code:          input.Code,
		RedirectURI:   stateRec.RedirectURI,
		CodeVerifier:  stateRec.CodeVerifier,
		UseBasicAuth:  prefersBasicClientAuth(discovery.TokenEndpointAuthMethodsSupported),
	})
	if err != nil {
		return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
	}
	if tokenResp.IDToken == "" {
		return OIDCLoginResult{}, fmt.Errorf("%w: token response missing id_token", ErrOIDCFailed)
	}

	jwks, err := s.fetchOIDCJWKS(ctx, discovery.JWKSURI)
	if err != nil {
		return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
	}

	claims, err := verifyOIDCIDToken(tokenResp.IDToken, jwks, discovery.Issuer, cfg.ClientID, stateRec.Nonce, s.now())
	if err != nil {
		return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
	}

	rawEmail := strings.TrimSpace(claims.Email)
	emailVerified := claims.EmailVerified
	displayName := resolveOIDCDisplayName(claims)
	if rawEmail == "" && discovery.UserInfoEndpoint != "" && tokenResp.AccessToken != "" {
		if userInfo, uiErr := s.fetchOIDCUserInfo(ctx, discovery.UserInfoEndpoint, tokenResp.AccessToken); uiErr == nil {
			if userInfo.Sub == "" || userInfo.Sub == claims.Sub {
				if rawEmail == "" {
					rawEmail = strings.TrimSpace(userInfo.Email)
					emailVerified = userInfo.EmailVerified
				}
				if displayName == "" {
					displayName = strings.TrimSpace(userInfo.Name)
					if displayName == "" {
						displayName = strings.TrimSpace(userInfo.PreferredUsername)
					}
				}
			}
		}
	}

	if rawEmail == "" {
		return OIDCLoginResult{}, fmt.Errorf("%w: OIDC provider did not return an email claim", ErrOIDCFailed)
	}
	if emailVerified != nil && !*emailVerified {
		return OIDCLoginResult{}, fmt.Errorf("%w: OIDC email address is not verified", ErrOIDCFailed)
	}
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return OIDCLoginResult{}, fmt.Errorf("%w: OIDC email claim is invalid", ErrOIDCFailed)
	}
	if displayName == "" {
		displayName = localPartOfEmail(email)
	}

	externalSubject := discovery.Issuer + "|" + claims.Sub
	userRec, err := s.resolveOrProvisionExternalUser(ctx, externalUserInput{
		AuthSource:      "oidc",
		ExternalSubject: externalSubject,
		Email:           email,
		DisplayName:     displayName,
		AutoProvision:   cfg.AutoProvision,
		DefaultRole:     cfg.DefaultRole,
	})
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return OIDCLoginResult{}, fmt.Errorf("%w: %w", ErrOIDCFailed, err)
		}
		return OIDCLoginResult{}, err
	}

	session, err := s.createSessionForUser(ctx, userRec, input.IPAddress, input.UserAgent)
	if err != nil {
		return OIDCLoginResult{}, err
	}

	return OIDCLoginResult{
		Session:  session,
		ReturnTo: sanitizeReturnTo(stateRec.ReturnTo),
	}, nil
}

func prefersBasicClientAuth(methods []string) bool {
	if len(methods) == 0 {
		return false
	}
	return slices.Contains(methods, "client_secret_basic") && !slices.Contains(methods, "client_secret_post")
}

func (s *Service) getOIDCJSON(ctx context.Context, endpoint, bearerToken, label string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build %s request: %w", label, err)
	}
	req.Header.Set("Accept", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", label, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d", label, resp.StatusCode)
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxOIDCResponseBytes)).Decode(dst); err != nil {
		return fmt.Errorf("decode %s: %w", label, err)
	}
	return nil
}

func (s *Service) fetchOIDCDiscovery(ctx context.Context, issuerURL string) (oidcDiscoveryDocument, error) {
	discoveryURL := strings.TrimRight(issuerURL, "/") + "/.well-known/openid-configuration"
	var doc oidcDiscoveryDocument
	if err := s.getOIDCJSON(ctx, discoveryURL, "", "oidc discovery document", &doc); err != nil {
		return oidcDiscoveryDocument{}, err
	}
	if doc.Issuer == "" || doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return oidcDiscoveryDocument{}, errors.New("oidc discovery document missing required endpoints")
	}
	if strings.TrimRight(doc.Issuer, "/") != strings.TrimRight(issuerURL, "/") {
		return oidcDiscoveryDocument{}, fmt.Errorf("oidc discovery issuer %q does not match configured issuer %q", doc.Issuer, issuerURL)
	}
	return doc, nil
}

func (s *Service) exchangeOIDCCode(ctx context.Context, in oidcTokenExchangeInput) (oidcTokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", in.Code)
	form.Set("redirect_uri", in.RedirectURI)
	if !in.UseBasicAuth || in.ClientSecret == "" {
		form.Set("client_id", in.ClientID)
		if in.ClientSecret != "" {
			form.Set("client_secret", in.ClientSecret)
		}
	}
	if in.CodeVerifier != "" {
		form.Set("code_verifier", in.CodeVerifier)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, in.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if in.UseBasicAuth && in.ClientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(in.ClientID), url.QueryEscape(in.ClientSecret))
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("exchange authorization code: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCResponseBytes))
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("read token response: %w", err)
	}

	var tok oidcTokenResponse
	_ = json.Unmarshal(bodyBytes, &tok)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if tok.Error != "" {
			return oidcTokenResponse{}, fmt.Errorf("token endpoint error %q: %s", tok.Error, tok.ErrorDescription)
		}
		return oidcTokenResponse{}, fmt.Errorf("token endpoint returned HTTP %d", resp.StatusCode)
	}
	return tok, nil
}

func (s *Service) fetchOIDCJWKS(ctx context.Context, jwksURI string) (oidcJWKS, error) {
	var jwks oidcJWKS
	if err := s.getOIDCJSON(ctx, jwksURI, "", "jwks", &jwks); err != nil {
		return oidcJWKS{}, err
	}
	if len(jwks.Keys) == 0 {
		return oidcJWKS{}, errors.New("jwks contains no signing keys")
	}
	return jwks, nil
}

func (s *Service) fetchOIDCUserInfo(ctx context.Context, endpoint, accessToken string) (oidcUserInfoClaims, error) {
	var info oidcUserInfoClaims
	if err := s.getOIDCJSON(ctx, endpoint, accessToken, "userinfo", &info); err != nil {
		return oidcUserInfoClaims{}, err
	}
	return info, nil
}

func verifyOIDCIDToken(
	rawToken string,
	jwks oidcJWKS,
	expectedIssuer string,
	expectedClientID string,
	expectedNonce string,
	now time.Time,
) (oidcIDTokenClaims, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return oidcIDTokenClaims{}, errors.New("malformed id_token format")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return oidcIDTokenClaims{}, errors.New("invalid id_token header encoding")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return oidcIDTokenClaims{}, errors.New("invalid id_token payload encoding")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return oidcIDTokenClaims{}, errors.New("invalid id_token signature encoding")
	}

	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return oidcIDTokenClaims{}, errors.New("invalid id_token header JSON")
	}
	algSpec, ok := supportedJWSAlgs[header.Alg]
	if !ok {
		return oidcIDTokenClaims{}, fmt.Errorf("unsupported id_token signing algorithm %q", header.Alg)
	}

	jwk, err := selectSigningJWK(jwks.Keys, header.Kid, header.Alg, algSpec.kty)
	if err != nil {
		return oidcIDTokenClaims{}, err
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	if err := verifyJWSSignature(jwk, algSpec, signingInput, sigBytes); err != nil {
		return oidcIDTokenClaims{}, fmt.Errorf("id_token signature verification failed: %w", err)
	}

	var claims oidcIDTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return oidcIDTokenClaims{}, errors.New("invalid id_token claims JSON")
	}

	if claims.Iss != expectedIssuer {
		return oidcIDTokenClaims{}, fmt.Errorf("id_token issuer mismatch: got %q", claims.Iss)
	}
	if strings.TrimSpace(claims.Sub) == "" {
		return oidcIDTokenClaims{}, errors.New("id_token missing sub claim")
	}
	if !audienceMatches(claims.Aud, claims.Azp, expectedClientID) {
		return oidcIDTokenClaims{}, errors.New("id_token audience mismatch")
	}
	if claims.Exp == 0 {
		return oidcIDTokenClaims{}, errors.New("id_token missing exp claim")
	}
	if now.After(time.Unix(claims.Exp, 0).Add(oidcClockSkewTolerance)) {
		return oidcIDTokenClaims{}, errors.New("id_token has expired")
	}
	if claims.Nbf != 0 && now.Add(oidcClockSkewTolerance).Before(time.Unix(claims.Nbf, 0)) {
		return oidcIDTokenClaims{}, errors.New("id_token is not yet valid")
	}
	if claims.Nonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return oidcIDTokenClaims{}, errors.New("id_token nonce mismatch")
	}

	return claims, nil
}

func selectSigningJWK(keys []oidcJWK, kid, alg, expectedKty string) (oidcJWK, error) {
	var matches []oidcJWK
	for _, k := range keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if k.Kty != expectedKty {
			continue
		}
		if k.Alg != "" && k.Alg != alg {
			continue
		}
		if kid != "" {
			if k.Kid == kid {
				return k, nil
			}
			continue
		}
		matches = append(matches, k)
	}

	if kid == "" && len(matches) == 1 {
		return matches[0], nil
	}
	return oidcJWK{}, fmt.Errorf("no matching signing key found in JWKS for kid %q alg %q", kid, alg)
}

func verifyJWSSignature(jwk oidcJWK, spec jwsAlgSpec, signingInput, sig []byte) error {
	switch spec.kty {
	case "RSA":
		pub, err := parseRSAPublicJWK(jwk)
		if err != nil {
			return err
		}
		h := spec.hash.New()
		h.Write(signingInput)
		digest := h.Sum(nil)
		if spec.pss {
			return rsa.VerifyPSS(pub, spec.hash, digest, sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		}
		return rsa.VerifyPKCS1v15(pub, spec.hash, digest, sig)

	case "EC":
		pub, err := parseECPublicJWK(jwk, spec)
		if err != nil {
			return err
		}
		if len(sig) != 2*spec.keySize {
			return errors.New("invalid ECDSA signature length")
		}
		h := spec.hash.New()
		h.Write(signingInput)
		digest := h.Sum(nil)
		r := new(big.Int).SetBytes(sig[:spec.keySize])
		s := new(big.Int).SetBytes(sig[spec.keySize:])
		if !ecdsa.Verify(pub, digest, r, s) {
			return errors.New("invalid ECDSA signature")
		}
		return nil

	case "OKP":
		if jwk.Crv != spec.crvName {
			return fmt.Errorf("unsupported OKP curve %q", jwk.Crv)
		}
		pubBytes, err := base64.RawURLEncoding.DecodeString(jwk.X)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			return errors.New("invalid Ed25519 JWK public key")
		}
		if !ed25519.Verify(ed25519.PublicKey(pubBytes), signingInput, sig) {
			return errors.New("invalid EdDSA signature")
		}
		return nil

	default:
		return fmt.Errorf("unsupported key type %q", spec.kty)
	}
}

func parseRSAPublicJWK(jwk oidcJWK) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("invalid RSA JWK modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil || len(eBytes) == 0 {
		return nil, errors.New("invalid RSA JWK exponent")
	}
	eInt := new(big.Int).SetBytes(eBytes)
	if !eInt.IsInt64() || eInt.Int64() < 3 {
		return nil, errors.New("invalid RSA JWK exponent value")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(eInt.Int64()),
	}, nil
}

func parseECPublicJWK(jwk oidcJWK, spec jwsAlgSpec) (*ecdsa.PublicKey, error) {
	if jwk.Crv != spec.crvName {
		return nil, fmt.Errorf("JWK curve %q does not match expected %q", jwk.Crv, spec.crvName)
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(jwk.X)
	if err != nil || len(xBytes) == 0 || len(xBytes) > spec.keySize {
		return nil, errors.New("invalid EC JWK x coordinate")
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(jwk.Y)
	if err != nil || len(yBytes) == 0 || len(yBytes) > spec.keySize {
		return nil, errors.New("invalid EC JWK y coordinate")
	}
	uncompressed := make([]byte, 1+2*spec.keySize)
	uncompressed[0] = 0x04
	copy(uncompressed[1+spec.keySize-len(xBytes):1+spec.keySize], xBytes)
	copy(uncompressed[1+2*spec.keySize-len(yBytes):], yBytes)

	pub, err := ecdsa.ParseUncompressedPublicKey(spec.curve, uncompressed)
	if err != nil {
		return nil, fmt.Errorf("invalid EC JWK public key: %w", err)
	}
	return pub, nil
}

func audienceMatches(rawAud json.RawMessage, azp, expectedClientID string) bool {
	if len(rawAud) == 0 {
		return false
	}
	if azp != "" && azp != expectedClientID {
		return false
	}
	var single string
	if err := json.Unmarshal(rawAud, &single); err == nil {
		return single == expectedClientID
	}
	var many []string
	if err := json.Unmarshal(rawAud, &many); err == nil {
		if !slices.Contains(many, expectedClientID) {
			return false
		}
		if len(many) > 1 && azp != expectedClientID {
			return false
		}
		return true
	}
	return false
}

func resolveOIDCDisplayName(claims oidcIDTokenClaims) string {
	if name := strings.TrimSpace(claims.Name); name != "" {
		return name
	}
	full := strings.TrimSpace(strings.TrimSpace(claims.GivenName) + " " + strings.TrimSpace(claims.FamilyName))
	if full != "" {
		return full
	}
	return strings.TrimSpace(claims.PreferredUsername)
}

func validateHTTPURL(raw, fieldName string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: %s must be a valid http:// or https:// URL", ErrValidation, fieldName)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func normalizeOIDCScopes(raw string) (string, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return defaultOIDCScopes, nil
	}
	hasOpenID := false
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f == "openid" {
			hasOpenID = true
		}
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	if !hasOpenID {
		return "", fmt.Errorf("%w: scopes must include \"openid\"", ErrValidation)
	}
	return strings.Join(out, " "), nil
}

func sanitizeReturnTo(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n") {
		return "/"
	}
	return trimmed
}
