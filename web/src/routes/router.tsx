import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type AuthStatus, fetchAuthStatus, registerUnauthorizedHandler } from "@/lib/api/client";
import { AutomationTargetsPage } from "@/routes/AutomationTargetsPage";
import { CheckDetailPage } from "@/routes/CheckDetailPage";
import { ChecksPage } from "@/routes/ChecksPage";
import { DNSPage } from "@/routes/DNSPage";
import { DNSZoneDetailPage } from "@/routes/DNSZoneDetailPage";
import { DiscoveryInboxPage } from "@/routes/DiscoveryInboxPage";
import { IPAllocationDetailPage } from "@/routes/IPAllocationDetailPage";
import { JobsPage } from "@/routes/JobsPage";
import { LoginPage } from "@/routes/LoginPage";
import { NetworksPage } from "@/routes/NetworksPage";
import { NodeDetailPage } from "@/routes/NodeDetailPage";
import { NodesPage } from "@/routes/NodesPage";
import { OverviewPage } from "@/routes/OverviewPage";
import { ProxyRoutesPage } from "@/routes/ProxyRoutesPage";
import { ScansPage } from "@/routes/ScansPage";
import { ServiceDetailPage } from "@/routes/ServiceDetailPage";
import { ServicesPage } from "@/routes/ServicesPage";
import { SettingsPage } from "@/routes/SettingsPage";
import { SetupPage } from "@/routes/SetupPage";
import { SubnetDetailPage } from "@/routes/SubnetDetailPage";
import { WikiPage } from "@/routes/WikiPage";
import { allNavItems } from "@/routes/nav";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Outlet,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  useNavigate,
  useRouterState,
} from "@tanstack/react-router";
import { useEffect } from "react";

function SectionPlaceholder({ title, description }: { title: string; description: string }) {
  return (
    <section className="max-w-xl space-y-2 py-4">
      <h2 className="text-lg font-semibold tracking-tight text-ink">{title}</h2>
      <p className="text-[13px] leading-relaxed text-ink-muted">{description}</p>
    </section>
  );
}

function RootLayout() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pathname = useRouterState({ select: (state) => state.location.pathname });

  const {
    data: status,
    isLoading,
    isError,
    error,
    refetch,
  } = useQuery({
    queryKey: ["auth", "status"],
    queryFn: fetchAuthStatus,
    retry: false,
  });

  useEffect(() => {
    registerUnauthorizedHandler(() => {
      queryClient.setQueryData<AuthStatus>(["auth", "status"], (prev) => ({
        initialized: true,
        authenticated: false,
        oidc: prev?.oidc,
      }));
      void navigate({ to: "/login", replace: true });
    });
    return () => registerUnauthorizedHandler(null);
  }, [navigate, queryClient]);

  useEffect(() => {
    if (!status) {
      return;
    }
    if (!status.initialized) {
      if (pathname !== "/setup") {
        void navigate({ to: "/setup", replace: true });
      }
      return;
    }
    if (!status.authenticated) {
      if (pathname !== "/login") {
        void navigate({ to: "/login", replace: true });
      }
      return;
    }
    if (pathname === "/setup" || pathname === "/login") {
      void navigate({ to: "/", replace: true });
    }
  }, [navigate, pathname, status]);

  if (isError) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-canvas px-4 text-ink">
        <section className="w-full max-w-md space-y-4 border-l-2 border-status-err bg-surface p-6">
          <StatusIndicator tone="err" label="Authentication check failed" className="font-medium" />
          <p className="text-[13px] text-ink-muted">
            {error instanceof Error ? error.message : "Could not reach Homa backend."}
          </p>
          <div>
            <Button variant="primary" size="sm" onClick={() => void refetch()}>
              Retry
            </Button>
          </div>
        </section>
      </div>
    );
  }

  if (isLoading || !status) {
    return (
      <div
        aria-label="Checking session"
        className="flex min-h-screen items-center justify-center bg-canvas px-4"
      >
        <div className="w-full max-w-md space-y-3">
          <div className="h-6 w-28 animate-pulse bg-surface" />
          <div className="h-32 w-full animate-pulse bg-surface" />
        </div>
      </div>
    );
  }

  if (!status.initialized) {
    return <SetupPage />;
  }

  if (!status.authenticated) {
    return <LoginPage oidc={status.oidc} />;
  }

  if (pathname === "/setup" || pathname === "/login") {
    return null;
  }

  return (
    <AppShell user={status.user}>
      <Outlet />
    </AppShell>
  );
}

const rootRoute = createRootRoute({
  component: RootLayout,
});

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/setup",
  component: SetupPage,
});

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/login",
  component: LoginPage,
});

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: OverviewPage,
});

const settingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/settings",
  component: SettingsPage,
});

const nodesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/nodes",
  component: NodesPage,
});

const nodeDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/nodes/$nodeId",
  component: NodeDetailPage,
});

const networksRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/networks",
  component: NetworksPage,
});

const subnetDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/networks/$subnetId",
  component: SubnetDetailPage,
});

const servicesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/services",
  component: ServicesPage,
});

const serviceDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/services/$serviceId",
  component: ServiceDetailPage,
});

const ipAllocationDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/ip-allocations/$allocationId",
  component: IPAllocationDetailPage,
});

const dnsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/dns",
  component: DNSPage,
});

const dnsZoneDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/dns/$zoneId",
  component: DNSZoneDetailPage,
});

const proxyRoutesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/proxy-routes",
  component: ProxyRoutesPage,
});

const checksRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/checks",
  component: ChecksPage,
});

const checkDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/checks/$checkId",
  component: CheckDetailPage,
});

const targetsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/targets",
  component: AutomationTargetsPage,
});

const jobsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/jobs",
  component: JobsPage,
});

const scansRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/scans",
  component: ScansPage,
});

const inboxRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/inbox",
  component: DiscoveryInboxPage,
});

const wikiLayoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/wiki",
  component: WikiPage,
});

const wikiIndexRoute = createRoute({
  getParentRoute: () => wikiLayoutRoute,
  path: "/",
});

const wikiSplatRoute = createRoute({
  getParentRoute: () => wikiLayoutRoute,
  path: "/$",
});

const childPlaceholderRoutes = allNavItems
  .filter(
    (item) =>
      item.to !== "/" &&
      item.to !== "/settings" &&
      item.to !== "/nodes" &&
      item.to !== "/networks" &&
      item.to !== "/services" &&
      item.to !== "/dns" &&
      item.to !== "/proxy-routes" &&
      item.to !== "/checks" &&
      item.to !== "/targets" &&
      item.to !== "/jobs" &&
      item.to !== "/scans" &&
      item.to !== "/inbox" &&
      item.to !== "/wiki",
  )
  .map((item) =>
    createRoute({
      getParentRoute: () => rootRoute,
      path: item.to,
      component: () => <SectionPlaceholder title={item.label} description={item.description} />,
    }),
  );

const routeTree = rootRoute.addChildren([
  setupRoute,
  loginRoute,
  indexRoute,
  nodesRoute,
  nodeDetailRoute,
  networksRoute,
  subnetDetailRoute,
  ipAllocationDetailRoute,
  servicesRoute,
  serviceDetailRoute,
  dnsRoute,
  dnsZoneDetailRoute,
  proxyRoutesRoute,
  checksRoute,
  checkDetailRoute,
  targetsRoute,
  jobsRoute,
  scansRoute,
  inboxRoute,
  wikiLayoutRoute.addChildren([wikiIndexRoute, wikiSplatRoute]),
  settingsRoute,
  ...childPlaceholderRoutes,
]);

export function createAppRouter(initialPath?: string) {
  return createRouter({
    routeTree,
    history: initialPath ? createMemoryHistory({ initialEntries: [initialPath] }) : undefined,
  });
}
