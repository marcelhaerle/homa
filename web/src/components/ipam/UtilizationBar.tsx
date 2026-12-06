import type { SubnetUtilization } from "@/lib/api/client";
import { formatUtilizationSummary, hasOccupiedAddresses, utilizationBarTone } from "@/lib/ipam";
import { cn } from "@/lib/utils";

interface UtilizationBarProps {
  utilization: SubnetUtilization;
  className?: string;
}

export function UtilizationBar({ utilization, className }: UtilizationBarProps) {
  const clampedPercent = Math.max(0, Math.min(100, utilization.utilization_percent));
  const visualWidth = hasOccupiedAddresses(utilization) && clampedPercent < 1 ? 1 : clampedPercent;

  return (
    <div className={cn("min-w-[160px] space-y-1.5", className)}>
      <div className="flex items-center justify-between gap-2 font-mono text-[12px] tabular-nums text-ink-muted">
        <span title={`${utilization.occupied_count} / ${utilization.total_usable} usable`}>
          {formatUtilizationSummary(utilization)}
        </span>
      </div>
      <div aria-hidden="true" className="h-1 w-full bg-elevated">
        <div
          className={cn(
            "h-full transition-[width] duration-150",
            utilizationBarTone(clampedPercent),
          )}
          style={{ width: `${visualWidth}%` }}
        />
      </div>
    </div>
  );
}
