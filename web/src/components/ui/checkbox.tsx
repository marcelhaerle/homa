import { cn } from "@/lib/utils";
import { Check } from "lucide-react";
import type { InputHTMLAttributes } from "react";

export interface CheckboxProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "type"> {
  checked: boolean;
}

export function Checkbox({ checked, className, ...props }: CheckboxProps) {
  return (
    <span className="relative inline-flex h-4 w-4 shrink-0 items-center justify-center">
      <input
        type="checkbox"
        checked={checked}
        className={cn(
          "peer h-4 w-4 cursor-pointer appearance-none border border-hairline bg-canvas transition-colors duration-150 checked:border-accent checked:bg-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-not-allowed disabled:opacity-50",
          className,
        )}
        {...props}
      />
      {checked && (
        <Check
          size={12}
          strokeWidth={2}
          aria-hidden="true"
          className="pointer-events-none absolute text-accent-fg"
        />
      )}
    </span>
  );
}
