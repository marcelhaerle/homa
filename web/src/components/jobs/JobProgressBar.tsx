import { cn } from "@/lib/utils";

interface JobProgressBarProps {
  completed: number;
  total: number;
  status: string;
  trackClassName?: string;
}

export function JobProgressBar({
  completed,
  total,
  status,
  trackClassName = "bg-surface",
}: JobProgressBarProps) {
  const pct = total > 0 ? Math.min(100, Math.round((completed / total) * 100)) : 0;
  return (
    <div className={cn("h-1 w-full", trackClassName)}>
      <div
        className={cn(
          "h-full transition-all duration-150",
          status === "failed"
            ? "bg-status-err"
            : status === "succeeded"
              ? "bg-status-ok"
              : "bg-accent",
        )}
        style={{ width: `${pct}%` }}
      />
    </div>
  );
}
