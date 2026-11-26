import { AppShell } from "@/components/layout/AppShell";
import { OverviewPage } from "@/routes/OverviewPage";
import { allNavItems } from "@/routes/nav";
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

const childPlaceholderRoutes = allNavItems
  .filter((item) => item.to !== "/")
  .map((item) =>
    createRoute({
      getParentRoute: () => rootRoute,
      path: item.to,
      component: () => <SectionPlaceholder title={item.label} description={item.description} />,
    }),
  );

const routeTree = rootRoute.addChildren([indexRoute, ...childPlaceholderRoutes]);

export function createAppRouter(initialPath?: string) {
  return createRouter({
    routeTree,
    history: initialPath ? createMemoryHistory({ initialEntries: [initialPath] }) : undefined,
  });
}
