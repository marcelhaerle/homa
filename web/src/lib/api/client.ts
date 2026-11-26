import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type SystemHealth = components["schemas"]["Health"];
export type AuthStatus = components["schemas"]["Status"];
export type AuthUser = components["schemas"]["User"];
export type BootstrapPayload = Omit<components["schemas"]["BootstrapBody"], "$schema">;
export type LoginPayload = Omit<components["schemas"]["LoginBody"], "$schema">;
export type APIToken = components["schemas"]["APIToken"];
export type CreatedAPIToken = components["schemas"]["CreatedAPIToken"];
export type CreateAPITokenPayload = Omit<components["schemas"]["CreateAPITokenBody"], "$schema">;

export const apiClient = createClient<paths>({
  baseUrl:
    typeof window !== "undefined" && window.location.origin !== "null"
      ? window.location.origin
      : "",
  credentials: "same-origin",
  fetch: (...args) => globalThis.fetch(...args),
});

const UNAUTHORIZED_IGNORED_PATHS = new Set([
  "/api/v1/auth/login",
  "/api/v1/auth/bootstrap",
  "/api/v1/auth/status",
]);

let unauthorizedHandler: (() => void) | null = null;

export function registerUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

apiClient.use({
  onResponse({ request, response }) {
    if (response.status === 401 && unauthorizedHandler) {
      const pathname = new URL(request.url, "http://localhost").pathname;
      if (!UNAUTHORIZED_IGNORED_PATHS.has(pathname)) {
        unauthorizedHandler();
      }
    }
    return response;
  },
});

function extractErrorMessage(
  error: components["schemas"]["ErrorModel"] | undefined,
  fallback: string,
): string {
  if (!error) {
    return fallback;
  }
  if (error.detail) {
    return error.detail;
  }
  if (error.errors && error.errors.length > 0 && error.errors[0]?.message) {
    return error.errors[0].message;
  }
  return error.title ?? fallback;
}

export async function fetchSystemHealth(): Promise<SystemHealth> {
  const { data, error } = await apiClient.GET("/api/v1/system/health");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to fetch system health"));
  }
  return data;
}

export async function fetchAuthStatus(): Promise<AuthStatus> {
  const { data, error } = await apiClient.GET("/api/v1/auth/status");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to check authentication status"));
  }
  return data;
}

export async function bootstrapAdmin(payload: BootstrapPayload): Promise<AuthUser> {
  const { data, error } = await apiClient.POST("/api/v1/auth/bootstrap", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create initial administrator"));
  }
  return data.user;
}

export async function loginWithPassword(payload: LoginPayload): Promise<AuthUser> {
  const { data, error } = await apiClient.POST("/api/v1/auth/login", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Sign in failed"));
  }
  return data.user;
}

export async function logoutSession(): Promise<void> {
  const { error } = await apiClient.POST("/api/v1/auth/logout");
  if (error) {
    throw new Error(extractErrorMessage(error, "Sign out failed"));
  }
}

export async function listAPITokens(): Promise<APIToken[]> {
  const { data, error } = await apiClient.GET("/api/v1/auth/tokens");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load API tokens"));
  }
  return data.tokens ?? [];
}

export async function createAPIToken(payload: CreateAPITokenPayload): Promise<CreatedAPIToken> {
  const { data, error } = await apiClient.POST("/api/v1/auth/tokens", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create API token"));
  }
  return data;
}

export async function revokeAPIToken(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/auth/tokens/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to revoke API token"));
  }
}
