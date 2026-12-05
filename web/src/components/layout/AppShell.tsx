import { GlobalSearchPalette } from "@/components/search/GlobalSearchPalette";
import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type AuthStatus,
  type AuthUser,
  getActiveJobsSummary,
  getDiscoveryInboxSummary,
  logoutSession,
} from "@/lib/api/client";
import { useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";
import { allNavItems, navGroups } from "@/routes/nav";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import {
  BookOpen,
  LogOut,
  Menu,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Sun,
  X,
} from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

function resolvePageTitle(pathname: string): string {
  if (pathname.startsWith("/nodes/")) {
    return "Node Detail";
  }
  if (pathname.startsWith("/networks/")) {
    return "Subnet Detail";
  }
  if (pathname.startsWith("/services/")) {
    return "Service Detail";
  }
  if (pathname.startsWith("/ip-allocations/")) {
    return "IP Allocation Detail";
  }
  if (pathname.startsWith("/dns/")) {
    return "DNS Zone Detail";
  }
  if (pathname === "/wiki" || pathname.startsWith("/wiki/")) {
    return "Wiki";
  }
  return allNavItems.find((item) => item.to === pathname)?.label ?? "Overview";
}

interface AppShellProps {
  children: ReactNode;
  user?: AuthUser;
}

export function AppShell({ children, user }: AppShellProps) {
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const { theme, toggleTheme } = useTheme();
  const pathname = useRouterState({ select: (state) => state.location.pathname });
  const pageTitle = resolvePageTitle(pathname);
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) {
        return;
      }
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setSearchOpen((prev) => !prev);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, []);

  const activeJobsQuery = useQuery({
    queryKey: ["jobs", "active"],
    queryFn: getActiveJobsSummary,
    retry: false,
    refetchInterval: 15000,
  });

  const runningCount = activeJobsQuery.data?.running ?? 0;
  const queuedCount = activeJobsQuery.data?.queued ?? 0;

  const inboxSummaryQuery = useQuery({
    queryKey: ["discovery", "inbox", "summary"],
    queryFn: getDiscoveryInboxSummary,
    retry: false,
    refetchInterval: 30000,
  });
  const pendingInboxCount = inboxSummaryQuery.data?.pending ?? 0;

  const logoutMutation = useMutation({
    mutationFn: logoutSession,
    onSuccess: async () => {
      queryClient.setQueryData<AuthStatus>(["auth", "status"], (prev) => ({
        initialized: true,
        authenticated: false,
        oidc: prev?.oidc,
      }));
      queryClient.removeQueries({ queryKey: ["auth", "tokens"] });
      queryClient.removeQueries({ queryKey: ["auth", "settings"] });
      await navigate({ to: "/login", replace: true });
    },
  });

  const renderNavContent = (isCompact: boolean, onNavigate?: () => void) => (
    <div className="flex h-full flex-col bg-surface">
      <div className="flex h-12 items-center justify-between px-3">
        <Link
          to="/"
          onClick={onNavigate}
          className="flex items-center gap-2.5 text-sm font-semibold tracking-tight text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          <span aria-hidden="true" className="inline-block h-2.5 w-2.5 shrink-0 bg-accent" />
          {!isCompact && <span>Homa</span>}
        </Link>
        <Button
          variant="ghost"
          size="icon"
          onClick={() => setCollapsed((prev) => !prev)}
          aria-label={isCompact ? "Expand sidebar" : "Collapse sidebar"}
          className="hidden lg:inline-flex"
        >
          {isCompact ? (
            <PanelLeftOpen size={16} strokeWidth={1.5} />
          ) : (
            <PanelLeftClose size={16} strokeWidth={1.5} />
          )}
        </Button>
        <Button
          variant="ghost"
          size="icon"
          onClick={() => setMobileOpen(false)}
          aria-label="Close navigation menu"
          className="lg:hidden"
        >
          <X size={16} strokeWidth={1.5} />
        </Button>
      </div>

      <nav aria-label="Primary navigation" className="flex-1 overflow-y-auto px-2 py-6 space-y-6">
        {navGroups.map((group) => (
          <div key={group.heading} className="space-y-1">
            {!isCompact && (
              <div className="px-2 pb-1 text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                {group.heading}
              </div>
            )}
            <ul className="space-y-0.5">
              {group.items.map((item) => {
                const Icon = item.icon;
                const isActive =
                  item.to === "/"
                    ? pathname === "/"
                    : pathname === item.to || pathname.startsWith(`${item.to}/`);
                return (
                  <li key={item.to}>
                    <Link
                      to={item.to}
                      onClick={onNavigate}
                      title={isCompact ? item.label : undefined}
                      className={cn(
                        "flex h-9 items-center gap-2.5 px-2 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                        isCompact && "justify-center px-0",
                        isActive
                          ? "bg-elevated text-ink font-medium border-l-2 border-accent"
                          : "text-ink-muted hover:bg-elevated/60 hover:text-ink border-l-2 border-transparent",
                      )}
                    >
                      <Icon size={18} strokeWidth={1.5} className="shrink-0" />
                      {!isCompact && (
                        <>
                          <span className="min-w-0 flex-1 truncate">{item.label}</span>
                          {item.to === "/inbox" && pendingInboxCount > 0 && (
                            <span
                              aria-label={`${pendingInboxCount} pending discovery items`}
                              className="bg-status-warn/15 px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-status-warn"
                            >
                              {pendingInboxCount}
                            </span>
                          )}
                        </>
                      )}
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </nav>

      <div className="space-y-1 px-2 py-3">
        <a
          href="/api/docs"
          target="_blank"
          rel="noreferrer"
          title={isCompact ? "OpenAPI Docs" : undefined}
          className={cn(
            "flex h-8 items-center gap-2.5 px-2 text-[12px] text-ink-muted transition-colors duration-150 hover:bg-elevated hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            isCompact && "justify-center px-0",
          )}
        >
          <BookOpen size={16} strokeWidth={1.5} className="shrink-0" />
          {!isCompact && <span>API Docs</span>}
        </a>

        {user && (
          <div className="pt-2">
            {!isCompact && (
              <div className="px-2 pb-1.5">
                <div className="truncate text-[12px] font-medium text-ink">{user.display_name}</div>
                <div className="truncate font-mono text-[11px] text-ink-subtle">{user.email}</div>
              </div>
            )}
            <button
              type="button"
              onClick={() => logoutMutation.mutate()}
              disabled={logoutMutation.isPending}
              title={isCompact ? "Sign out" : undefined}
              aria-label="Sign out"
              className={cn(
                "flex h-8 w-full cursor-pointer items-center gap-2.5 px-2 text-[12px] text-ink-muted transition-colors duration-150 hover:bg-elevated hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:opacity-50",
                isCompact && "justify-center px-0",
              )}
            >
              <LogOut size={16} strokeWidth={1.5} className="shrink-0" />
              {!isCompact && (
                <span>{logoutMutation.isPending ? "Signing out..." : "Sign out"}</span>
              )}
            </button>
          </div>
        )}
      </div>
    </div>
  );

  return (
    <div className="flex min-h-screen bg-canvas text-ink">
      {/* Desktop collapsible sidebar separated by tonal stepping */}
      <aside
        className={cn(
          "hidden shrink-0 transition-[width] duration-150 lg:block",
          collapsed ? "w-14" : "w-[220px]",
        )}
      >
        <div className="sticky top-0 h-screen">{renderNavContent(collapsed)}</div>
      </aside>

      {/* Mobile slide-over drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <button
            type="button"
            aria-label="Dismiss navigation backdrop"
            onClick={() => setMobileOpen(false)}
            className="fixed inset-0 bg-black/60"
          />
          <aside className="relative z-50 h-full w-[240px] border-r border-hairline bg-surface">
            {renderNavContent(false, () => setMobileOpen(false))}
          </aside>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Minimal top utility bar */}
        <header className="sticky top-0 z-20 flex h-12 items-center justify-between gap-4 bg-canvas px-4 lg:px-8">
          <div className="flex items-center gap-3">
            <Button
              variant="ghost"
              size="icon"
              onClick={() => setMobileOpen(true)}
              aria-label="Open navigation menu"
              className="lg:hidden"
            >
              <Menu size={16} strokeWidth={1.5} />
            </Button>
            <h1 className="text-[14px] font-medium text-ink">{pageTitle}</h1>
          </div>

          <div className="flex items-center gap-2">
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setSearchOpen(true)}
              aria-label="Search inventory"
              className="gap-3 text-ink-muted"
            >
              <Search size={16} strokeWidth={1.5} />
              <span className="hidden sm:inline">Search</span>
              <kbd className="hidden font-mono text-[11px] text-ink-subtle sm:inline">⌘K</kbd>
            </Button>

            <Link
              to="/jobs"
              className="hidden items-center px-2 py-1 transition-colors duration-150 hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent md:flex"
            >
              {runningCount > 0 ? (
                <StatusIndicator
                  tone="warn"
                  label={`${runningCount} running`}
                  className="text-[12px] text-ink"
                />
              ) : queuedCount > 0 ? (
                <StatusIndicator
                  tone="warn"
                  label={`${queuedCount} queued`}
                  className="text-[12px] text-ink-muted"
                />
              ) : (
                <StatusIndicator
                  tone="neutral"
                  label="Idle"
                  className="text-[12px] text-ink-muted"
                />
              )}
            </Link>

            <Button
              variant="ghost"
              size="icon"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
            >
              {theme === "dark" ? (
                <Sun size={16} strokeWidth={1.5} />
              ) : (
                <Moon size={16} strokeWidth={1.5} />
              )}
            </Button>
          </div>
        </header>

        <main className="flex-1 px-4 py-7 lg:px-8">{children}</main>
      </div>

      <GlobalSearchPalette open={searchOpen} onClose={() => setSearchOpen(false)} />
    </div>
  );
}
