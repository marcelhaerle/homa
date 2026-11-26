package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doRequest(t *testing.T, handler http.Handler, method, path string, body any, bearer string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func postJSON(t *testing.T, handler http.Handler, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, handler, http.MethodPost, path, body, "", cookies...)
}

func getRequest(t *testing.T, handler http.Handler, path string, bearer string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, handler, http.MethodGet, path, nil, bearer, cookies...)
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestFirstRunBootstrapCreatesAdminAndLocksPermanently(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)

	// 1. Fresh DB reports uninitialized and unauthenticated.
	statusRec := getRequest(t, handler, "/api/v1/auth/status", "")
	if statusRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/status: expected 200, got %d: %s", statusRec.Code, statusRec.Body.String())
	}
	var status struct {
		Initialized   bool `json:"initialized"`
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode auth status: %v", err)
	}
	if status.Initialized || status.Authenticated {
		t.Fatalf("expected uninitialized and unauthenticated on fresh DB, got %+v", status)
	}

	// 2. Bootstrap creates the initial admin account and sets an HttpOnly session cookie.
	bootRec := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "Admin@Homelab.Local",
		"display_name": "Lab Operator",
		"password":     "correct-horse-battery-staple",
	})
	if bootRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/auth/bootstrap: expected 201, got %d: %s", bootRec.Code, bootRec.Body.String())
	}

	var bootBody struct {
		User struct {
			ID          string `json:"id"`
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"user"`
	}
	if err := json.Unmarshal(bootRec.Body.Bytes(), &bootBody); err != nil {
		t.Fatalf("decode bootstrap response: %v", err)
	}
	if bootBody.User.ID == "" {
		t.Fatalf("expected non-empty user id")
	}
	if bootBody.User.Email != "admin@homelab.local" {
		t.Errorf("expected normalized email admin@homelab.local, got %q", bootBody.User.Email)
	}
	if bootBody.User.DisplayName != "Lab Operator" {
		t.Errorf("expected display_name Lab Operator, got %q", bootBody.User.DisplayName)
	}
	if bootBody.User.Role != "admin" {
		t.Errorf("expected role admin, got %q", bootBody.User.Role)
	}
	if strings.Contains(bootRec.Body.String(), "password") || strings.Contains(bootRec.Body.String(), "argon2") {
		t.Errorf("bootstrap response leaked password/hash data: %s", bootRec.Body.String())
	}

	sessionCookie := findCookie(bootRec.Result().Cookies(), "homa_session")
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected homa_session cookie to be set on bootstrap")
	}
	if !sessionCookie.HttpOnly {
		t.Errorf("expected homa_session cookie to have HttpOnly=true")
	}

	// 3. Status now reports initialized=true; authenticated=true with cookie, false without.
	authStatusRec := getRequest(t, handler, "/api/v1/auth/status", "", sessionCookie)
	if authStatusRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated status, got %d", authStatusRec.Code)
	}
	var authStatus struct {
		Initialized   bool `json:"initialized"`
		Authenticated bool `json:"authenticated"`
		User          *struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(authStatusRec.Body.Bytes(), &authStatus); err != nil {
		t.Fatalf("decode authenticated status: %v", err)
	}
	if !authStatus.Initialized || !authStatus.Authenticated || authStatus.User == nil || authStatus.User.Email != "admin@homelab.local" {
		t.Fatalf("unexpected authenticated status: %+v", authStatus)
	}

	anonStatusRec := getRequest(t, handler, "/api/v1/auth/status", "")
	var anonStatus struct {
		Initialized   bool `json:"initialized"`
		Authenticated bool `json:"authenticated"`
		User          any  `json:"user"`
	}
	if err := json.Unmarshal(anonStatusRec.Body.Bytes(), &anonStatus); err != nil {
		t.Fatalf("decode anonymous status: %v", err)
	}
	if !anonStatus.Initialized || anonStatus.Authenticated || anonStatus.User != nil {
		t.Fatalf("expected initialized=true, authenticated=false, user=nil; got %+v", anonStatus)
	}

	// 4. Second bootstrap attempt is permanently locked.
	secondBoot := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "attacker@homelab.local",
		"display_name": "Attacker",
		"password":     "another-strong-password",
	})
	if secondBoot.Code != http.StatusConflict {
		t.Fatalf("second bootstrap attempt: expected 409 Conflict, got %d: %s", secondBoot.Code, secondBoot.Body.String())
	}
}

func bootstrapTestAdmin(t *testing.T, handler http.Handler) *http.Cookie {
	t.Helper()
	rec := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "operator@homelab.local",
		"display_name": "Homelab Admin",
		"password":     "s3cure-homelab-pass",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap admin: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	cookie := findCookie(rec.Result().Cookies(), "homa_session")
	if cookie == nil {
		t.Fatalf("bootstrap admin: missing homa_session cookie")
	}
	return cookie
}

func TestLoginLogoutSessionLifecycleAndProtectedRoutes(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)

	// Protected endpoint rejects unauthenticated requests even before initialization.
	unauthBefore := getRequest(t, handler, "/api/v1/auth/me", "")
	if unauthBefore.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/auth/me before bootstrap: expected 401, got %d", unauthBefore.Code)
	}

	_ = bootstrapTestAdmin(t, handler)

	// Protected endpoint rejects unauthenticated requests after initialization.
	unauthAfter := getRequest(t, handler, "/api/v1/auth/me", "")
	if unauthAfter.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/auth/me without credentials: expected 401, got %d", unauthAfter.Code)
	}

	// Wrong password fails with 401 and sets no session cookie.
	badPass := postJSON(t, handler, "/api/v1/auth/login", map[string]string{
		"email":    "operator@homelab.local",
		"password": "wrong-password",
	})
	if badPass.Code != http.StatusUnauthorized {
		t.Fatalf("login with bad password: expected 401, got %d", badPass.Code)
	}
	if findCookie(badPass.Result().Cookies(), "homa_session") != nil {
		t.Errorf("login failure must not set homa_session cookie")
	}

	// Unknown email also fails with 401.
	badEmail := postJSON(t, handler, "/api/v1/auth/login", map[string]string{
		"email":    "nobody@homelab.local",
		"password": "s3cure-homelab-pass",
	})
	if badEmail.Code != http.StatusUnauthorized {
		t.Fatalf("login with unknown email: expected 401, got %d", badEmail.Code)
	}

	// Valid login succeeds (case-insensitive email) and establishes an HttpOnly session cookie.
	loginRec := postJSON(t, handler, "/api/v1/auth/login", map[string]string{
		"email":    "OPERATOR@Homelab.Local",
		"password": "s3cure-homelab-pass",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/auth/login: expected 200, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	sessionCookie := findCookie(loginRec.Result().Cookies(), "homa_session")
	if sessionCookie == nil || sessionCookie.Value == "" || !sessionCookie.HttpOnly {
		t.Fatalf("expected HttpOnly homa_session cookie on login, got %+v", sessionCookie)
	}

	// Authenticated request to protected endpoint returns principal details.
	meRec := getRequest(t, handler, "/api/v1/auth/me", "", sessionCookie)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me with session: expected 200, got %d: %s", meRec.Code, meRec.Body.String())
	}
	var meBody struct {
		User struct {
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"user"`
		AuthMethod string   `json:"auth_method"`
		Scopes     []string `json:"scopes"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode /me response: %v", err)
	}
	if meBody.User.Email != "operator@homelab.local" || meBody.AuthMethod != "session" {
		t.Fatalf("unexpected /me payload: %+v", meBody)
	}

	// Logout clears cookie and invalidates session server-side.
	logoutRec := postJSON(t, handler, "/api/v1/auth/logout", nil, sessionCookie)
	if logoutRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/v1/auth/logout: expected 204, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}
	clearedCookie := findCookie(logoutRec.Result().Cookies(), "homa_session")
	if clearedCookie == nil || clearedCookie.MaxAge >= 0 {
		t.Fatalf("expected cleared homa_session cookie with MaxAge<0, got %+v", clearedCookie)
	}

	// Replaying the old session cookie after logout must fail with 401.
	replayRec := getRequest(t, handler, "/api/v1/auth/me", "", sessionCookie)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replaying logged-out session cookie: expected 401, got %d", replayRec.Code)
	}
}

func deleteRequest(t *testing.T, handler http.Handler, path string, bearer string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, handler, http.MethodDelete, path, nil, bearer, cookies...)
}

func postJSONWithBearer(t *testing.T, handler http.Handler, path string, body any, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, handler, http.MethodPost, path, body, bearer)
}

func TestAPITokenCreationBearerAuthLastUsedAndRevocation(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	sessionCookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated token list & creation are rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/auth/tokens", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/auth/tokens without auth: expected 401, got %d", rec.Code)
	}
	if rec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Unauth Token",
		"scopes": []string{"read"},
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/v1/auth/tokens without auth: expected 401, got %d", rec.Code)
	}

	// Invalid scope is rejected with 422.
	if rec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Bad Scope",
		"scopes": []string{"superuser"},
	}, sessionCookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /api/v1/auth/tokens with invalid scope: expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create a named, scoped API token and receive its raw secret once.
	createRec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Homelab CLI",
		"scopes": []string{"read", "write"},
	}, sessionCookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/auth/tokens: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}

	var created struct {
		Token struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			TokenPrefix string   `json:"token_prefix"`
			Scopes      []string `json:"scopes"`
			LastUsedAt  *string  `json:"last_used_at"`
			LastUsedIP  string   `json:"last_used_ip"`
			RevokedAt   *string  `json:"revoked_at"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create token response: %v", err)
	}
	if created.Token.ID == "" || created.Secret == "" {
		t.Fatalf("expected non-empty token id and raw secret, got %+v", created)
	}
	if !strings.HasPrefix(created.Secret, "homa_") || !strings.HasPrefix(created.Secret, created.Token.TokenPrefix) {
		t.Fatalf("expected secret %q to start with homa_ and prefix %q", created.Secret, created.Token.TokenPrefix)
	}
	if created.Token.LastUsedAt != nil {
		t.Errorf("expected nil last_used_at on freshly created token, got %v", *created.Token.LastUsedAt)
	}

	// Listing tokens never leaks the raw token secret.
	listBefore := getRequest(t, handler, "/api/v1/auth/tokens", "", sessionCookie)
	if listBefore.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/tokens: expected 200, got %d", listBefore.Code)
	}
	if strings.Contains(listBefore.Body.String(), created.Secret) {
		t.Fatalf("GET /api/v1/auth/tokens leaked raw token secret")
	}

	// Valid Bearer token authenticates protected endpoint and records last-used metadata.
	meRec := getRequest(t, handler, "/api/v1/auth/me", created.Secret)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me with bearer token: expected 200, got %d: %s", meRec.Code, meRec.Body.String())
	}
	var meBody struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
		AuthMethod string   `json:"auth_method"`
		Scopes     []string `json:"scopes"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode bearer /me response: %v", err)
	}
	if meBody.AuthMethod != "api_token" || meBody.User.Email != "operator@homelab.local" || len(meBody.Scopes) != 2 {
		t.Fatalf("unexpected bearer principal: %+v", meBody)
	}

	// List tokens reflects updated last_used_at metadata.
	listAfterUse := getRequest(t, handler, "/api/v1/auth/tokens", "", sessionCookie)
	if listAfterUse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/tokens after use: expected 200, got %d", listAfterUse.Code)
	}
	var listed struct {
		Tokens []struct {
			ID         string  `json:"id"`
			LastUsedAt *string `json:"last_used_at"`
			LastUsedIP string  `json:"last_used_ip"`
			RevokedAt  *string `json:"revoked_at"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(listAfterUse.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode listed tokens: %v", err)
	}
	if len(listed.Tokens) != 1 || listed.Tokens[0].LastUsedAt == nil || *listed.Tokens[0].LastUsedAt == "" {
		t.Fatalf("expected last_used_at to be recorded after bearer usage, got %+v", listed.Tokens)
	}
	if listed.Tokens[0].LastUsedIP == "" {
		t.Errorf("expected last_used_ip to be recorded after bearer usage")
	}

	// Non-admin scoped token cannot mint new tokens (403 Forbidden).
	forbiddenRec := postJSONWithBearer(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Escalated Token",
		"scopes": []string{"admin"},
	}, created.Secret)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("non-admin token creating API token: expected 403, got %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	// Invalid bearer token is rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/auth/me", "homa_completely_invalid_secret"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid bearer token: expected 401, got %d", rec.Code)
	}

	// Revoking token succeeds and immediately rejects subsequent bearer requests.
	revokeRec := deleteRequest(t, handler, "/api/v1/auth/tokens/"+created.Token.ID, "", sessionCookie)
	if revokeRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/auth/tokens/{id}: expected 204, got %d: %s", revokeRec.Code, revokeRec.Body.String())
	}

	afterRevoke := getRequest(t, handler, "/api/v1/auth/me", created.Secret)
	if afterRevoke.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer token: expected 401, got %d", afterRevoke.Code)
	}

	listAfterRevoke := getRequest(t, handler, "/api/v1/auth/tokens", "", sessionCookie)
	var listedRevoked struct {
		Tokens []struct {
			ID        string  `json:"id"`
			RevokedAt *string `json:"revoked_at"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(listAfterRevoke.Body.Bytes(), &listedRevoked); err != nil {
		t.Fatalf("decode tokens after revoke: %v", err)
	}
	if len(listedRevoked.Tokens) != 1 || listedRevoked.Tokens[0].RevokedAt == nil {
		t.Fatalf("expected revoked_at to be set after revocation, got %+v", listedRevoked.Tokens)
	}
}
