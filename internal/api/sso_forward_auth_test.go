package api_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
)

const testAuthMasterKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newAuthTestHandler(t *testing.T, masterKey string) http.Handler {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	})

	vault := secrets.NewVault(masterKey)
	repo := db.NewSQLiteSystemRepository(conn)
	svc := system.NewService(repo, "0.1.0-test")
	authRepo := db.NewSQLiteAuthRepository(conn)
	authSvc := auth.NewService(authRepo, auth.WithVault(vault))
	invRepo := db.NewSQLiteInventoryRepository(conn)
	invSvc := inventory.NewService(invRepo)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, vault, automation.DefaultRegistry(nil))
	jobRepo := db.NewSQLiteJobRepository(conn)
	jobRunner := jobs.NewRunner(jobRepo, jobs.Options{WorkerCount: 1, SchedulerInterval: time.Hour})

	return api.NewServer(api.Dependencies{
		System:     svc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Jobs:       jobRunner,
	}).Handler()
}

func doRequestWithRemoteAndHeaders(
	t *testing.T,
	handler http.Handler,
	method string,
	path string,
	body any,
	remoteAddr string,
	headers map[string]string,
	cookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, &buf)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestForwardAuthConfigurationAndTrustedProxyCIDREnforcement(t *testing.T) {
	t.Parallel()

	handler := newAuthTestHandler(t, testAuthMasterKeyHex)
	adminCookie := bootstrapTestAdmin(t, handler)

	// 1. Settings endpoint requires admin authentication.
	if rec := getRequest(t, handler, "/api/v1/auth/settings", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/auth/settings without auth: expected 401, got %d", rec.Code)
	}

	// Default settings return forward_auth disabled with default headers and empty CIDR list.
	settingsRec := getRequest(t, handler, "/api/v1/auth/settings", "", adminCookie)
	if settingsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/settings: expected 200, got %d: %s", settingsRec.Code, settingsRec.Body.String())
	}
	var settingsPayload struct {
		VaultConfigured bool `json:"vault_configured"`
		ForwardAuth     struct {
			Enabled           bool     `json:"enabled"`
			UserHeader        string   `json:"user_header"`
			EmailHeader       string   `json:"email_header"`
			NameHeader        string   `json:"name_header"`
			TrustedProxyCIDRs []string `json:"trusted_proxy_cidrs"`
			AutoProvision     bool     `json:"auto_provision"`
			DefaultRole       string   `json:"default_role"`
		} `json:"forward_auth"`
	}
	if err := json.Unmarshal(settingsRec.Body.Bytes(), &settingsPayload); err != nil {
		t.Fatalf("decode auth settings: %v", err)
	}
	if !settingsPayload.VaultConfigured {
		t.Fatalf("expected vault_configured=true")
	}
	if settingsPayload.ForwardAuth.Enabled {
		t.Errorf("expected forward_auth disabled by default")
	}
	if settingsPayload.ForwardAuth.UserHeader != "Remote-User" || settingsPayload.ForwardAuth.EmailHeader != "Remote-Email" {
		t.Errorf("unexpected default headers: %+v", settingsPayload.ForwardAuth)
	}

	// 2. Enabling forward-auth without trusted CIDRs or with invalid CIDR is rejected with 422.
	missingCIDR := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/forward-auth", map[string]any{
		"enabled":             true,
		"user_header":         "Remote-User",
		"email_header":        "Remote-Email",
		"name_header":         "Remote-Name",
		"trusted_proxy_cidrs": []string{},
		"auto_provision":      true,
		"default_role":        "user",
	}, "", adminCookie)
	if missingCIDR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("enabling forward-auth with empty CIDRs: expected 422, got %d: %s", missingCIDR.Code, missingCIDR.Body.String())
	}

	badCIDR := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/forward-auth", map[string]any{
		"enabled":             true,
		"user_header":         "Remote-User",
		"email_header":        "Remote-Email",
		"trusted_proxy_cidrs": []string{"10.0.0.1"},
	}, "", adminCookie)
	if badCIDR.Code != http.StatusUnprocessableEntity {
		t.Fatalf("enabling forward-auth with bare IP instead of CIDR: expected 422, got %d: %s", badCIDR.Code, badCIDR.Body.String())
	}

	// 3. Configure Forward-Auth with custom headers and explicit trusted proxy CIDRs.
	saveRec := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/forward-auth", map[string]any{
		"enabled":             true,
		"user_header":         "X-Auth-User",
		"email_header":        "X-Auth-Email",
		"name_header":         "X-Auth-Name",
		"trusted_proxy_cidrs": []string{"10.42.0.0/24", "::1/128"},
		"auto_provision":      true,
		"default_role":        "user",
	}, "", adminCookie)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/auth/settings/forward-auth: expected 200, got %d: %s", saveRec.Code, saveRec.Body.String())
	}

	forwardedHeaders := map[string]string{
		"X-Auth-User":     "alice",
		"X-Auth-Email":    "Alice@Homelab.Local",
		"X-Auth-Name":     "Alice Operator",
		"X-Forwarded-For": "10.42.0.5", // Spoofed XFF must never bypass RemoteAddr trust check.
	}

	// 4. Identical headers from an untrusted source IP are strictly ignored and cannot bypass auth.
	untrustedMe := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/me", nil,
		"198.51.100.77:54321", forwardedHeaders,
	)
	if untrustedMe.Code != http.StatusUnauthorized {
		t.Fatalf("forward-auth from untrusted IP: expected 401, got %d: %s", untrustedMe.Code, untrustedMe.Body.String())
	}

	untrustedStatus := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/status", nil,
		"198.51.100.77:54321", forwardedHeaders,
	)
	if untrustedStatus.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/status from untrusted IP: expected 200, got %d", untrustedStatus.Code)
	}
	var untrustedStatusBody struct {
		Authenticated bool `json:"authenticated"`
		User          any  `json:"user"`
	}
	if err := json.Unmarshal(untrustedStatus.Body.Bytes(), &untrustedStatusBody); err != nil {
		t.Fatalf("decode untrusted status: %v", err)
	}
	if untrustedStatusBody.Authenticated || untrustedStatusBody.User != nil {
		t.Fatalf("untrusted forward-auth headers must not authenticate /auth/status, got %+v", untrustedStatusBody)
	}

	// 5. Request from trusted IPv4 proxy CIDR authenticates and auto-provisions the user.
	trustedMe := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/me", nil,
		"10.42.0.15:44321", forwardedHeaders,
	)
	if trustedMe.Code != http.StatusOK {
		t.Fatalf("forward-auth from trusted CIDR: expected 200, got %d: %s", trustedMe.Code, trustedMe.Body.String())
	}
	var meBody struct {
		User struct {
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
			AuthSource  string `json:"auth_source"`
		} `json:"user"`
		AuthMethod string   `json:"auth_method"`
		Scopes     []string `json:"scopes"`
	}
	if err := json.Unmarshal(trustedMe.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode trusted /me: %v", err)
	}
	if meBody.AuthMethod != "forward_auth" {
		t.Errorf("expected auth_method=forward_auth, got %q", meBody.AuthMethod)
	}
	if meBody.User.Email != "alice@homelab.local" || meBody.User.DisplayName != "Alice Operator" {
		t.Errorf("unexpected provisioned forward-auth user: %+v", meBody.User)
	}
	if meBody.User.Role != "user" || meBody.User.AuthSource != "forward_auth" {
		t.Errorf("expected role=user auth_source=forward_auth, got %+v", meBody.User)
	}

	// Auto-provisioned non-admin user cannot access admin-only auth settings (403).
	nonAdminSettings := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/settings", nil,
		"10.42.0.15:44322", forwardedHeaders,
	)
	if nonAdminSettings.Code != http.StatusForbidden {
		t.Fatalf("non-admin forward-auth accessing /auth/settings: expected 403, got %d", nonAdminSettings.Code)
	}

	// Trusted IPv6 proxy CIDR (::1/128) also authenticates /auth/status seamlessly.
	ipv6Status := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/status", nil,
		"[::1]:55123", forwardedHeaders,
	)
	if ipv6Status.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/status from trusted IPv6 CIDR: expected 200, got %d", ipv6Status.Code)
	}
	var ipv6StatusBody struct {
		Authenticated bool   `json:"authenticated"`
		AuthMethod    string `json:"auth_method"`
		User          *struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(ipv6Status.Body.Bytes(), &ipv6StatusBody); err != nil {
		t.Fatalf("decode ipv6 status: %v", err)
	}
	if !ipv6StatusBody.Authenticated || ipv6StatusBody.AuthMethod != "forward_auth" || ipv6StatusBody.User == nil || ipv6StatusBody.User.Email != "alice@homelab.local" {
		t.Fatalf("expected authenticated forward-auth status over IPv6, got %+v", ipv6StatusBody)
	}

	// 6. When auto_provision is disabled, unknown users from a trusted proxy are rejected while existing users still work.
	disableProvision := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/forward-auth", map[string]any{
		"enabled":             true,
		"user_header":         "X-Auth-User",
		"email_header":        "X-Auth-Email",
		"name_header":         "X-Auth-Name",
		"trusted_proxy_cidrs": []string{"10.42.0.0/24"},
		"auto_provision":      false,
		"default_role":        "user",
	}, "", adminCookie)
	if disableProvision.Code != http.StatusOK {
		t.Fatalf("update forward-auth auto_provision=false: expected 200, got %d", disableProvision.Code)
	}

	unknownTrusted := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/me", nil,
		"10.42.0.15:44323", map[string]string{
			"X-Auth-User":  "bob",
			"X-Auth-Email": "bob@homelab.local",
		},
	)
	if unknownTrusted.Code != http.StatusUnauthorized {
		t.Fatalf("unknown forward-auth user with auto_provision=false: expected 401, got %d", unknownTrusted.Code)
	}

	existingAdminTrusted := doRequestWithRemoteAndHeaders(
		t, handler, http.MethodGet, "/api/v1/auth/me", nil,
		"10.42.0.15:44324", map[string]string{
			"X-Auth-User":  "operator",
			"X-Auth-Email": "operator@homelab.local",
		},
	)
	if existingAdminTrusted.Code != http.StatusOK {
		t.Fatalf("existing local admin via forward-auth: expected 200, got %d: %s", existingAdminTrusted.Code, existingAdminTrusted.Body.String())
	}
}

type fakeOIDCClaims struct {
	Sub           string
	Email         string
	EmailVerified *bool
	Name          string
	Nonce         string
	ExpOffset     time.Duration
	SignKey       *rsa.PrivateKey
	OverrideKid   string
}

type fakeOIDCServer struct {
	server                 *httptest.Server
	signingKey             *rsa.PrivateKey
	kid                    string
	expectedClientID       string
	expectedSecret         string
	requireBasicClientAuth bool

	mu            sync.Mutex
	nextClaims    fakeOIDCClaims
	lastChallenge string
	issuedCode    string
}

func newFakeOIDCServer(t *testing.T, clientID, clientSecret string, requireBasicAuth ...bool) *fakeOIDCServer {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate fake oidc rsa key: %v", err)
	}

	useBasic := len(requireBasicAuth) > 0 && requireBasicAuth[0]
	fake := &fakeOIDCServer{
		signingKey:             key,
		kid:                    "fake-oidc-key-1",
		expectedClientID:       clientID,
		expectedSecret:         clientSecret,
		requireBasicClientAuth: useBasic,
		issuedCode:             "auth-code-123",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		issuer := fake.server.URL
		authMethods := []string{"client_secret_post", "client_secret_basic"}
		if fake.requireBasicClientAuth {
			authMethods = []string{"client_secret_basic"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/authorize",
			"token_endpoint":                        issuer + "/token",
			"jwks_uri":                              issuer + "/jwks",
			"userinfo_endpoint":                     issuer + "/userinfo",
			"token_endpoint_auth_methods_supported": authMethods,
		})
	})

	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		pub := fake.signingKey.Public().(*rsa.PublicKey)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA",
					"use": "sig",
					"alg": "RS256",
					"kid": fake.kid,
					"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
				},
			},
		})
	})

	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.FormValue("grant_type") != "authorization_code" {
			http.Error(w, "bad grant_type", http.StatusBadRequest)
			return
		}
		if fake.requireBasicClientAuth {
			u, p, ok := r.BasicAuth()
			if !ok || u != fake.expectedClientID || p != fake.expectedSecret {
				http.Error(w, "invalid basic client credentials", http.StatusUnauthorized)
				return
			}
		} else if r.FormValue("client_id") != fake.expectedClientID || r.FormValue("client_secret") != fake.expectedSecret {
			http.Error(w, "invalid client credentials", http.StatusUnauthorized)
			return
		}
		fake.mu.Lock()
		claimsCfg := fake.nextClaims
		expectedCode := fake.issuedCode
		expectedChallenge := fake.lastChallenge
		fake.mu.Unlock()

		if r.FormValue("code") != expectedCode {
			http.Error(w, "invalid authorization code", http.StatusBadRequest)
			return
		}
		if expectedChallenge != "" {
			verifier := r.FormValue("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			computed := base64.RawURLEncoding.EncodeToString(sum[:])
			if computed != expectedChallenge {
				http.Error(w, "pkce code_verifier mismatch", http.StatusBadRequest)
				return
			}
		}

		expOffset := claimsCfg.ExpOffset
		if expOffset == 0 {
			expOffset = 10 * time.Minute
		}
		signKey := claimsCfg.SignKey
		if signKey == nil {
			signKey = fake.signingKey
		}
		kid := claimsCfg.OverrideKid
		if kid == "" {
			kid = fake.kid
		}

		now := time.Now().UTC()
		payload := map[string]any{
			"iss":   fake.server.URL,
			"sub":   claimsCfg.Sub,
			"aud":   fake.expectedClientID,
			"iat":   now.Unix(),
			"exp":   now.Add(expOffset).Unix(),
			"nonce": claimsCfg.Nonce,
			"email": claimsCfg.Email,
			"name":  claimsCfg.Name,
		}
		if claimsCfg.EmailVerified != nil {
			payload["email_verified"] = *claimsCfg.EmailVerified
		} else {
			payload["email_verified"] = true
		}
		idToken := signTestRS256JWT(t, signKey, kid, payload)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fake-access-token",
			"token_type":   "Bearer",
			"id_token":     idToken,
		})
	})

	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeOIDCServer) setNextClaims(c fakeOIDCClaims) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextClaims = c
}

func (f *fakeOIDCServer) setLastChallenge(ch string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastChallenge = ch
}

func signTestRS256JWT(t *testing.T, key *rsa.PrivateKey, kid string, payload map[string]any) string {
	t.Helper()
	headerBytes, err := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
		"kid": kid,
	})
	if err != nil {
		t.Fatalf("marshal jwt header: %v", err)
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal jwt payload: %v", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign rs256 jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func startOIDCLogin(t *testing.T, handler http.Handler) (state, nonce, challenge string, stateCookie *http.Cookie) {
	t.Helper()
	rec := getRequest(t, handler, "/api/v1/auth/oidc/login", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("GET /api/v1/auth/oidc/login: expected 302, got %d: %s", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse oidc redirect location: %v", err)
	}
	q := loc.Query()
	state = q.Get("state")
	nonce = q.Get("nonce")
	challenge = q.Get("code_challenge")
	if state == "" || nonce == "" || challenge == "" {
		t.Fatalf("expected state, nonce, code_challenge in authorize redirect, got %s", loc.String())
	}
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected authorize query params: %s", loc.RawQuery)
	}
	stateCookie = findCookie(rec.Result().Cookies(), auth.OIDCStateCookieName)
	if stateCookie == nil || !stateCookie.HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie, got %+v", auth.OIDCStateCookieName, stateCookie)
	}
	return state, nonce, challenge, stateCookie
}

func TestOIDCAuthorizationCodeFlowJWKSAndSecurityChecks(t *testing.T) {
	t.Parallel()

	fakeIdP := newFakeOIDCServer(t, "homa-client", "super-secret-oidc-value")
	handler := newAuthTestHandler(t, testAuthMasterKeyHex)
	adminCookie := bootstrapTestAdmin(t, handler)

	// 1. Configure OIDC provider via Settings API.
	saveRec := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/oidc", map[string]any{
		"enabled":        true,
		"display_name":   "Pocket ID",
		"issuer_url":     fakeIdP.server.URL,
		"client_id":      "homa-client",
		"client_secret":  "super-secret-oidc-value",
		"scopes":         "openid profile email",
		"auto_provision": true,
		"default_role":   "user",
	}, "", adminCookie)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/auth/settings/oidc: expected 200, got %d: %s", saveRec.Code, saveRec.Body.String())
	}
	if strings.Contains(saveRec.Body.String(), "super-secret-oidc-value") {
		t.Fatalf("OIDC settings response leaked plaintext client_secret")
	}

	// GET /api/v1/auth/settings masks secret while reporting client_secret_configured=true.
	getSettings := getRequest(t, handler, "/api/v1/auth/settings", "", adminCookie)
	if getSettings.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/settings: expected 200, got %d", getSettings.Code)
	}
	if strings.Contains(getSettings.Body.String(), "super-secret-oidc-value") {
		t.Fatalf("GET /api/v1/auth/settings leaked plaintext client_secret")
	}
	var settingsBody struct {
		OIDC struct {
			Enabled                bool   `json:"enabled"`
			DisplayName            string `json:"display_name"`
			ClientSecretConfigured bool   `json:"client_secret_configured"`
		} `json:"oidc"`
	}
	if err := json.Unmarshal(getSettings.Body.Bytes(), &settingsBody); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if !settingsBody.OIDC.Enabled || settingsBody.OIDC.DisplayName != "Pocket ID" || !settingsBody.OIDC.ClientSecretConfigured {
		t.Fatalf("unexpected OIDC settings: %+v", settingsBody.OIDC)
	}

	// Public /api/v1/auth/status exposes OIDC availability without leaking secrets or client_id.
	statusRec := getRequest(t, handler, "/api/v1/auth/status", "")
	if statusRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/status: expected 200, got %d", statusRec.Code)
	}
	if strings.Contains(statusRec.Body.String(), "homa-client") || strings.Contains(statusRec.Body.String(), "super-secret-oidc-value") {
		t.Fatalf("public /auth/status leaked OIDC client credentials")
	}
	var statusBody struct {
		OIDC *struct {
			Enabled     bool   `json:"enabled"`
			DisplayName string `json:"display_name"`
			LoginURL    string `json:"login_url"`
		} `json:"oidc"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusBody); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if statusBody.OIDC == nil || !statusBody.OIDC.Enabled || statusBody.OIDC.DisplayName != "Pocket ID" || statusBody.OIDC.LoginURL != "/api/v1/auth/oidc/login" {
		t.Fatalf("unexpected public oidc status: %+v", statusBody.OIDC)
	}

	// 2. Complete OIDC authorization-code flow for a new auto-provisioned user.
	state, nonce, challenge, stateCookie := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "oidc-sub-alice",
		Email: "Alice.SSO@Homelab.Local",
		Name:  "Alice SSO",
		Nonce: nonce,
	})

	cbURL := "/api/v1/auth/oidc/callback?code=auth-code-123&state=" + url.QueryEscape(state)
	cbRec := getRequest(t, handler, cbURL, "", stateCookie)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("GET OIDC callback: expected 302, got %d: %s", cbRec.Code, cbRec.Body.String())
	}
	if loc := cbRec.Header().Get("Location"); loc != "/" {
		t.Fatalf("expected callback redirect to /, got %q", loc)
	}
	ssoSession := findCookie(cbRec.Result().Cookies(), auth.SessionCookieName)
	if ssoSession == nil || ssoSession.Value == "" || !ssoSession.HttpOnly {
		t.Fatalf("expected HttpOnly homa_session cookie after OIDC login, got %+v", ssoSession)
	}

	// Normal Homa session works against protected endpoints.
	meRec := getRequest(t, handler, "/api/v1/auth/me", "", ssoSession)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me with OIDC session: expected 200, got %d: %s", meRec.Code, meRec.Body.String())
	}
	var meBody struct {
		User struct {
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
			AuthSource  string `json:"auth_source"`
		} `json:"user"`
		AuthMethod string `json:"auth_method"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode /me: %v", err)
	}
	if meBody.AuthMethod != "session" || meBody.User.Email != "alice.sso@homelab.local" || meBody.User.DisplayName != "Alice SSO" || meBody.User.AuthSource != "oidc" || meBody.User.Role != "user" {
		t.Fatalf("unexpected OIDC /me payload: %+v", meBody)
	}

	// Replaying the same OIDC state/code must fail (single-use state).
	replayRec := getRequest(t, handler, cbURL, "", stateCookie)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replaying consumed OIDC state: expected 401, got %d: %s", replayRec.Code, replayRec.Body.String())
	}
	if findCookie(replayRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("replayed OIDC callback must not issue session cookie")
	}

	// 3. OIDC login for existing local admin maps to local admin AND keeps local password login working.
	state2, nonce2, challenge2, stateCookie2 := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge2)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "oidc-sub-admin",
		Email: "operator@homelab.local",
		Name:  "Homelab Admin",
		Nonce: nonce2,
	})
	cbAdmin := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state2), "", stateCookie2)
	if cbAdmin.Code != http.StatusFound {
		t.Fatalf("OIDC callback for existing admin: expected 302, got %d: %s", cbAdmin.Code, cbAdmin.Body.String())
	}
	adminSSOSession := findCookie(cbAdmin.Result().Cookies(), auth.SessionCookieName)
	if adminSSOSession == nil {
		t.Fatalf("expected homa_session cookie for mapped admin")
	}
	adminMe := getRequest(t, handler, "/api/v1/auth/me", "", adminSSOSession)
	var adminMeBody struct {
		User struct {
			Role string `json:"role"`
		} `json:"user"`
	}
	if err := json.Unmarshal(adminMe.Body.Bytes(), &adminMeBody); err != nil {
		t.Fatalf("decode admin /me: %v", err)
	}
	if adminMeBody.User.Role != "admin" {
		t.Fatalf("expected mapped existing admin to keep role=admin, got %q", adminMeBody.User.Role)
	}

	// Local password fallback login still succeeds!
	localFallback := postJSON(t, handler, "/api/v1/auth/login", map[string]string{
		"email":    "operator@homelab.local",
		"password": "s3cure-homelab-pass",
	})
	if localFallback.Code != http.StatusOK {
		t.Fatalf("local admin fallback login after OIDC link: expected 200, got %d: %s", localFallback.Code, localFallback.Body.String())
	}

	// 4. Security validation failures: mismatched state, mismatched nonce, untrusted signature, expired token.
	// 4a. Mismatched state cookie
	state3, _, _, _ := startOIDCLogin(t, handler)
	badStateCookie := &http.Cookie{Name: auth.OIDCStateCookieName, Value: "wrong-state-value"}
	badStateRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state3), "", badStateCookie)
	if badStateRec.Code != http.StatusUnauthorized || findCookie(badStateRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("mismatched state cookie: expected 401 without session, got %d", badStateRec.Code)
	}

	// 4b. Nonce mismatch
	state4, _, challenge4, stateCookie4 := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge4)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "oidc-sub-mallory",
		Email: "mallory@homelab.local",
		Name:  "Mallory",
		Nonce: "wrong-nonce",
	})
	badNonceRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state4), "", stateCookie4)
	if badNonceRec.Code != http.StatusUnauthorized || findCookie(badNonceRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("mismatched nonce: expected 401 without session, got %d", badNonceRec.Code)
	}

	// 4c. Untrusted JWT signature (signed with rogue RSA key)
	rogueKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rogue rsa key: %v", err)
	}
	state5, nonce5, challenge5, stateCookie5 := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge5)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:     "oidc-sub-rogue",
		Email:   "rogue@homelab.local",
		Name:    "Rogue",
		Nonce:   nonce5,
		SignKey: rogueKey,
	})
	badSigRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state5), "", stateCookie5)
	if badSigRec.Code != http.StatusUnauthorized || findCookie(badSigRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("untrusted JWT signature: expected 401 without session, got %d", badSigRec.Code)
	}

	// 4d. Expired ID token
	state6, nonce6, challenge6, stateCookie6 := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge6)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:       "oidc-sub-expired",
		Email:     "expired@homelab.local",
		Name:      "Expired",
		Nonce:     nonce6,
		ExpOffset: -5 * time.Minute,
	})
	expiredRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state6), "", stateCookie6)
	if expiredRec.Code != http.StatusUnauthorized || findCookie(expiredRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("expired ID token: expected 401 without session, got %d", expiredRec.Code)
	}

	// 4e. Conflicting external subject claiming an already-linked user's email is rejected.
	stateConflict, nonceConflict, challengeConflict, stateCookieConflict := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challengeConflict)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "oidc-sub-attacker",
		Email: "operator@homelab.local",
		Name:  "Imposter",
		Nonce: nonceConflict,
	})
	conflictRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(stateConflict), "", stateCookieConflict)
	if conflictRec.Code != http.StatusUnauthorized || findCookie(conflictRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("conflicting external_subject takeover attempt: expected 401 without session, got %d", conflictRec.Code)
	}

	// 4f. Unverified email_verified=false claim is rejected.
	unverified := false
	stateUnverified, nonceUnverified, challengeUnverified, stateCookieUnverified := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challengeUnverified)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:           "oidc-sub-unverified",
		Email:         "unverified@homelab.local",
		EmailVerified: &unverified,
		Name:          "Unverified",
		Nonce:         nonceUnverified,
	})
	unverifiedRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(stateUnverified), "", stateCookieUnverified)
	if unverifiedRec.Code != http.StatusUnauthorized || findCookie(unverifiedRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("email_verified=false claim: expected 401 without session, got %d", unverifiedRec.Code)
	}

	// 5. Disabling auto_provision preserves secret (when omitted) and blocks unknown OIDC users.
	updateNoProvision := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/oidc", map[string]any{
		"enabled":        true,
		"display_name":   "Pocket ID",
		"issuer_url":     fakeIdP.server.URL,
		"client_id":      "homa-client",
		"scopes":         "openid profile email",
		"auto_provision": false,
		"default_role":   "user",
	}, "", adminCookie)
	if updateNoProvision.Code != http.StatusOK {
		t.Fatalf("disable OIDC auto_provision: expected 200, got %d: %s", updateNoProvision.Code, updateNoProvision.Body.String())
	}

	state7, nonce7, challenge7, stateCookie7 := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge7)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "oidc-sub-unseen",
		Email: "unseen@homelab.local",
		Name:  "Unseen User",
		Nonce: nonce7,
	})
	noProvRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state7), "", stateCookie7)
	if noProvRec.Code != http.StatusForbidden || findCookie(noProvRec.Result().Cookies(), auth.SessionCookieName) != nil {
		t.Fatalf("unseen OIDC user with auto_provision=false: expected 403 without session, got %d: %s", noProvRec.Code, noProvRec.Body.String())
	}
}

func TestOIDCClientSecretRequiresConfiguredVault(t *testing.T) {
	t.Parallel()

	handler := newAuthTestHandler(t, "")
	adminCookie := bootstrapTestAdmin(t, handler)

	rec := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/oidc", map[string]any{
		"enabled":        true,
		"display_name":   "Authelia",
		"issuer_url":     "https://auth.homelab.local",
		"client_id":      "homa",
		"client_secret":  "needs-master-key",
		"auto_provision": true,
	}, "", adminCookie)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("saving OIDC client_secret without vault: expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOIDCSupportsBasicClientAuthForProvidersLikeAuthelia(t *testing.T) {
	t.Parallel()

	fakeIdP := newFakeOIDCServer(t, "homa-authelia", "authelia-secret", true)
	handler := newAuthTestHandler(t, testAuthMasterKeyHex)
	adminCookie := bootstrapTestAdmin(t, handler)

	saveRec := doRequest(t, handler, http.MethodPut, "/api/v1/auth/settings/oidc", map[string]any{
		"enabled":        true,
		"display_name":   "Authelia",
		"issuer_url":     fakeIdP.server.URL,
		"client_id":      "homa-authelia",
		"client_secret":  "authelia-secret",
		"auto_provision": true,
	}, "", adminCookie)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save Authelia OIDC config: expected 200, got %d: %s", saveRec.Code, saveRec.Body.String())
	}

	state, nonce, challenge, stateCookie := startOIDCLogin(t, handler)
	fakeIdP.setLastChallenge(challenge)
	fakeIdP.setNextClaims(fakeOIDCClaims{
		Sub:   "authelia-user-1",
		Email: "authelia@homelab.local",
		Name:  "Authelia Operator",
		Nonce: nonce,
	})

	cbRec := getRequest(t, handler, "/api/v1/auth/oidc/callback?code=auth-code-123&state="+url.QueryEscape(state), "", stateCookie)
	if cbRec.Code != http.StatusFound || findCookie(cbRec.Result().Cookies(), auth.SessionCookieName) == nil {
		t.Fatalf("Authelia client_secret_basic OIDC login: expected 302 with session cookie, got %d: %s", cbRec.Code, cbRec.Body.String())
	}
}
