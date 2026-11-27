import { Button } from "@/components/ui/button";
import { StatusIndicator } from "@/components/ui/status-indicator";
import type { LinkedDNSRecord } from "@/lib/api/client";
import { Link } from "@tanstack/react-router";
import { Check } from "lucide-react";
import type { ReactNode } from "react";

interface LinkedDNSRecordsSectionProps {
  records: LinkedDNSRecord[];
  emptyMessage: string;
  headerAction?: ReactNode;
  directLabel: string;
  indirectLabel: string;
  directSource: "ip_allocation" | "service";
  isAcknowledging: boolean;
  onAcknowledge: (recordId: string) => void;
}

export function LinkedDNSRecordsSection({
  records,
  emptyMessage,
  headerAction,
  directLabel,
  indirectLabel,
  directSource,
  isAcknowledging,
  onAcknowledge,
}: LinkedDNSRecordsSectionProps) {
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between gap-4">
        <h3 className="text-[12px] font-medium uppercase tracking-wider text-ink-subtle">
          Linked DNS Records ({records.length})
        </h3>
        {headerAction}
      </div>
      {records.length === 0 ? (
        <p className="bg-surface px-4 py-4 text-[13px] text-ink-muted">{emptyMessage}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[13px]">
            <thead className="bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
              <tr className="border-b border-hairline">
                <th className="h-9 px-3 font-medium">Type</th>
                <th className="h-9 px-3 font-medium">FQDN</th>
                <th className="h-9 px-3 font-medium">Desired Value</th>
                <th className="h-9 px-3 font-medium">Source</th>
                <th className="h-9 px-3 text-right font-medium">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-hairline">
              {records.map((rec) => (
                <tr
                  key={rec.id}
                  className={
                    rec.ip_changed
                      ? "border-l-2 border-l-status-warn bg-status-warn/5"
                      : "hover:bg-surface/80"
                  }
                >
                  <td className="px-3 py-2 font-mono text-[11px] uppercase">{rec.record_type}</td>
                  <td className="px-3 py-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        to="/dns/$zoneId"
                        params={{ zoneId: rec.zone_id }}
                        search={{ search: rec.name }}
                        className="font-mono font-medium text-accent hover:text-accent-hover"
                      >
                        {rec.fqdn}
                      </Link>
                      {rec.ip_changed && (
                        <StatusIndicator tone="warn" label="IP Changed" className="text-[11px]" />
                      )}
                    </div>
                  </td>
                  <td className="px-3 py-2 font-mono text-[12px] tabular-nums">
                    {rec.ip_changed && rec.last_resolved_value ? (
                      <span className="inline-flex items-center gap-1.5">
                        <span className="text-ink-subtle line-through">
                          {rec.last_resolved_value}
                        </span>
                        <span className="text-status-warn">→</span>
                        <span className="font-medium text-status-warn">{rec.resolved_value}</span>
                      </span>
                    ) : (
                      <span className="text-ink">{rec.resolved_value}</span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-[12px] text-ink-muted">
                    {rec.link_source === directSource ? directLabel : indirectLabel}
                  </td>
                  <td className="px-3 py-2 text-right">
                    {rec.ip_changed && rec.resolved_value && (
                      <Button
                        variant="secondary"
                        size="sm"
                        disabled={isAcknowledging}
                        onClick={() => onAcknowledge(rec.id)}
                      >
                        <Check size={16} strokeWidth={1.5} />
                        <span>Acknowledge</span>
                      </Button>
                    )}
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
