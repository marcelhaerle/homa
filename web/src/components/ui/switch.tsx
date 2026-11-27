import { cn } from "@/lib/utils";
import type { ButtonHTMLAttributes } from "react";

interface SwitchProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, "onChange"> {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
}

export function Switch({ checked, onCheckedChange, disabled, className, ...props }: SwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onCheckedChange(!checked)}
      className={cn(
        "relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center border transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-not-allowed disabled:opacity-50",
        checked ? "border-accent bg-accent" : "border-hairline bg-canvas",
        className,
      )}
      {...props}
    >
      <span
        aria-hidden="true"
        className={cn(
          "block h-3.5 w-3.5 transition-transform duration-150",
          checked ? "translate-x-[18px] bg-white" : "translate-x-[2px] bg-ink-muted",
        )}
      />
    </button>
  );
}
