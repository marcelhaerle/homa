import { AppShell } from "@/components/layout/AppShell";
import { OverviewPage } from "@/routes/OverviewPage";
import {
  Outlet,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from "@tanstack/react-router";

function SectionPlaceholder({ title, description }: { title: string; description: string }) {
  return (
    <section className="max-w-xl space-y-2 py-4">
      <h2 className="text-lg font-semibold tracking-tight text-ink">{title}</h2>
      <p className="text-[13px] leading-relaxed text-ink-muted">{description}</p>
    </section>
  );
}

const rootRoute = createRootRoute({
  component: () => (
    <AppShell>
      <Outlet />
    </AppShell>
  ),
});

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: OverviewPage,
});

const placeholderRoutes = [
  ["/nodes", "Nodes", "Hierarchical bare-metal hosts, VMs, LXCs, and network devices."],
  ["/networks", "Networks & IPAM", "VLANs, CIDR subnets, and IPv4/IPv6 allocations."],
  ["/services", "Services", "Applications and endpoints running across homelab nodes."],
  ["/dns", "DNS", "Managed DNS zones and records synchronized with Technitium DNS."],
  ["/proxy-routes", "Proxy Routes", "Reverse proxy hostnames and upstreams deployed to Caddy."],
  ["/scans", "Scans", "Scheduled and on-demand pure-Go network and service scans."],
  ["/inbox", "Discovery Inbox", "Review queue for newly discovered devices and applications."],
  [
    "/targets",
    "Automation Targets",
    "Technitium DNS and Caddy target instances with Plan & Apply.",
  ],
  ["/jobs", "Job History", "Persistent audit log and live SSE console for scans and runs."],
  ["/settings", "Settings", "Authentication, OIDC, API tokens, and outgoing webhooks."],
] as const;

const childPlaceholderRoutes = placeholderRoutes.map(([path, title, description]) =>
  createRoute({
    getParentRoute: () => rootRoute,
    path,
    component: () => <SectionPlaceholder title={title} description={description} />,
  }),
);

const routeTree = rootRoute.addChildren([indexRoute, ...childPlaceholderRoutes]);

export function createAppRouter(initialPath?: string) {
  return createRouter({
    routeTree,
    history: initialPath ? createMemoryHistory({ initialEntries: [initialPath] }) : undefined,
  });
}
