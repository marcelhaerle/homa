import type { MentionType } from "@/lib/wiki-mentions";
import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type SystemHealth = components["schemas"]["Health"];
export type AuthStatus = components["schemas"]["Status"];
export type AuthUser = components["schemas"]["User"];
export type OIDCStatus = components["schemas"]["OIDCStatus"];
export type AuthSettings = components["schemas"]["Settings"];
export type OIDCConfig = components["schemas"]["OIDCConfig"];
export type ForwardAuthConfig = components["schemas"]["ForwardAuthConfig"];
export type UpdateOIDCConfigPayload = Omit<components["schemas"]["UpdateOIDCBody"], "$schema">;
export type UpdateForwardAuthConfigPayload = Omit<
  components["schemas"]["UpdateForwardAuthBody"],
  "$schema"
>;
export type BootstrapPayload = Omit<components["schemas"]["BootstrapBody"], "$schema">;
export type LoginPayload = Omit<components["schemas"]["LoginBody"], "$schema">;
export type APIToken = components["schemas"]["APIToken"];
export type CreatedAPIToken = components["schemas"]["CreatedAPIToken"];
export type CreateAPITokenPayload = Omit<components["schemas"]["CreateAPITokenBody"], "$schema">;
export type InventoryTag = components["schemas"]["Tag"];
export type CreateTagPayload = Omit<components["schemas"]["CreateTagBody"], "$schema">;
export type UpdateTagPayload = Omit<components["schemas"]["UpdateTagBody"], "$schema">;
export type InventoryNode = components["schemas"]["Node"];
export type InventoryNodeRef = components["schemas"]["NodeRef"];
export type InventoryNodeDetail = components["schemas"]["NodeDetail"];
export type InventoryNodeTreeItem = components["schemas"]["NodeTreeItem"];
export type NodeListResult = components["schemas"]["NodeListResult"];
export type CreateNodePayload = Omit<components["schemas"]["CreateNodeBody"], "$schema">;
export type UpdateNodePayload = Omit<components["schemas"]["UpdateNodeBody"], "$schema">;
export type ListNodesQuery = NonNullable<paths["/api/v1/nodes"]["get"]["parameters"]["query"]>;
export type InventorySubnet = components["schemas"]["Subnet"];
export type SubnetUtilization = components["schemas"]["SubnetUtilization"];
export type SubnetListResult = components["schemas"]["SubnetListResult"];
export type CreateSubnetPayload = Omit<components["schemas"]["CreateSubnetBody"], "$schema">;
export type UpdateSubnetPayload = Omit<components["schemas"]["UpdateSubnetBody"], "$schema">;
export type ListSubnetsQuery = NonNullable<paths["/api/v1/subnets"]["get"]["parameters"]["query"]>;
export type NextAvailableIP = components["schemas"]["NextAvailableIP"];
export type InventoryIPAllocation = components["schemas"]["IPAllocation"];
export type IPAllocationService = components["schemas"]["IPAllocationService"];
export type NodeIPAllocation = components["schemas"]["NodeIPAllocation"];
export type IPAllocationListResult = components["schemas"]["IPAllocationListResult"];
export type CreateIPAllocationPayload = Omit<
  components["schemas"]["CreateIPAllocationBody"],
  "$schema"
>;
export type UpdateIPAllocationPayload = Omit<
  components["schemas"]["UpdateIPAllocationBody"],
  "$schema"
>;
export type ListIPAllocationsQuery = NonNullable<
  paths["/api/v1/ip-allocations"]["get"]["parameters"]["query"]
>;
export type InventoryService = components["schemas"]["HostedService"];
export type NodeService = components["schemas"]["NodeService"];
export type ServiceListResult = components["schemas"]["ServiceListResult"];
export type CreateServicePayload = Omit<components["schemas"]["CreateServiceBody"], "$schema">;
export type UpdateServicePayload = Omit<components["schemas"]["UpdateServiceBody"], "$schema">;
export type ListServicesQuery = NonNullable<
  paths["/api/v1/services"]["get"]["parameters"]["query"]
>;
export type InventoryDNSZone = components["schemas"]["DNSZone"];
export type DNSZoneListResult = components["schemas"]["DNSZoneListResult"];
export type CreateDNSZonePayload = Omit<components["schemas"]["CreateDNSZoneBody"], "$schema">;
export type UpdateDNSZonePayload = Omit<components["schemas"]["UpdateDNSZoneBody"], "$schema">;
export type ListDNSZonesQuery = NonNullable<
  paths["/api/v1/dns/zones"]["get"]["parameters"]["query"]
>;
export type InventoryDNSRecord = components["schemas"]["DNSRecord"];
export type LinkedDNSRecord = components["schemas"]["LinkedDNSRecord"];
export type DNSRecordListResult = components["schemas"]["DNSRecordListResult"];
export type CreateDNSRecordPayload = Omit<components["schemas"]["CreateDNSRecordBody"], "$schema">;
export type UpdateDNSRecordPayload = Omit<components["schemas"]["UpdateDNSRecordBody"], "$schema">;
export type ListDNSRecordsQuery = NonNullable<
  paths["/api/v1/dns/records"]["get"]["parameters"]["query"]
>;
export type InventoryProxyRoute = components["schemas"]["ReverseProxyRoute"];
export type LinkedProxyRoute = components["schemas"]["LinkedProxyRoute"];
export type ProxyRouteListResult = components["schemas"]["ReverseProxyRouteListResult"];
export type CreateProxyRoutePayload = Omit<
  components["schemas"]["CreateProxyRouteBody"],
  "$schema"
>;
export type UpdateProxyRoutePayload = Omit<
  components["schemas"]["UpdateProxyRouteBody"],
  "$schema"
>;
export type ListProxyRoutesQuery = NonNullable<
  paths["/api/v1/proxy-routes"]["get"]["parameters"]["query"]
>;
export type GlobalSearchResult = components["schemas"]["GlobalSearchResult"];
export type SearchNodeHit = components["schemas"]["SearchNodeHit"];
export type SearchSubnetHit = components["schemas"]["SearchSubnetHit"];
export type SearchIPAllocationHit = components["schemas"]["SearchIPAllocationHit"];
export type SearchServiceHit = components["schemas"]["SearchServiceHit"];
export type SearchDNSZoneHit = components["schemas"]["SearchDNSZoneHit"];
export type SearchDNSRecordHit = components["schemas"]["SearchDNSRecordHit"];
export type SearchProxyRouteHit = components["schemas"]["SearchReverseProxyRouteHit"];
export type SearchTagHit = components["schemas"]["SearchTagHit"];
export type AutomationProvider = components["schemas"]["ProviderDescriptor"];
export type AutomationProvidersResponse = components["schemas"]["ProvidersResponse"];
export type AutomationTarget = components["schemas"]["Target"];
export type AutomationSecretStatus = components["schemas"]["SecretStatus"];
export type AutomationTargetListResult = components["schemas"]["TargetListResult"];
export type CreateAutomationTargetPayload = Omit<
  components["schemas"]["CreateAutomationTargetBody"],
  "$schema"
>;
export type UpdateAutomationTargetPayload = Omit<
  components["schemas"]["UpdateAutomationTargetBody"],
  "$schema"
>;
export type ListAutomationTargetsQuery = NonNullable<
  paths["/api/v1/automation/targets"]["get"]["parameters"]["query"]
>;
export type ConnectionTestResult = components["schemas"]["ConnectionTestResult"];
export type AutomationPlan = components["schemas"]["Plan"];
export type AutomationPlanListResult = components["schemas"]["PlanListResult"];
export type PlanResult = components["schemas"]["PlanResult"];
export type PlanSummary = components["schemas"]["PlanSummary"];
export type WikiPage = components["schemas"]["Page"];
export type WikiPageBreadcrumb = components["schemas"]["PageBreadcrumb"];
export type WikiPageEditor = components["schemas"]["PageEditor"];
export type WikiPageTag = components["schemas"]["PageTag"];
export type WikiPageSummary = components["schemas"]["PageSummary"];
export type WikiPageTreeItem = components["schemas"]["PageTreeItem"];
export type WikiResolvedMention = components["schemas"]["ResolvedMention"];
export type WikiMentionSearchResult = components["schemas"]["MentionSearchResult"];
export type WikiSearchHit = components["schemas"]["SearchHit"];
export type WikiSearchResponse = components["schemas"]["WikiSearchResponse"];
export type SearchWikiPageHit = components["schemas"]["SearchWikiPageHit"];
export type CreateWikiPagePayload = Omit<components["schemas"]["CreateWikiPageBody"], "$schema">;
export type UpdateWikiPagePayload = Omit<components["schemas"]["UpdateWikiPageBody"], "$schema">;
export type MoveWikiPagePayload = Omit<components["schemas"]["MoveWikiPageBody"], "$schema">;
export type ResourceChange = components["schemas"]["ResourceChange"];
export type ApplyResult = components["schemas"]["ApplyResult"];
export type ListAutomationPlansQuery = NonNullable<
  paths["/api/v1/automation/targets/{id}/plans"]["get"]["parameters"]["query"]
>;
export type JobRun = components["schemas"]["JobRun"];
export type JobLogEntry = components["schemas"]["JobLogEntry"];
export type JobRunDetail = components["schemas"]["JobRunDetail"];
export type JobRunListResult = components["schemas"]["JobRunListResult"];
export type ScanProviderDescriptor = components["schemas"]["ScanProviderDescriptor"];
export type PortPreset = components["schemas"]["PortPreset"];
export type ScanSubnetSummary = components["schemas"]["ScanSubnetSummary"];
export type ScanProfile = components["schemas"]["ScanProfile"];
export type ScanRun = components["schemas"]["ScanRun"];
export type ScanFinding = components["schemas"]["ScanFinding"];
export type DiscoveredPort = components["schemas"]["DiscoveredPort"];
export type TLSInfo = components["schemas"]["TLSInfo"];
export type HTTPInfo = components["schemas"]["HTTPInfo"];
export type AppFingerprint = components["schemas"]["AppFingerprint"];
export type ScanRunDetail = components["schemas"]["ScanRunDetail"];
export type ScanRunListResult = components["schemas"]["ScanRunListResult"];
export type TriggerScanResult = components["schemas"]["TriggerScanResult"];
export type CreateScanProfilePayload = Omit<
  components["schemas"]["CreateScanProfileBody"],
  "$schema"
>;
export type UpdateScanProfilePayload = Omit<
  components["schemas"]["UpdateScanProfileBody"],
  "$schema"
>;
export type ListScanRunsQuery = NonNullable<
  paths["/api/v1/discovery/runs"]["get"]["parameters"]["query"]
>;
export type InboxItem = components["schemas"]["InboxItem"];
export type InboxCounts = components["schemas"]["InboxCounts"];
export type InboxListResult = components["schemas"]["InboxListResult"];
export type ListDiscoveryInboxQuery = NonNullable<
  paths["/api/v1/discovery/inbox"]["get"]["parameters"]["query"]
>;
export type PromoteInboxPayload = Omit<components["schemas"]["PromoteInboxBody"], "$schema">;
export type PromoteInboxResult = components["schemas"]["PromoteInboxResult"];
export type MergeInboxPayload = Omit<components["schemas"]["MergeInboxBody"], "$schema">;
export type MergeInboxResult = components["schemas"]["MergeInboxResult"];
export type IgnoreInboxPayload = Omit<components["schemas"]["IgnoreInboxBody"], "$schema">;
export type ActiveJobsSummary = components["schemas"]["ActiveJobsSummary"];
export type JobSchedule = components["schemas"]["JobSchedule"];
export type ListJobsQuery = NonNullable<paths["/api/v1/jobs"]["get"]["parameters"]["query"]>;
export type EnqueueJobPayload = Omit<components["schemas"]["EnqueueJobBody"], "$schema">;
export type CreateJobSchedulePayload = Omit<
  components["schemas"]["CreateJobScheduleBody"],
  "$schema"
>;
export type UpdateJobSchedulePayload = Omit<
  components["schemas"]["UpdateJobScheduleBody"],
  "$schema"
>;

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

export async function fetchAuthSettings(): Promise<AuthSettings> {
  const { data, error } = await apiClient.GET("/api/v1/auth/settings");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load authentication settings"));
  }
  return data;
}

export async function updateOIDCSettings(payload: UpdateOIDCConfigPayload): Promise<OIDCConfig> {
  const { data, error } = await apiClient.PUT("/api/v1/auth/settings/oidc", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to save OIDC settings"));
  }
  return data;
}

export async function updateForwardAuthSettings(
  payload: UpdateForwardAuthConfigPayload,
): Promise<ForwardAuthConfig> {
  const { data, error } = await apiClient.PUT("/api/v1/auth/settings/forward-auth", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to save Forward-Auth settings"));
  }
  return data;
}

export async function listTags(): Promise<InventoryTag[]> {
  const { data, error } = await apiClient.GET("/api/v1/tags");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load tags"));
  }
  return data.tags ?? [];
}

export async function createTag(payload: CreateTagPayload): Promise<InventoryTag> {
  const { data, error } = await apiClient.POST("/api/v1/tags", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create tag"));
  }
  return data;
}

export async function updateTag(id: string, payload: UpdateTagPayload): Promise<InventoryTag> {
  const { data, error } = await apiClient.PATCH("/api/v1/tags/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update tag"));
  }
  return data;
}

export async function deleteTag(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/tags/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete tag"));
  }
}

export async function listNodes(query: ListNodesQuery = {}): Promise<NodeListResult> {
  const { data, error } = await apiClient.GET("/api/v1/nodes", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load nodes"));
  }
  return data;
}

export async function getNodesTree(): Promise<InventoryNodeTreeItem[]> {
  const { data, error } = await apiClient.GET("/api/v1/nodes/tree");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load node hierarchy"));
  }
  return data.roots ?? [];
}

export async function getNodeDetail(id: string): Promise<InventoryNodeDetail> {
  const { data, error } = await apiClient.GET("/api/v1/nodes/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load node details"));
  }
  return data;
}

export async function createNode(payload: CreateNodePayload): Promise<InventoryNodeDetail> {
  const { data, error } = await apiClient.POST("/api/v1/nodes", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create node"));
  }
  return data;
}

export async function updateNode(
  id: string,
  payload: UpdateNodePayload,
): Promise<InventoryNodeDetail> {
  const { data, error } = await apiClient.PATCH("/api/v1/nodes/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update node"));
  }
  return data;
}

export async function deleteNode(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/nodes/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete node"));
  }
}

export async function listSubnets(query: ListSubnetsQuery = {}): Promise<SubnetListResult> {
  const { data, error } = await apiClient.GET("/api/v1/subnets", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load subnets"));
  }
  return data;
}

export async function getSubnetDetail(id: string): Promise<InventorySubnet> {
  const { data, error } = await apiClient.GET("/api/v1/subnets/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load subnet details"));
  }
  return data;
}

export async function createSubnet(payload: CreateSubnetPayload): Promise<InventorySubnet> {
  const { data, error } = await apiClient.POST("/api/v1/subnets", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create subnet"));
  }
  return data;
}

export async function updateSubnet(
  id: string,
  payload: UpdateSubnetPayload,
): Promise<InventorySubnet> {
  const { data, error } = await apiClient.PATCH("/api/v1/subnets/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update subnet"));
  }
  return data;
}

export async function deleteSubnet(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/subnets/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete subnet"));
  }
}

export async function getNextAvailableIP(subnetId: string): Promise<NextAvailableIP> {
  const { data, error } = await apiClient.GET("/api/v1/subnets/{id}/next-ip", {
    params: { path: { id: subnetId } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to suggest next available IP"));
  }
  return data;
}

export async function listIPAllocations(
  query: ListIPAllocationsQuery = {},
): Promise<IPAllocationListResult> {
  const { data, error } = await apiClient.GET("/api/v1/ip-allocations", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load IP allocations"));
  }
  return data;
}

export async function getIPAllocationDetail(id: string): Promise<InventoryIPAllocation> {
  const { data, error } = await apiClient.GET("/api/v1/ip-allocations/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load IP allocation details"));
  }
  return data;
}

export async function createIPAllocation(
  payload: CreateIPAllocationPayload,
): Promise<InventoryIPAllocation> {
  const { data, error } = await apiClient.POST("/api/v1/ip-allocations", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create IP allocation"));
  }
  return data;
}

export async function updateIPAllocation(
  id: string,
  payload: UpdateIPAllocationPayload,
): Promise<InventoryIPAllocation> {
  const { data, error } = await apiClient.PATCH("/api/v1/ip-allocations/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update IP allocation"));
  }
  return data;
}

export async function deleteIPAllocation(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/ip-allocations/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete IP allocation"));
  }
}

export async function listServices(query: ListServicesQuery = {}): Promise<ServiceListResult> {
  const { data, error } = await apiClient.GET("/api/v1/services", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load services"));
  }
  return data;
}

export async function getServiceDetail(id: string): Promise<InventoryService> {
  const { data, error } = await apiClient.GET("/api/v1/services/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load service details"));
  }
  return data;
}

export async function createService(payload: CreateServicePayload): Promise<InventoryService> {
  const { data, error } = await apiClient.POST("/api/v1/services", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create service"));
  }
  return data;
}

export async function updateService(
  id: string,
  payload: UpdateServicePayload,
): Promise<InventoryService> {
  const { data, error } = await apiClient.PATCH("/api/v1/services/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update service"));
  }
  return data;
}

export async function deleteService(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/services/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete service"));
  }
}

export async function listDNSZones(query: ListDNSZonesQuery = {}): Promise<DNSZoneListResult> {
  const { data, error } = await apiClient.GET("/api/v1/dns/zones", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load DNS zones"));
  }
  return data;
}

export async function getDNSZoneDetail(id: string): Promise<InventoryDNSZone> {
  const { data, error } = await apiClient.GET("/api/v1/dns/zones/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load DNS zone details"));
  }
  return data;
}

export async function createDNSZone(payload: CreateDNSZonePayload): Promise<InventoryDNSZone> {
  const { data, error } = await apiClient.POST("/api/v1/dns/zones", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create DNS zone"));
  }
  return data;
}

export async function updateDNSZone(
  id: string,
  payload: UpdateDNSZonePayload,
): Promise<InventoryDNSZone> {
  const { data, error } = await apiClient.PATCH("/api/v1/dns/zones/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update DNS zone"));
  }
  return data;
}

export async function deleteDNSZone(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/dns/zones/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete DNS zone"));
  }
}

export async function listDNSRecords(
  query: ListDNSRecordsQuery = {},
): Promise<DNSRecordListResult> {
  const { data, error } = await apiClient.GET("/api/v1/dns/records", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load DNS records"));
  }
  return data;
}

export async function getDNSRecord(id: string): Promise<InventoryDNSRecord> {
  const { data, error } = await apiClient.GET("/api/v1/dns/records/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load DNS record"));
  }
  return data;
}

export async function createDNSRecord(
  payload: CreateDNSRecordPayload,
): Promise<InventoryDNSRecord> {
  const { data, error } = await apiClient.POST("/api/v1/dns/records", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create DNS record"));
  }
  return data;
}

export async function updateDNSRecord(
  id: string,
  payload: UpdateDNSRecordPayload,
): Promise<InventoryDNSRecord> {
  const { data, error } = await apiClient.PATCH("/api/v1/dns/records/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update DNS record"));
  }
  return data;
}

export async function acknowledgeDNSRecord(id: string): Promise<InventoryDNSRecord> {
  const { data, error } = await apiClient.POST("/api/v1/dns/records/{id}/acknowledge", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to acknowledge DNS record IP change"));
  }
  return data;
}

export async function deleteDNSRecord(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/dns/records/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete DNS record"));
  }
}

export async function listProxyRoutes(
  query: ListProxyRoutesQuery = {},
): Promise<ProxyRouteListResult> {
  const { data, error } = await apiClient.GET("/api/v1/proxy-routes", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load reverse proxy routes"));
  }
  return data;
}

export async function getProxyRoute(id: string): Promise<InventoryProxyRoute> {
  const { data, error } = await apiClient.GET("/api/v1/proxy-routes/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load reverse proxy route"));
  }
  return data;
}

export async function createProxyRoute(
  payload: CreateProxyRoutePayload,
): Promise<InventoryProxyRoute> {
  const { data, error } = await apiClient.POST("/api/v1/proxy-routes", { body: payload });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create reverse proxy route"));
  }
  return data;
}

export async function updateProxyRoute(
  id: string,
  payload: UpdateProxyRoutePayload,
): Promise<InventoryProxyRoute> {
  const { data, error } = await apiClient.PATCH("/api/v1/proxy-routes/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update reverse proxy route"));
  }
  return data;
}

export async function deleteProxyRoute(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/proxy-routes/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete reverse proxy route"));
  }
}

export async function globalSearch(q: string, limit = 5): Promise<GlobalSearchResult> {
  const { data, error } = await apiClient.GET("/api/v1/search", {
    params: { query: { q, limit } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Search failed"));
  }
  return data;
}

export async function listAutomationProviders(): Promise<AutomationProvidersResponse> {
  const { data, error } = await apiClient.GET("/api/v1/automation/providers");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load automation providers"));
  }
  return data;
}

export async function listAutomationTargets(
  query: ListAutomationTargetsQuery = {},
): Promise<AutomationTargetListResult> {
  const { data, error } = await apiClient.GET("/api/v1/automation/targets", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load automation targets"));
  }
  return data;
}

export async function getAutomationTarget(id: string): Promise<AutomationTarget> {
  const { data, error } = await apiClient.GET("/api/v1/automation/targets/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load automation target"));
  }
  return data;
}

export async function createAutomationTarget(
  payload: CreateAutomationTargetPayload,
): Promise<AutomationTarget> {
  const { data, error } = await apiClient.POST("/api/v1/automation/targets", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create automation target"));
  }
  return data;
}

export async function updateAutomationTarget(
  id: string,
  payload: UpdateAutomationTargetPayload,
): Promise<AutomationTarget> {
  const { data, error } = await apiClient.PATCH("/api/v1/automation/targets/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update automation target"));
  }
  return data;
}

export async function deleteAutomationTarget(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/automation/targets/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete automation target"));
  }
}

export class APIError extends Error {
  readonly status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "APIError";
    this.status = status;
  }
}

export async function testAutomationTargetConnection(id: string): Promise<ConnectionTestResult> {
  const { data, error } = await apiClient.POST("/api/v1/automation/targets/{id}/test", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to test automation target connection"));
  }
  return data;
}

export async function triggerAutomationPlan(targetId: string): Promise<JobRun> {
  const { data, error, response } = await apiClient.POST("/api/v1/automation/targets/{id}/plan", {
    params: { path: { id: targetId } },
  });
  if (error || !data) {
    throw new APIError(
      extractErrorMessage(error, "Failed to start Plan job"),
      response?.status ?? 500,
    );
  }
  return data;
}

export async function listAutomationPlans(
  targetId: string,
  query: ListAutomationPlansQuery = {},
): Promise<AutomationPlanListResult> {
  const { data, error } = await apiClient.GET("/api/v1/automation/targets/{id}/plans", {
    params: { path: { id: targetId }, query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load automation plans"));
  }
  return data;
}

export async function getAutomationPlan(planId: string): Promise<AutomationPlan> {
  const { data, error } = await apiClient.GET("/api/v1/automation/plans/{planId}", {
    params: { path: { planId } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load automation plan"));
  }
  return data;
}

export async function applyAutomationPlan(planId: string): Promise<JobRun> {
  const { data, error, response } = await apiClient.POST(
    "/api/v1/automation/plans/{planId}/apply",
    {
      params: { path: { planId } },
    },
  );
  if (error || !data) {
    throw new APIError(
      extractErrorMessage(error, "Failed to apply automation plan"),
      response?.status ?? 500,
    );
  }
  return data;
}

export async function listJobs(query: ListJobsQuery = {}): Promise<JobRunListResult> {
  const { data, error } = await apiClient.GET("/api/v1/jobs", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load job history"));
  }
  return data;
}

export async function getActiveJobsSummary(): Promise<ActiveJobsSummary> {
  const { data, error } = await apiClient.GET("/api/v1/jobs/active");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load active jobs summary"));
  }
  return data;
}

export async function getJobDetail(id: string, afterLogId?: number): Promise<JobRunDetail> {
  const { data, error } = await apiClient.GET("/api/v1/jobs/{id}", {
    params: {
      path: { id },
      query: afterLogId ? { after_log_id: afterLogId } : undefined,
    },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load job run details"));
  }
  return data;
}

export async function enqueueJob(payload: EnqueueJobPayload): Promise<JobRun> {
  const { data, error } = await apiClient.POST("/api/v1/jobs", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to enqueue job"));
  }
  return data;
}

export async function listJobSchedules(): Promise<JobSchedule[]> {
  const { data, error } = await apiClient.GET("/api/v1/jobs/schedules");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load job schedules"));
  }
  return data.schedules ?? [];
}

export async function createJobSchedule(payload: CreateJobSchedulePayload): Promise<JobSchedule> {
  const { data, error } = await apiClient.POST("/api/v1/jobs/schedules", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create job schedule"));
  }
  return data;
}

export async function updateJobSchedule(
  id: string,
  payload: UpdateJobSchedulePayload,
): Promise<JobSchedule> {
  const { data, error } = await apiClient.PATCH("/api/v1/jobs/schedules/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update job schedule"));
  }
  return data;
}

export async function deleteJobSchedule(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/jobs/schedules/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete job schedule"));
  }
}

export async function listDiscoveryProviders(): Promise<ScanProviderDescriptor[]> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/providers");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load discovery providers"));
  }
  return data.providers ?? [];
}

export async function listScanProfiles(): Promise<ScanProfile[]> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/profiles");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load scan profiles"));
  }
  return data.profiles ?? [];
}

export async function createScanProfile(payload: CreateScanProfilePayload): Promise<ScanProfile> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/profiles", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create scan profile"));
  }
  return data;
}

export async function updateScanProfile(
  id: string,
  payload: UpdateScanProfilePayload,
): Promise<ScanProfile> {
  const { data, error } = await apiClient.PATCH("/api/v1/discovery/profiles/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update scan profile"));
  }
  return data;
}

export async function deleteScanProfile(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/discovery/profiles/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete scan profile"));
  }
}

export async function triggerScanProfile(id: string): Promise<TriggerScanResult> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/profiles/{id}/run", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to trigger network scan"));
  }
  return data;
}

export async function listScanRuns(query?: ListScanRunsQuery): Promise<ScanRunListResult> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/runs", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load scan runs"));
  }
  return data;
}

export async function getScanRunDetail(id: string): Promise<ScanRunDetail> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/runs/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load scan run details"));
  }
  return data;
}

export async function listDiscoveryInbox(
  query?: ListDiscoveryInboxQuery,
): Promise<InboxListResult> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/inbox", {
    params: { query },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load Discovery Inbox"));
  }
  return data;
}

export async function getDiscoveryInboxSummary(): Promise<InboxCounts> {
  const { data, error } = await apiClient.GET("/api/v1/discovery/inbox/summary");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load Discovery Inbox summary"));
  }
  return data;
}

export async function promoteDiscoveryInboxItem(
  id: string,
  payload: PromoteInboxPayload,
): Promise<PromoteInboxResult> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/inbox/{id}/promote", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to promote Discovery Inbox item"));
  }
  return data;
}

export async function mergeDiscoveryInboxItem(
  id: string,
  payload: MergeInboxPayload,
): Promise<MergeInboxResult> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/inbox/{id}/merge", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to merge Discovery Inbox item"));
  }
  return data;
}

export async function ignoreDiscoveryInboxItem(
  id: string,
  payload?: IgnoreInboxPayload,
): Promise<InboxItem> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/inbox/{id}/ignore", {
    params: { path: { id } },
    body: payload ?? {},
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to ignore Discovery Inbox item"));
  }
  return data;
}

export async function unignoreDiscoveryInboxItem(id: string): Promise<InboxItem> {
  const { data, error } = await apiClient.POST("/api/v1/discovery/inbox/{id}/unignore", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to restore Discovery Inbox item"));
  }
  return data;
}

// --- Outgoing Webhooks & Operational Dashboard ---

export type Webhook = components["schemas"]["Webhook"];
export type WebhookListResponse = components["schemas"]["WebhookListResponse"];
export type CreateWebhookPayload = components["schemas"]["CreateWebhookBody"];
export type UpdateWebhookPayload = components["schemas"]["UpdateWebhookBody"];
export type WebhookDelivery = components["schemas"]["WebhookDelivery"];
export type WebhookDeliveryListResult = components["schemas"]["WebhookDeliveryListResult"];

export type DashboardSummary = components["schemas"]["DashboardSummary"];
export type DashboardChecksSummary = components["schemas"]["DashboardChecksSummary"];
export type DashboardUnhealthyCheck = components["schemas"]["DashboardUnhealthyCheck"];
export type EntityHealthCounts = components["schemas"]["EntityHealthCounts"];
export type SubnetUtilizationSummary = components["schemas"]["SubnetUtilizationSummary"];
export type DashboardDiscoverySummary = components["schemas"]["DashboardDiscoverySummary"];
export type DashboardLastScan = components["schemas"]["DashboardLastScan"];
export type DashboardAutomationSummary = components["schemas"]["DashboardAutomationSummary"];
export type DashboardAutomationTarget = components["schemas"]["DashboardAutomationTarget"];

export async function listWebhooks(): Promise<WebhookListResponse> {
  const { data, error } = await apiClient.GET("/api/v1/webhooks");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load outgoing webhooks"));
  }
  return {
    ...data,
    webhooks: data.webhooks ?? [],
  };
}

export async function createWebhook(payload: CreateWebhookPayload): Promise<Webhook> {
  const { data, error } = await apiClient.POST("/api/v1/webhooks", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create outgoing webhook"));
  }
  return data;
}

export async function updateWebhook(id: string, payload: UpdateWebhookPayload): Promise<Webhook> {
  const { data, error } = await apiClient.PATCH("/api/v1/webhooks/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update outgoing webhook"));
  }
  return data;
}

export async function deleteWebhook(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/webhooks/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete outgoing webhook"));
  }
}

export async function testWebhook(id: string): Promise<WebhookDelivery> {
  const { data, error } = await apiClient.POST("/api/v1/webhooks/{id}/test", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to test-fire outgoing webhook"));
  }
  return data;
}

export async function listWebhookDeliveries(
  id: string,
  page = 1,
  pageSize = 20,
): Promise<WebhookDeliveryListResult> {
  const { data, error } = await apiClient.GET("/api/v1/webhooks/{id}/deliveries", {
    params: {
      path: { id },
      query: { page, page_size: pageSize },
    },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load webhook delivery history"));
  }
  return {
    ...data,
    items: data.items ?? [],
  };
}

export async function getDashboardSummary(): Promise<DashboardSummary> {
  const { data, error } = await apiClient.GET("/api/v1/dashboard/summary");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load operational dashboard summary"));
  }
  return {
    ...data,
    checks: {
      total: data.checks?.total ?? 0,
      healthy: data.checks?.healthy ?? 0,
      unhealthy: data.checks?.unhealthy ?? 0,
      paused: data.checks?.paused ?? 0,
      unknown: data.checks?.unknown ?? 0,
      unhealthy_checks: data.checks?.unhealthy_checks ?? [],
    },
    subnets: data.subnets ?? [],
    recent_jobs: data.recent_jobs ?? [],
    automation: {
      ...data.automation,
      targets: data.automation.targets ?? [],
    },
    active_jobs: {
      ...data.active_jobs,
      active_runs: data.active_jobs.active_runs ?? [],
    },
  };
}

function normalizeWikiTreeItems(items: WikiPageTreeItem[] | null | undefined): WikiPageTreeItem[] {
  return (items ?? []).map((item) => ({
    ...item,
    tags: item.tags ?? [],
    children: normalizeWikiTreeItems(item.children),
  }));
}

function normalizeWikiPage(page: WikiPage): WikiPage {
  return {
    ...page,
    breadcrumbs: page.breadcrumbs ?? [],
    tags: page.tags ?? [],
    mentions: page.mentions ?? [],
  };
}

export async function getWikiTree(tagIds?: string[]): Promise<WikiPageTreeItem[]> {
  const cleanedTagIds = (tagIds ?? []).filter(Boolean);
  const { data, error } = await apiClient.GET("/api/v1/wiki/pages/tree", {
    params: {
      query: cleanedTagIds.length > 0 ? { tag_id: cleanedTagIds } : undefined,
    },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load wiki page tree"));
  }
  return normalizeWikiTreeItems(data.roots);
}

export async function listRecentWikiPages(
  limit = 10,
  tagIds?: string[],
): Promise<WikiPageSummary[]> {
  const cleanedTagIds = (tagIds ?? []).filter(Boolean);
  const { data, error } = await apiClient.GET("/api/v1/wiki/pages/recent", {
    params: {
      query: {
        limit,
        ...(cleanedTagIds.length > 0 ? { tag_id: cleanedTagIds } : {}),
      },
    },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load recently updated wiki pages"));
  }
  return (data.pages ?? []).map((page) => ({
    ...page,
    tags: page.tags ?? [],
  }));
}

export async function getWikiPageByPath(pagePath: string): Promise<WikiPage | null> {
  const { data, error, response } = await apiClient.GET("/api/v1/wiki/pages/by-path", {
    params: { query: { path: pagePath } },
  });
  if (response?.status === 404) {
    return null;
  }
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load wiki page"));
  }
  return normalizeWikiPage(data);
}

export async function getWikiPageById(id: string): Promise<WikiPage> {
  const { data, error } = await apiClient.GET("/api/v1/wiki/pages/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load wiki page"));
  }
  return normalizeWikiPage(data);
}

export async function createWikiPage(payload: CreateWikiPagePayload): Promise<WikiPage> {
  const { data, error } = await apiClient.POST("/api/v1/wiki/pages", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create wiki page"));
  }
  return normalizeWikiPage(data);
}

export class WikiEditConflictError extends Error {
  readonly currentPage: WikiPage;

  constructor(message: string, currentPage: WikiPage) {
    super(message);
    this.name = "WikiEditConflictError";
    this.currentPage = currentPage;
  }
}

function extractWikiEditConflict(
  error: unknown,
): { message: string; currentPage: WikiPage } | null {
  if (!error || typeof error !== "object") {
    return null;
  }
  const candidate = error as {
    code?: unknown;
    detail?: unknown;
    title?: unknown;
    current_page?: unknown;
  };
  if (
    candidate.code !== "edit_conflict" ||
    !candidate.current_page ||
    typeof candidate.current_page !== "object"
  ) {
    return null;
  }
  const message =
    typeof candidate.detail === "string"
      ? candidate.detail
      : typeof candidate.title === "string"
        ? candidate.title
        : "This page was modified since you opened it";
  return {
    message,
    currentPage: normalizeWikiPage(candidate.current_page as WikiPage),
  };
}

function throwIfWikiEditConflict(response: Response | undefined, error: unknown): void {
  if (response?.status !== 409) {
    return;
  }
  const conflict = extractWikiEditConflict(error);
  if (conflict) {
    throw new WikiEditConflictError(conflict.message, conflict.currentPage);
  }
}

export async function updateWikiPage(
  id: string,
  payload: UpdateWikiPagePayload,
): Promise<WikiPage> {
  const { data, error, response } = await apiClient.PATCH("/api/v1/wiki/pages/{id}", {
    params: { path: { id } },
    body: payload,
  });
  throwIfWikiEditConflict(response, error);
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update wiki page"));
  }
  return normalizeWikiPage(data);
}

export async function moveWikiPage(id: string, payload: MoveWikiPagePayload): Promise<WikiPage> {
  const { data, error, response } = await apiClient.POST("/api/v1/wiki/pages/{id}/move", {
    params: { path: { id } },
    body: payload,
  });
  throwIfWikiEditConflict(response, error);
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to move wiki page"));
  }
  return normalizeWikiPage(data);
}

export async function deleteWikiPage(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/wiki/pages/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete wiki page"));
  }
}

export async function listWikiPageBacklinks(id: string): Promise<WikiPageSummary[]> {
  const { data, error } = await apiClient.GET("/api/v1/wiki/pages/{id}/backlinks", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load wiki page backlinks"));
  }
  return data.pages ?? [];
}

export async function listWikiBacklinks(
  targetType: MentionType,
  targetId: string,
): Promise<WikiPageSummary[]> {
  const { data, error } = await apiClient.GET("/api/v1/wiki/backlinks/{target_type}/{target_id}", {
    params: { path: { target_type: targetType, target_id: targetId } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load wiki backlinks"));
  }
  return data.pages ?? [];
}

export async function autocompleteWikiMentions(
  query: string,
  limit = 10,
): Promise<WikiMentionSearchResult[]> {
  const { data, error } = await apiClient.GET("/api/v1/wiki/mentions/autocomplete", {
    params: { query: { q: query, limit } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to search mentionable targets"));
  }
  return data.results ?? [];
}

export async function searchWikiPages(query: string, limit = 20): Promise<WikiSearchResponse> {
  const { data, error } = await apiClient.GET("/api/v1/wiki/pages/search", {
    params: { query: { q: query, limit } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to search wiki pages"));
  }
  return {
    query: data.query ?? query,
    results: data.results ?? [],
  };
}

export type Check = components["schemas"]["Check"];
export type CheckHTTPAuthStatus = components["schemas"]["HTTPAuthStatus"];
export type CheckHTTPHeaderMask = components["schemas"]["HTTPHeaderMask"];
export type CheckHTTPAuthInput = components["schemas"]["HTTPAuthInput"];
export type CheckHTTPHeaderInput = components["schemas"]["HTTPHeaderInput"];
export type CheckCondition = components["schemas"]["Condition"];
export type CheckConditionResult = components["schemas"]["ConditionResult"];
export type CheckResult = components["schemas"]["CheckResult"];
export type CheckStateTransition = components["schemas"]["CheckStateTransition"];
export type CheckGap = components["schemas"]["CheckGap"];
export type CheckListResponse = components["schemas"]["CheckListResult"];
export type CheckResultListResponse = components["schemas"]["CheckResultListResult"];
export type CheckHistoryResponse = components["schemas"]["CheckHistoryResult"];
export type RunCheckResponse = components["schemas"]["RunCheckOutput"];
export type CreateCheckPayload = components["schemas"]["CreateCheckBody"];
export type UpdateCheckPayload = components["schemas"]["UpdateCheckBody"];
export type BulkEntityChecksPausePayload = components["schemas"]["BulkEntityChecksPauseBody"];
export type BulkEntityChecksPauseResponse = components["schemas"]["BulkEntityChecksPauseResult"];
export type CheckDrift = components["schemas"]["CheckDrift"];
export type CheckSuggestion = components["schemas"]["CheckSuggestion"];
export type CheckSuggestionListResponse = components["schemas"]["CheckSuggestionListResult"];
export type EntityHealthResponse = components["schemas"]["EntityHealthSummary"];
export type CheckUptimeSummary = components["schemas"]["CheckUptimeSummary"];
export type CheckSparklinePoint = components["schemas"]["CheckSparklinePoint"];
export type CheckUptimeWindow = components["schemas"]["CheckUptimeWindow"];
export type CheckLatencyPoint = components["schemas"]["CheckLatencyPoint"];
export type CheckMetrics = components["schemas"]["CheckMetrics"];
export type CheckRetentionSettings = components["schemas"]["RetentionSettings"];
export type UpdateCheckRetentionPayload = components["schemas"]["UpdateCheckRetentionBody"];
export type CheckRetentionRunResult = components["schemas"]["RetentionRunResult"];

export interface ListChecksParams {
  search?: string;
  type?: "" | "http" | "tcp" | "dns" | "icmp" | "tls";
  health?: "" | "unknown" | "healthy" | "unhealthy" | "paused";
  entity_type?: string;
  entity_id?: string;
  sort_by?: "name" | "type" | "health" | "interval_seconds" | "last_run_at" | "updated_at";
  sort_dir?: "asc" | "desc";
  page?: number;
  page_size?: number;
}

export async function listChecks(params: ListChecksParams = {}): Promise<CheckListResponse> {
  const { data, error } = await apiClient.GET("/api/v1/checks", {
    params: { query: params },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load checks"));
  }
  return {
    ...data,
    items: data.items ?? [],
  };
}

export async function getCheck(id: string): Promise<Check> {
  const { data, error } = await apiClient.GET("/api/v1/checks/{id}", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load check"));
  }
  return {
    ...data,
    conditions: data.conditions ?? [],
  };
}

export async function createCheck(payload: CreateCheckPayload): Promise<Check> {
  const { data, error } = await apiClient.POST("/api/v1/checks", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to create check"));
  }
  return {
    ...data,
    conditions: data.conditions ?? [],
  };
}

export async function updateCheck(id: string, payload: UpdateCheckPayload): Promise<Check> {
  const { data, error } = await apiClient.PATCH("/api/v1/checks/{id}", {
    params: { path: { id } },
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update check"));
  }
  return {
    ...data,
    conditions: data.conditions ?? [],
  };
}

export async function deleteCheck(id: string): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/checks/{id}", {
    params: { path: { id } },
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to delete check"));
  }
}

export async function runCheckNow(id: string): Promise<RunCheckResponse> {
  const { data, error } = await apiClient.POST("/api/v1/checks/{id}/run", {
    params: { path: { id } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to run check"));
  }
  return {
    check: {
      ...data.check,
      conditions: data.check.conditions ?? [],
    },
    result: {
      ...data.result,
      condition_results: data.result.condition_results ?? [],
    },
  };
}

export async function listCheckResults(
  id: string,
  limit = 50,
  offset = 0,
): Promise<CheckResultListResponse> {
  const { data, error } = await apiClient.GET("/api/v1/checks/{id}/results", {
    params: { path: { id }, query: { limit, offset } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load check results"));
  }
  return {
    ...data,
    items: (data.items ?? []).map((item) => ({
      ...item,
      condition_results: item.condition_results ?? [],
    })),
  };
}

export async function getCheckHistory(id: string, limit = 50): Promise<CheckHistoryResponse> {
  const { data, error } = await apiClient.GET("/api/v1/checks/{id}/history", {
    params: { path: { id }, query: { limit } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load check history"));
  }
  return {
    transitions: data.transitions ?? [],
    gaps: data.gaps ?? [],
  };
}

export async function bulkPauseEntityChecks(
  entityType: string,
  entityId: string,
  payload: BulkEntityChecksPausePayload,
): Promise<BulkEntityChecksPauseResponse> {
  const { data, error } = await apiClient.POST(
    "/api/v1/entities/{entity_type}/{entity_id}/checks/pause",
    {
      params: { path: { entity_type: entityType, entity_id: entityId } },
      body: payload,
    },
  );
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update entity checks"));
  }
  return {
    ...data,
    items: data.items ?? [],
  };
}

export interface ListCheckSuggestionsParams {
  entity_type?: string;
  entity_id?: string;
  ignored?: boolean;
}

export interface SuggestionKeyInput {
  entity_type: string;
  entity_id: string;
  type: string;
  target: string;
  dns_record_type?: string;
}

export function suggestionKeyOf(sug: CheckSuggestion): string {
  return `${sug.entity_type}:${sug.entity_id}:${sug.type}:${sug.target}:${sug.dns_record_type ?? ""}`;
}

export function toSuggestionKeyInput(sug: CheckSuggestion): SuggestionKeyInput {
  return {
    entity_type: sug.entity_type,
    entity_id: sug.entity_id,
    type: sug.type,
    target: sug.target,
    ...(sug.dns_record_type ? { dns_record_type: sug.dns_record_type } : {}),
  };
}

export async function listCheckSuggestions(
  params: ListCheckSuggestionsParams = {},
): Promise<CheckSuggestionListResponse> {
  const { data, error } = await apiClient.GET("/api/v1/checks/suggestions", {
    params: { query: params },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load check suggestions"));
  }
  return {
    ...data,
    items: (data.items ?? []).map((item) => ({
      ...item,
      conditions: item.conditions ?? [],
    })),
  };
}

export async function ignoreCheckSuggestion(body: SuggestionKeyInput): Promise<void> {
  const { error } = await apiClient.POST("/api/v1/checks/suggestions/ignore", {
    body,
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to ignore check suggestion"));
  }
}

export async function restoreCheckSuggestion(body: SuggestionKeyInput): Promise<void> {
  const { error } = await apiClient.DELETE("/api/v1/checks/suggestions/ignore", {
    body,
  });
  if (error) {
    throw new Error(extractErrorMessage(error, "Failed to restore check suggestion"));
  }
}

export async function getEntityHealth(
  entityType: string,
  entityId: string,
): Promise<EntityHealthResponse> {
  const { data, error } = await apiClient.GET("/api/v1/entities/{entity_type}/{entity_id}/health", {
    params: { path: { entity_type: entityType, entity_id: entityId } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load entity health"));
  }
  return {
    ...data,
    checks: (data.checks ?? []).map((c) => ({
      ...c,
      conditions: c.conditions ?? [],
    })),
    suggestions: (data.suggestions ?? []).map((s) => ({
      ...s,
      conditions: s.conditions ?? [],
    })),
  };
}

export type CheckMetricsWindow = "24h" | "7d" | "30d";

export async function getCheckMetrics(
  id: string,
  window: CheckMetricsWindow = "24h",
): Promise<CheckMetrics> {
  const { data, error } = await apiClient.GET("/api/v1/checks/{id}/metrics", {
    params: { path: { id }, query: { window } },
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load check metrics"));
  }
  return {
    ...data,
    latency_points: data.latency_points ?? [],
  };
}

export async function getCheckRetentionSettings(): Promise<CheckRetentionSettings> {
  const { data, error } = await apiClient.GET("/api/v1/checks/retention");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to load retention settings"));
  }
  return data;
}

export async function updateCheckRetentionSettings(
  payload: UpdateCheckRetentionPayload,
): Promise<CheckRetentionSettings> {
  const { data, error } = await apiClient.PATCH("/api/v1/checks/retention", {
    body: payload,
  });
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to update retention settings"));
  }
  return data;
}

export async function runCheckRetentionMaintenance(): Promise<CheckRetentionRunResult> {
  const { data, error } = await apiClient.POST("/api/v1/checks/retention/run");
  if (error || !data) {
    throw new Error(extractErrorMessage(error, "Failed to run retention maintenance"));
  }
  return data;
}
