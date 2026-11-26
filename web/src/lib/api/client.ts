import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type SystemHealth = components["schemas"]["Health"];

export const apiClient = createClient<paths>({
  baseUrl:
    typeof window !== "undefined" && window.location.origin !== "null"
      ? window.location.origin
      : "",
  fetch: (...args) => globalThis.fetch(...args),
});

export async function fetchSystemHealth(): Promise<SystemHealth> {
  const { data, error } = await apiClient.GET("/api/v1/system/health");
  if (error || !data) {
    throw new Error(error?.detail ?? "Failed to fetch system health");
  }
  return data;
}
