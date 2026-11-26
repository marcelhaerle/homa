import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { fetchSystemHealth } from "@/lib/api/client";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";

export function OverviewPage() {
  const { data, isLoading, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["system", "health"],
    queryFn: fetchSystemHealth,
    retry: false,
  });

  return (
    <div className="space-y-8">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Control Plane
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">System Status</h2>
        </div>

        <Button variant="secondary" size="sm" onClick={() => void refetch()} disabled={isFetching}>
          <RefreshCw size={16} strokeWidth={1.5} className={isFetching ? "animate-spin" : ""} />
          <span>Refresh</span>
        </Button>
      </section>

      {isLoading && (
        <section aria-label="Loading system status" className="space-y-3">
          <div className="h-10 w-full bg-surface animate-pulse" />
          <div className="h-10 w-full bg-surface animate-pulse" />
          <div className="h-10 w-full bg-surface animate-pulse" />
        </section>
      )}

      {isError && (
        <section className="bg-surface px-5 py-5 space-y-3 border-l-2 border-status-err">
          <StatusIndicator tone="err" label="System unreachable" className="font-medium" />
          <p className="text-[13px] text-ink-muted">
            {error instanceof Error ? error.message : "Could not reach Homa backend."}
          </p>
          <div>
            <Button variant="primary" size="sm" onClick={() => void refetch()}>
              Retry connection
            </Button>
          </div>
        </section>
      )}

      {data && (
        <section className="space-y-6">
          <div className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-4">
            <div className="bg-surface px-4 py-4 space-y-1.5">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                API Server
              </div>
              <StatusIndicator
                tone={data.status === "ok" ? "ok" : "err"}
                label={data.status === "ok" ? "Operational" : data.status}
                className="text-[14px] font-medium"
              />
            </div>

            <div className="bg-surface px-4 py-4 space-y-1.5">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Build Version
              </div>
              <div className="font-mono text-[14px] tabular-nums text-ink">{data.version}</div>
            </div>

            <div className="bg-surface px-4 py-4 space-y-1.5">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Database Engine
              </div>
              <div className="flex items-baseline gap-2 font-mono text-[14px] text-ink">
                <span>{data.database.driver}</span>
                <span className="text-[12px] text-ink-muted">{data.database.journal_mode}</span>
              </div>
            </div>

            <div className="bg-surface px-4 py-4 space-y-1.5">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Schema Migration
              </div>
              <div className="font-mono text-[14px] tabular-nums text-ink">
                v{data.database.schema_version}
              </div>
            </div>
          </div>

          <div className="space-y-3">
            <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
              Runtime Details
            </h3>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[13px]">
                <thead className="sticky top-0 z-10">
                  <tr className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle">
                    <th className="h-9 px-3 font-medium">Component</th>
                    <th className="h-9 px-3 font-medium">State</th>
                    <th className="h-9 px-3 font-medium">Details</th>
                  </tr>
                </thead>
                <tbody>
                  <tr className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface">
                    <td className="px-3 font-medium text-ink">HTTP / OpenAPI 3.1</td>
                    <td className="px-3">
                      <StatusIndicator tone="ok" label="Healthy" />
                    </td>
                    <td className="px-3 font-mono text-[12px] text-ink-muted">
                      /api/openapi.json · /api/docs
                    </td>
                  </tr>
                  <tr className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface">
                    <td className="px-3 font-medium text-ink">Embedded Persistence</td>
                    <td className="px-3">
                      <StatusIndicator
                        tone={data.database.status === "ok" ? "ok" : "err"}
                        label={data.database.status === "ok" ? "Ready" : data.database.status}
                      />
                    </td>
                    <td className="px-3 font-mono text-[12px] tabular-nums text-ink-muted">
                      driver={data.database.driver} journal={data.database.journal_mode} migration=v
                      {data.database.schema_version}
                    </td>
                  </tr>
                  <tr className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface">
                    <td className="px-3 font-medium text-ink">Server Clock (UTC)</td>
                    <td className="px-3">
                      <StatusIndicator tone="neutral" label="Synced" />
                    </td>
                    <td className="px-3 font-mono text-[12px] tabular-nums text-ink-muted">
                      {data.timestamp}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>
      )}
    </div>
  );
}
