import type { components } from "@/lib/api/schema";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

export type HealthResponse = components["schemas"]["Health"];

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
  http.get("/api/v1/system/health", () => {
    return HttpResponse.json(defaultHealthResponse);
  }),
];

export const server = setupServer(...handlers);
