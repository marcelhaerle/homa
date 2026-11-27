import { StatusIndicator } from "@/components/ui/status-indicator";
import type { LinkedProxyRoute } from "@/lib/api/client";
import { formatTLSMode } from "@/lib/proxy-routes";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";

interface LinkedProxyRoutesSectionProps {
  routes: LinkedProxyRoute[];
  emptyMessage: string;
  headerAction?: ReactNode;
  showTarget?: boolean;
}

export function LinkedProxyRoutesSection({
  routes,
  emptyMessage,
  headerAction,
  showTarget = false,
}: LinkedProxyRoutesSectionProps) {
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between gap-4">
        <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
          Reverse Proxy Routes ({routes.length})
        </h3>
        {headerAction}
      </div>
      {routes.length === 0 ? (
        <p className="bg-surface px-4 py-4 text-[13px] text-ink-muted">{emptyMessage}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[13px]">
            <thead className="bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
              <tr className="border-b border-hairline">
                <th className="h-9 px-3 font-medium">Hostname</th>
                <th className="h-9 px-3 font-medium">Resolved Upstream</th>
                {showTarget && <th className="h-9 px-3 font-medium">Target</th>}
                <th className="h-9 px-3 font-medium">TLS</th>
                <th className="h-9 px-3 font-medium">State</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline">
              {routes.map((route) => (
                <tr key={route.id} className="hover:bg-surface/80">
                  <td className="px-3 py-2">
                    <Link
                      to="/proxy-routes"
                      search={{ search: route.hostname }}
                      className="font-mono font-medium text-accent hover:text-accent-hover"
                    >
                      {route.hostname}
                    </Link>
                  </td>
                  <td className="px-3 py-2 font-mono text-[12px] tabular-nums text-ink-muted">
                    {route.resolved_upstream}
                  </td>
                  {showTarget && (
                    <td className="px-3 py-2 font-mono text-[12px] text-ink-muted">
                      {route.target_id || "Default"}
                    </td>
                  )}
                  <td className="px-3 py-2 font-mono text-[11px] uppercase text-ink">
                    {formatTLSMode(route.tls_mode)}
                  </td>
                  <td className="px-3 py-2">
                    <StatusIndicator
                      tone={route.enabled ? "ok" : "neutral"}
                      label={route.enabled ? "Enabled" : "Disabled"}
                      className="text-[12px]"
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
