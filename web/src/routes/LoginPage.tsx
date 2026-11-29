import { AuthLayout } from "@/components/layout/AuthLayout";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type AuthStatus, type OIDCStatus, loginWithPassword } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { ShieldCheck } from "lucide-react";
import { type FormEvent, useId, useMemo, useState } from "react";

interface LoginPageProps {
  oidc?: OIDCStatus;
}

export function LoginPage({ oidc: oidcProp }: LoginPageProps = {}) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });

  const emailId = useId();
  const passwordId = useId();

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const cachedStatus = queryClient.getQueryData<AuthStatus>(["auth", "status"]);
  const oidc = oidcProp ?? cachedStatus?.oidc;

  const ssoError = useMemo(() => {
    const params = new URLSearchParams(searchStr);
    const raw = params.get("sso_error");
    return raw && raw.trim().length > 0 ? raw.trim() : null;
  }, [searchStr]);

  const mutation = useMutation({
    mutationFn: loginWithPassword,
    onSuccess: async (user) => {
      queryClient.setQueryData<AuthStatus>(["auth", "status"], (prev) => ({
        initialized: true,
        authenticated: true,
        auth_method: "session",
        user,
        oidc: prev?.oidc,
      }));
      await navigate({ to: "/", replace: true });
    },
  });

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    if (!email.trim() || !password) {
      setValidationError("Email address and password are required.");
      return;
    }

    mutation.mutate({
      email: email.trim(),
      password,
    });
  };

  const oidcEnabled = Boolean(oidc?.enabled);
  const oidcDisplayName = oidc?.display_name?.trim() || "SSO";
  const oidcLoginURL = oidc?.login_url || "/api/v1/auth/oidc/login";

  const errorMessage =
    validationError ??
    (mutation.error instanceof Error ? mutation.error.message : null) ??
    ssoError;

  return (
    <AuthLayout
      eyebrow={oidcEnabled ? "Authentication" : "Local Authentication"}
      title="Sign in to Homa"
      description="Enter your operator credentials to access inventory, discovery, and automation controls."
    >
      <div className="space-y-6">
        {errorMessage && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-elevated px-3.5 py-2.5 text-[13px] text-ink"
          >
            {errorMessage}
          </div>
        )}

        {oidcEnabled && (
          <div className="space-y-5">
            <a
              href={oidcLoginURL}
              className={cn(buttonVariants({ variant: "primary", size: "md" }), "w-full")}
            >
              <ShieldCheck size={16} strokeWidth={1.5} />
              <span>Sign in with {oidcDisplayName}</span>
            </a>

            <div className="flex items-center gap-3 text-[11px] uppercase tracking-wider text-ink-subtle">
              <span className="h-px flex-1 bg-hairline" />
              <span>or local account</span>
              <span className="h-px flex-1 bg-hairline" />
            </div>
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-5" noValidate>
          <div className="space-y-1.5">
            <label htmlFor={emailId} className="block text-[12px] font-medium text-ink-muted">
              Email address
            </label>
            <Input
              id={emailId}
              type="email"
              autoComplete="email"
              placeholder="admin@homelab.local"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              required
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={passwordId} className="block text-[12px] font-medium text-ink-muted">
              Password
            </label>
            <Input
              id={passwordId}
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
          </div>

          <Button
            type="submit"
            variant={oidcEnabled ? "secondary" : "primary"}
            size="md"
            disabled={mutation.isPending}
            className="w-full"
          >
            {mutation.isPending ? "Signing in..." : "Sign in"}
          </Button>
        </form>
      </div>
    </AuthLayout>
  );
}
