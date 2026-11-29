package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"homa/internal/auth"
)

type authStatusInput struct {
	SessionCookie http.Cookie `cookie:"homa_session"`
}

type authStatusOutput struct {
	Body auth.Status
}

type bootstrapBody struct {
	Email       string `json:"email" required:"true" format:"email" doc:"Initial administrator email address"`
	DisplayName string `json:"display_name" required:"true" minLength:"1" maxLength:"120" doc:"Administrator display name"`
	Password    string `json:"password" required:"true" minLength:"8" maxLength:"256" doc:"Administrator password (minimum 8 characters)"`
}

type bootstrapRequest struct {
	Body      bootstrapBody
	UserAgent string `header:"User-Agent"`
}

type loginBody struct {
	Email    string `json:"email" required:"true" format:"email" doc:"Account email address"`
	Password string `json:"password" required:"true" minLength:"1" maxLength:"256" doc:"Account password"`
}

type loginRequest struct {
	Body      loginBody
	UserAgent string `header:"User-Agent"`
}

type logoutInput struct {
	SessionCookie http.Cookie `cookie:"homa_session"`
}

type logoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

// AuthSessionResponse wraps the authenticated user returned after login or bootstrap.
type AuthSessionResponse struct {
	User auth.User `json:"user" doc:"Authenticated user profile"`
}

type authSessionOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      AuthSessionResponse
}

type authMeOutput struct {
	Body auth.Principal
}

// ListAPITokensResponse wraps the list of API tokens belonging to the current user.
type ListAPITokensResponse struct {
	Tokens []auth.APIToken `json:"tokens" doc:"API tokens belonging to the authenticated user"`
}

type listAPITokensOutput struct {
	Body ListAPITokensResponse
}

type createAPITokenBody struct {
	Name   string   `json:"name" required:"true" minLength:"1" maxLength:"100" doc:"Human-readable name for the token"`
	Scopes []string `json:"scopes" required:"true" minItems:"1" doc:"Permission scopes (read, write, automation, admin)"`
}

type createAPITokenRequest struct {
	Body createAPITokenBody
}

type createAPITokenOutput struct {
	Body auth.CreatedAPIToken
}

type revokeAPITokenInput struct {
	ID string `path:"id" doc:"API token ID to revoke"`
}

type authSettingsOutput struct {
	Body auth.Settings
}

type updateOIDCBody struct {
	Enabled           bool   `json:"enabled" doc:"Enable or disable OIDC authorization-code SSO"`
	DisplayName       string `json:"display_name,omitempty" maxLength:"80" doc:"Button label shown on the login screen (e.g. Pocket ID, Authentik, SSO)"`
	IssuerURL         string `json:"issuer_url,omitempty" maxLength:"500" doc:"OIDC provider issuer URL"`
	ClientID          string `json:"client_id,omitempty" maxLength:"256" doc:"OAuth2/OIDC client ID"`
	ClientSecret      string `json:"client_secret,omitempty" maxLength:"1024" doc:"Write-only OIDC client secret; omit to preserve existing secret"`
	ClearClientSecret bool   `json:"clear_client_secret,omitempty" doc:"Set true to remove the stored client secret"`
	Scopes            string `json:"scopes,omitempty" maxLength:"256" doc:"Space-separated OIDC scopes (must include openid)"`
	AutoProvision     bool   `json:"auto_provision" doc:"Automatically create Homa users on first OIDC login"`
	DefaultRole       string `json:"default_role,omitempty" enum:",user,admin" doc:"Role assigned to auto-provisioned OIDC users (user or admin)"`
}

type updateOIDCRequest struct {
	Body updateOIDCBody
}

type oidcConfigOutput struct {
	Body auth.OIDCConfig
}

type updateForwardAuthBody struct {
	Enabled           bool     `json:"enabled" doc:"Enable or disable trusted reverse-proxy forward-auth header authentication"`
	UserHeader        string   `json:"user_header,omitempty" maxLength:"80" doc:"HTTP header supplying the authenticated username (e.g. Remote-User)"`
	EmailHeader       string   `json:"email_header,omitempty" maxLength:"80" doc:"HTTP header supplying the authenticated email (e.g. Remote-Email)"`
	NameHeader        string   `json:"name_header,omitempty" maxLength:"80" doc:"Optional HTTP header supplying the display name (e.g. Remote-Name)"`
	TrustedProxyCIDRs []string `json:"trusted_proxy_cidrs" doc:"Explicit list of trusted proxy IPv4/IPv6 CIDRs"`
	AutoProvision     bool     `json:"auto_provision" doc:"Automatically create Homa users when a trusted forward-auth identity is unseen"`
	DefaultRole       string   `json:"default_role,omitempty" enum:",user,admin" doc:"Role assigned to auto-provisioned forward-auth users (user or admin)"`
}

type updateForwardAuthRequest struct {
	Body updateForwardAuthBody
}

type forwardAuthConfigOutput struct {
	Body auth.ForwardAuthConfig
}

type requestMetaKey struct{}
type principalKey struct{}

type requestMeta struct {
	remoteIP string
	isSecure bool
	headers  http.Header
}

func withRequestMeta(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := requestMeta{
			remoteIP: extractRemoteIP(r),
			isSecure: isSecureRequest(r),
			headers:  r.Header,
		}
		ctx := context.WithValue(r.Context(), requestMetaKey{}, meta)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getRequestMeta(ctx context.Context) requestMeta {
	if meta, ok := ctx.Value(requestMetaKey{}).(requestMeta); ok {
		return meta
	}
	return requestMeta{}
}

// PrincipalFromContext retrieves the authenticated principal attached by auth middleware.
func PrincipalFromContext(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(auth.Principal)
	return p, ok
}

func extractRemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func buildSessionCookie(token string, expiresAt time.Time, secure bool) http.Cookie {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func buildClearedSessionCookie(secure bool) http.Cookie {
	return http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func buildOIDCStateCookie(state string, expiresAt time.Time, secure bool) http.Cookie {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return http.Cookie{
		Name:     auth.OIDCStateCookieName,
		Value:    state,
		Path:     "/api/v1/auth/oidc/callback",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func buildClearedOIDCStateCookie(secure bool) http.Cookie {
	return http.Cookie{
		Name:     auth.OIDCStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/oidc/callback",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func buildOIDCRedirectURI(r *http.Request) string {
	scheme := "http"
	if isSecureRequest(r) {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/api/v1/auth/oidc/callback"
}

func writeOIDCError(w http.ResponseWriter, r *http.Request, status int, detail string) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/login?sso_error="+url.QueryEscape(detail), http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"title":  http.StatusText(status),
		"detail": detail,
	})
}

func protectedSecurity(scope string) []map[string][]string {
	bearerScopes := []string{}
	if scope != "" {
		bearerScopes = []string{scope}
	}
	return []map[string][]string{
		{"sessionCookie": {}},
		{"bearerAuth": bearerScopes},
	}
}

func authenticateHTTPRequest(ctx context.Context, authSvc *auth.Service, r *http.Request, requiredScope string) (auth.Principal, int, string) {
	if r == nil || authSvc == nil {
		return auth.Principal{}, http.StatusUnauthorized, "authentication required"
	}

	var (
		principal auth.Principal
		err       error
	)

	meta := getRequestMeta(ctx)
	remoteIP := meta.remoteIP
	if remoteIP == "" {
		remoteIP = extractRemoteIP(r)
	}

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader != "" {
		scheme, rawSecret, ok := strings.Cut(authHeader, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(rawSecret) == "" {
			return auth.Principal{}, http.StatusUnauthorized, "invalid bearer authorization header"
		}
		principal, err = authSvc.AuthenticateBearerToken(ctx, strings.TrimSpace(rawSecret), remoteIP)
		if err != nil {
			return auth.Principal{}, http.StatusUnauthorized, "invalid or revoked API token"
		}
	} else {
		authenticated := false
		if cookie, cookieErr := r.Cookie(auth.SessionCookieName); cookieErr == nil && strings.TrimSpace(cookie.Value) != "" {
			if p, sessErr := authSvc.AuthenticateSession(ctx, cookie.Value); sessErr == nil {
				principal = p
				authenticated = true
			}
		}

		if !authenticated {
			p, fwErr := authSvc.AuthenticateForwardAuth(ctx, remoteIP, r.Header)
			if fwErr != nil {
				return auth.Principal{}, http.StatusUnauthorized, "authentication required"
			}
			principal = p
		}
	}

	if !principal.HasScope(requiredScope) {
		return auth.Principal{}, http.StatusForbidden, "insufficient token scope"
	}
	return principal, http.StatusOK, ""
}

func requireAuthMiddleware(humaAPI huma.API, authSvc *auth.Service, requiredScope string) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, _ := humachi.Unwrap(ctx)
		principal, status, msg := authenticateHTTPRequest(ctx.Context(), authSvc, r, requiredScope)
		if status != http.StatusOK {
			if status == http.StatusUnauthorized {
				ctx.SetHeader("WWW-Authenticate", `Bearer realm="Homa"`)
			}
			_ = huma.WriteErr(humaAPI, ctx, status, msg)
			return
		}
		next(huma.WithValue(ctx, principalKey{}, principal))
	}
}

func registerAuthRoutes(router chi.Router, humaAPI huma.API, authSvc *auth.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-auth-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Summary:     "Get authentication status",
		Description: "Reports whether Homa has completed first-run setup, whether the caller holds a valid session or trusted forward-auth identity, and public OIDC SSO availability.",
		Tags:        []string{"Authentication"},
	}, func(ctx context.Context, input *authStatusInput) (*authStatusOutput, error) {
		meta := getRequestMeta(ctx)
		status, err := authSvc.Status(ctx, input.SessionCookie.Value, meta.remoteIP, meta.headers)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to inspect authentication status", err)
		}
		return &authStatusOutput{Body: status}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "bootstrap-admin",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/bootstrap",
		Summary:       "Create initial administrator account",
		Description:   "Initializes the first local administrator account on a fresh database and permanently locks setup.",
		Tags:          []string{"Authentication"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *bootstrapRequest) (*authSessionOutput, error) {
		meta := getRequestMeta(ctx)
		res, err := authSvc.Bootstrap(ctx, auth.BootstrapInput{
			Email:       input.Body.Email,
			DisplayName: input.Body.DisplayName,
			Password:    input.Body.Password,
			IPAddress:   meta.remoteIP,
			UserAgent:   input.UserAgent,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &authSessionOutput{
			SetCookie: buildSessionCookie(res.SessionToken, res.ExpiresAt, meta.isSecure),
		}
		out.Body.User = res.User
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Sign in with email and password",
		Description: "Authenticates a local account and establishes an HTTP-only session cookie.",
		Tags:        []string{"Authentication"},
	}, func(ctx context.Context, input *loginRequest) (*authSessionOutput, error) {
		meta := getRequestMeta(ctx)
		res, err := authSvc.Login(ctx, auth.LoginInput{
			Email:     input.Body.Email,
			Password:  input.Body.Password,
			IPAddress: meta.remoteIP,
			UserAgent: input.UserAgent,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}

		out := &authSessionOutput{
			SetCookie: buildSessionCookie(res.SessionToken, res.ExpiresAt, meta.isSecure),
		}
		out.Body.User = res.User
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/logout",
		Summary:       "Sign out current session",
		Description:   "Invalidates the active browser session in SQLite and clears the session cookie.",
		Tags:          []string{"Authentication"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *logoutInput) (*logoutOutput, error) {
		if err := authSvc.Logout(ctx, input.SessionCookie.Value); err != nil {
			return nil, huma.Error500InternalServerError("failed to invalidate session", err)
		}
		meta := getRequestMeta(ctx)
		return &logoutOutput{
			SetCookie: buildClearedSessionCookie(meta.isSecure),
		}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-current-principal",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current authenticated principal",
		Description: "Returns the authenticated user, authentication method, and effective scopes.",
		Tags:        []string{"Authentication"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*authMeOutput, error) {
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		return &authMeOutput{Body: principal}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-api-tokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/tokens",
		Summary:     "List API tokens",
		Description: "Lists API bearer tokens belonging to the authenticated user without exposing secrets.",
		Tags:        []string{"API Tokens"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, _ *struct{}) (*listAPITokensOutput, error) {
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		tokens, err := authSvc.ListAPITokens(ctx, principal.User.ID)
		if err != nil {
			return nil, mapAuthError(err)
		}
		out := &listAPITokensOutput{}
		out.Body.Tokens = tokens
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-api-token",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/tokens",
		Summary:       "Create API token",
		Description:   "Creates a named, scoped API bearer token and returns the raw secret exactly once.",
		Tags:          []string{"API Tokens"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeAdmin),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *createAPITokenRequest) (*createAPITokenOutput, error) {
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		created, err := authSvc.CreateAPIToken(ctx, principal.User.ID, auth.CreateAPITokenInput{
			Name:   input.Body.Name,
			Scopes: input.Body.Scopes,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}
		return &createAPITokenOutput{Body: created}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "revoke-api-token",
		Method:        http.MethodDelete,
		Path:          "/api/v1/auth/tokens/{id}",
		Summary:       "Revoke API token",
		Description:   "Permanently revokes an API bearer token so future requests using it are rejected.",
		Tags:          []string{"API Tokens"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeAdmin),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *revokeAPITokenInput) (*struct{}, error) {
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := authSvc.RevokeAPIToken(ctx, principal.User.ID, input.ID); err != nil {
			return nil, mapAuthError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-auth-settings",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/settings",
		Summary:     "Get SSO and Forward-Auth settings",
		Description: "Returns configured OIDC SSO provider settings (without secrets) and Forward-Auth proxy settings.",
		Tags:        []string{"Authentication"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, _ *struct{}) (*authSettingsOutput, error) {
		settings, err := authSvc.GetSettings(ctx)
		if err != nil {
			return nil, mapAuthError(err)
		}
		return &authSettingsOutput{Body: settings}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-oidc-settings",
		Method:      http.MethodPut,
		Path:        "/api/v1/auth/settings/oidc",
		Summary:     "Update OIDC SSO settings",
		Description: "Configures OpenID Connect provider settings and encrypts the write-only client secret at rest.",
		Tags:        []string{"Authentication"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *updateOIDCRequest) (*oidcConfigOutput, error) {
		updated, err := authSvc.UpdateOIDCConfig(ctx, auth.UpdateOIDCConfigInput{
			Enabled:           input.Body.Enabled,
			DisplayName:       input.Body.DisplayName,
			IssuerURL:         input.Body.IssuerURL,
			ClientID:          input.Body.ClientID,
			ClientSecret:      input.Body.ClientSecret,
			ClearClientSecret: input.Body.ClearClientSecret,
			Scopes:            input.Body.Scopes,
			AutoProvision:     input.Body.AutoProvision,
			DefaultRole:       input.Body.DefaultRole,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}
		return &oidcConfigOutput{Body: updated}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-forward-auth-settings",
		Method:      http.MethodPut,
		Path:        "/api/v1/auth/settings/forward-auth",
		Summary:     "Update Forward-Auth header settings",
		Description: "Configures reverse-proxy forward-auth identity headers and explicit trusted proxy CIDRs.",
		Tags:        []string{"Authentication"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *updateForwardAuthRequest) (*forwardAuthConfigOutput, error) {
		updated, err := authSvc.UpdateForwardAuthConfig(ctx, auth.UpdateForwardAuthConfigInput{
			Enabled:           input.Body.Enabled,
			UserHeader:        input.Body.UserHeader,
			EmailHeader:       input.Body.EmailHeader,
			NameHeader:        input.Body.NameHeader,
			TrustedProxyCIDRs: input.Body.TrustedProxyCIDRs,
			AutoProvision:     input.Body.AutoProvision,
			DefaultRole:       input.Body.DefaultRole,
		})
		if err != nil {
			return nil, mapAuthError(err)
		}
		return &forwardAuthConfigOutput{Body: updated}, nil
	})

	if router != nil {
		router.Get("/api/v1/auth/oidc/login", func(w http.ResponseWriter, r *http.Request) {
			meta := getRequestMeta(r.Context())
			redirectURI := buildOIDCRedirectURI(r)
			returnTo := r.URL.Query().Get("return_to")

			start, err := authSvc.StartOIDCLogin(r.Context(), redirectURI, returnTo)
			if err != nil {
				writeOIDCError(w, r, authErrorHTTPStatus(err), err.Error())
				return
			}

			stateCookie := buildOIDCStateCookie(start.State, start.ExpiresAt, meta.isSecure)
			http.SetCookie(w, &stateCookie)
			http.Redirect(w, r, start.AuthorizationURL, http.StatusFound)
		})

		router.Get("/api/v1/auth/oidc/callback", func(w http.ResponseWriter, r *http.Request) {
			meta := getRequestMeta(r.Context())
			clearedState := buildClearedOIDCStateCookie(meta.isSecure)
			http.SetCookie(w, &clearedState)

			if providerErr := strings.TrimSpace(r.URL.Query().Get("error")); providerErr != "" {
				desc := strings.TrimSpace(r.URL.Query().Get("error_description"))
				msg := "OIDC provider rejected sign-in: " + providerErr
				if desc != "" {
					msg += " (" + desc + ")"
				}
				writeOIDCError(w, r, http.StatusUnauthorized, msg)
				return
			}

			stateCookieVal := ""
			if c, err := r.Cookie(auth.OIDCStateCookieName); err == nil {
				stateCookieVal = c.Value
			}

			res, err := authSvc.CompleteOIDCLogin(r.Context(), auth.CompleteOIDCLoginInput{
				Code:        r.URL.Query().Get("code"),
				State:       r.URL.Query().Get("state"),
				StateCookie: stateCookieVal,
				IPAddress:   meta.remoteIP,
				UserAgent:   r.UserAgent(),
			})
			if err != nil {
				writeOIDCError(w, r, authErrorHTTPStatus(err), err.Error())
				return
			}

			sessionCookie := buildSessionCookie(res.Session.SessionToken, res.Session.ExpiresAt, meta.isSecure)
			http.SetCookie(w, &sessionCookie)
			http.Redirect(w, r, res.ReturnTo, http.StatusFound)
		})
	}
}

func authErrorHTTPStatus(err error) int {
	switch {
	case errors.Is(err, auth.ErrBootstrapLocked), errors.Is(err, auth.ErrOIDCDisabled):
		return http.StatusConflict
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrOIDCFailed):
		return http.StatusUnauthorized
	case errors.Is(err, auth.ErrForbidden), errors.Is(err, auth.ErrAutoProvisionDisabled):
		return http.StatusForbidden
	case errors.Is(err, auth.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, auth.ErrVaultUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, auth.ErrValidation):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

func mapAuthError(err error) error {
	status := authErrorHTTPStatus(err)
	if status == http.StatusInternalServerError {
		return huma.Error500InternalServerError("authentication operation failed", err)
	}
	return huma.NewError(status, err.Error())
}
