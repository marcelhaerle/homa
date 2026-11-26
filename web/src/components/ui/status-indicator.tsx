import { cn } from "@/lib/utils";

type StatusTone = "ok" | "warn" | "err" | "neutral";

const toneClasses: Record<StatusTone, string> = {
  ok: "bg-status-ok",
  warn: "bg-status-warn",
  err: "bg-status-err",
  neutral: "bg-ink-subtle",
};

interface StatusIndicatorProps {
  tone: StatusTone;
  label: string;
  className?: string;
}

export function StatusIndicator({ tone, label, className }: StatusIndicatorProps) {
  return (
    <span className={cn("inline-flex items-center gap-2 text-[13px] text-ink", className)}>
      <span
        aria-hidden="true"
        className={cn("inline-block h-1.5 w-1.5 shrink-0", toneClasses[tone])}
      />
      <span>{label}</span>
    </span>
  );
}
