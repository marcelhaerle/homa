import { Button } from "@/components/ui/button";
import { useTheme } from "@/lib/theme";
import { Moon, Sun } from "lucide-react";
import type { ReactNode } from "react";

interface AuthLayoutProps {
  eyebrow: string;
  title: string;
  description: string;
  children: ReactNode;
}

export function AuthLayout({ eyebrow, title, description, children }: AuthLayoutProps) {
  const { theme, toggleTheme } = useTheme();

  return (
    <div className="flex min-h-screen flex-col bg-canvas text-ink">
      <header className="flex h-12 items-center justify-between px-4 lg:px-8">
        <div className="flex items-center gap-2.5 text-sm font-semibold tracking-tight text-ink">
          <span aria-hidden="true" className="inline-block h-2.5 w-2.5 shrink-0 bg-accent" />
          <span>Homa</span>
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
      </header>

      <main className="flex flex-1 items-center justify-center px-4 py-10">
        <section className="w-full max-w-md space-y-6 bg-surface p-8">
          <div className="space-y-2">
            <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
              {eyebrow}
            </p>
            <h1 className="text-xl font-semibold tracking-tight text-ink">{title}</h1>
            <p className="text-[13px] leading-relaxed text-ink-muted">{description}</p>
          </div>

          {children}
        </section>
      </main>
    </div>
  );
}
