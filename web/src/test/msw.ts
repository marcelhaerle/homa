import type { components } from "@/lib/api/schema";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

export type HealthResponse = components["schemas"]["Health"];
export type AuthStatusResponse = components["schemas"]["Status"];
export type AuthUser = components["schemas"]["User"];
export type APIToken = components["schemas"]["APIToken"];
export type InventoryTag = components["schemas"]["Tag"];
export type InventoryNode = components["schemas"]["Node"];
export type InventoryNodeDetail = components["schemas"]["NodeDetail"];
export type InventoryNodeTreeItem = components["schemas"]["NodeTreeItem"];

export const defaultUser: AuthUser = {
  id: "user-1",
  email: "admin@homelab.local",
  display_name: "Lab Operator",
  role: "admin",
  auth_source: "local",
  created_at: "2026-11-26T17:00:00Z",
};

export const defaultAuthStatusResponse: AuthStatusResponse = {
  initialized: true,
  authenticated: true,
  user: defaultUser,
};

export const defaultHealthResponse: HealthResponse = {
  status: "ok",
  version: "0.1.0-test",
  timestamp: "2026-11-26T17:00:00Z",
  database: {
    status: "ok",
    driver: "sqlite",
    journal_mode: "wal",
    schema_version: 1,
  },
};

export const handlers = [
  http.get("/api/v1/auth/status", () => {
    return HttpResponse.json(defaultAuthStatusResponse);
  }),
  http.get("/api/v1/system/health", () => {
    return HttpResponse.json(defaultHealthResponse);
  }),
  http.get("/api/v1/auth/tokens", () => {
    return HttpResponse.json({ tokens: [] });
  }),
  http.get("/api/v1/tags", () => {
    return HttpResponse.json({ tags: [] });
  }),
  http.get("/api/v1/nodes", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/nodes/tree", () => {
    return HttpResponse.json({ roots: [] });
  }),
];

export const server = setupServer(...handlers);
