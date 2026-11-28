import { Button } from "@/components/ui/button";
import { X } from "lucide-react";
import { type ReactNode, useEffect, useId } from "react";

interface DrawerProps {
  open: boolean;
  title: string;
  description?: string;
  size?: "md" | "lg";
  onClose: () => void;
  children: ReactNode;
}

export function Drawer({ open, title, description, size = "md", onClose, children }: DrawerProps) {
  const titleId = useId();
  const descriptionId = useId();

  useEffect(() => {
    if (!open) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, onClose]);

  if (!open) {
    return null;
  }

  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <button
        type="button"
        aria-label="Dismiss drawer backdrop"
        onClick={onClose}
        className="fixed inset-0 bg-black/60"
      />
      <dialog
        open
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        className={`relative z-10 m-0 flex h-full w-full flex-col border-l border-hairline bg-elevated p-0 text-ink ${
          size === "lg" ? "max-w-2xl" : "max-w-lg"
        }`}
      >
        <div className="flex items-start justify-between gap-4 border-b border-hairline px-6 py-5">
          <div className="space-y-1">
            <h2 id={titleId} className="text-[16px] font-semibold tracking-tight text-ink">
              {title}
            </h2>
            {description && (
              <p id={descriptionId} className="text-[13px] leading-relaxed text-ink-muted">
                {description}
              </p>
            )}
          </div>
          <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close drawer">
            <X size={16} strokeWidth={1.5} />
          </Button>
        </div>

        <div className="flex-1 overflow-y-auto px-6 py-6">{children}</div>
      </dialog>
    </div>
  );
}
