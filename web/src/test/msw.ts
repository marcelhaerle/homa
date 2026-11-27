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
export type InventorySubnet = components["schemas"]["Subnet"];
export type InventoryIPAllocation = components["schemas"]["IPAllocation"];
export type NodeIPAllocation = components["schemas"]["NodeIPAllocation"];
export type InventoryService = components["schemas"]["HostedService"];
export type NodeService = components["schemas"]["NodeService"];
export type InventoryDNSZone = components["schemas"]["DNSZone"];
export type InventoryDNSRecord = components["schemas"]["DNSRecord"];
export type LinkedDNSRecord = components["schemas"]["LinkedDNSRecord"];
export type InventoryProxyRoute = components["schemas"]["ReverseProxyRoute"];
export type LinkedProxyRoute = components["schemas"]["LinkedProxyRoute"];
export type GlobalSearchResult = components["schemas"]["GlobalSearchResult"];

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
  http.get("/api/v1/subnets", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/ip-allocations", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/services", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
      app_types: [],
    });
  }),
  http.get("/api/v1/dns/zones", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/dns/records", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/proxy-routes", () => {
    return HttpResponse.json({
      items: [],
      total: 0,
      page: 1,
      page_size: 25,
      total_pages: 0,
    });
  }),
  http.get("/api/v1/search", ({ request }) => {
    const url = new URL(request.url);
    return HttpResponse.json({
      query: url.searchParams.get("q") ?? "",
      total: 0,
      nodes: [],
      subnets: [],
      ip_allocations: [],
      services: [],
      dns_zones: [],
      dns_records: [],
      proxy_routes: [],
      tags: [],
    });
  }),
];

export const server = setupServer(...handlers);
