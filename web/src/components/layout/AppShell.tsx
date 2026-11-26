import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";
import { Link, useRouterState } from "@tanstack/react-router";
import {
  Activity,
  AppWindow,
  ArrowLeftRight,
  BookOpen,
  Globe,
  Inbox,
  LayoutDashboard,
  Menu,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Radar,
  Search,
  Server,
  Settings,
  Sun,
  Workflow,
  X,
} from "lucide-react";
import { type ComponentType, type ReactNode, useState } from "react";

interface NavItem {
  label: string;
  to: string;
  icon: ComponentType<{ className?: string; size?: number; strokeWidth?: number }>;
}

interface NavGroup {
  heading: string;
  items: NavItem[];
}

const navGroups: NavGroup[] = [
  {
    heading: "Overview",
    items: [{ label: "Dashboard", to: "/", icon: LayoutDashboard }],
  },
  {
    heading: "Inventory",
    items: [
      { label: "Nodes", to: "/nodes", icon: Server },
      { label: "Networks & IPAM", to: "/networks", icon: Network },
      { label: "Services", to: "/services", icon: AppWindow },
      { label: "DNS", to: "/dns", icon: Globe },
      { label: "Proxy Routes", to: "/proxy-routes", icon: ArrowLeftRight },
    ],
  },
  {
    heading: "Discovery",
    items: [
      { label: "Scans", to: "/scans", icon: Radar },
      { label: "Discovery Inbox", to: "/inbox", icon: Inbox },
    ],
  },
  {
    heading: "Automation",
    items: [
      { label: "Targets", to: "/targets", icon: Workflow },
      { label: "Job History", to: "/jobs", icon: Activity },
    ],
  },
  {
    heading: "System",
    items: [{ label: "Settings", to: "/settings", icon: Settings }],
  },
];

function resolvePageTitle(pathname: string): string {
  for (const group of navGroups) {
    for (const item of group.items) {
      if (item.to === pathname) {
        return item.label;
      }
    }
  }
  return "Overview";
}

export function AppShell({ children }: { children: ReactNode }) {
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const { theme, toggleTheme } = useTheme();
  const pathname = useRouterState({ select: (state) => state.location.pathname });
  const pageTitle = resolvePageTitle(pathname);

  const renderNavContent = (isCompact: boolean, onNavigate?: () => void) => (
    <div className="flex h-full flex-col bg-surface">
      <div className="flex h-12 items-center justify-between border-b border-hairline px-3">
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

      <nav aria-label="Primary navigation" className="flex-1 overflow-y-auto px-2 py-5 space-y-6">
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
                const isActive = pathname === item.to;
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
                      {!isCompact && <span className="truncate">{item.label}</span>}
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </nav>

      <div className="border-t border-hairline px-2 py-2.5">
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
      </div>
    </div>
  );

  return (
    <div className="flex min-h-screen bg-canvas text-ink">
      {/* Desktop collapsible sidebar */}
      <aside
        className={cn(
          "hidden shrink-0 border-r border-hairline transition-[width] duration-150 lg:block",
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
        <header className="sticky top-0 z-20 flex h-12 items-center justify-between gap-4 border-b border-hairline bg-canvas px-4 lg:px-8">
          <div className="flex items-center gap-3">
            <Button
              variant="ghost"
              size="icon"
              onClick={() => setMobileOpen(true)}
              aria-label="Open navigation menu"
              className="lg:hidden"
            >
              <Menu size={18} strokeWidth={1.5} />
            </Button>
            <h1 className="text-[14px] font-medium text-ink">{pageTitle}</h1>
          </div>

          <div className="flex items-center gap-2">
            <Button
              variant="secondary"
              size="sm"
              aria-label="Search inventory"
              className="hidden gap-3 text-ink-muted sm:inline-flex"
            >
              <Search size={15} strokeWidth={1.5} />
              <span>Search</span>
              <kbd className="font-mono text-[11px] text-ink-subtle">⌘K</kbd>
            </Button>

            <div className="hidden items-center px-2 md:flex">
              <StatusIndicator tone="neutral" label="Idle" className="text-[12px] text-ink-muted" />
            </div>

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
    </div>
  );
}
