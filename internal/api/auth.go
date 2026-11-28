package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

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

type requestMetaKey struct{}
type principalKey struct{}

type requestMeta struct {
	remoteIP string
	isSecure bool
}

func withRequestMeta(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := requestMeta{
			remoteIP: extractRemoteIP(r),
			isSecure: isSecureRequest(r),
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

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader != "" {
		scheme, rawSecret, ok := strings.Cut(authHeader, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(rawSecret) == "" {
			return auth.Principal{}, http.StatusUnauthorized, "invalid bearer authorization header"
		}
		meta := getRequestMeta(ctx)
		principal, err = authSvc.AuthenticateBearerToken(ctx, strings.TrimSpace(rawSecret), meta.remoteIP)
		if err != nil {
			return auth.Principal{}, http.StatusUnauthorized, "invalid or revoked API token"
		}
	} else {
		cookie, cookieErr := r.Cookie(auth.SessionCookieName)
		if cookieErr != nil || strings.TrimSpace(cookie.Value) == "" {
			return auth.Principal{}, http.StatusUnauthorized, "authentication required"
		}

		principal, err = authSvc.AuthenticateSession(ctx, cookie.Value)
		if err != nil {
			return auth.Principal{}, http.StatusUnauthorized, "authentication required"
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

func registerAuthRoutes(humaAPI huma.API, authSvc *auth.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-auth-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Summary:     "Get authentication status",
		Description: "Reports whether Homa has completed first-run setup and whether the caller holds a valid session.",
		Tags:        []string{"Authentication"},
	}, func(ctx context.Context, input *authStatusInput) (*authStatusOutput, error) {
		status, err := authSvc.Status(ctx, input.SessionCookie.Value)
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
}

func mapAuthError(err error) error {
	switch {
	case errors.Is(err, auth.ErrBootstrapLocked):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		return huma.Error401Unauthorized(err.Error())
	case errors.Is(err, auth.ErrUnauthorized):
		return huma.Error401Unauthorized(err.Error())
	case errors.Is(err, auth.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, auth.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, auth.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("authentication operation failed", err)
	}
}
