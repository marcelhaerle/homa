import { AuthLayout } from "@/components/layout/AuthLayout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { loginWithPassword } from "@/lib/api/client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { type FormEvent, useId, useState } from "react";

export function LoginPage() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  const emailId = useId();
  const passwordId = useId();

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const mutation = useMutation({
    mutationFn: loginWithPassword,
    onSuccess: async (user) => {
      queryClient.setQueryData(["auth", "status"], {
        initialized: true,
        authenticated: true,
        user,
      });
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

  const errorMessage =
    validationError ?? (mutation.error instanceof Error ? mutation.error.message : null);

  return (
    <AuthLayout
      eyebrow="Local Authentication"
      title="Sign in to Homa"
      description="Enter your operator credentials to access inventory, discovery, and automation controls."
    >
      <form onSubmit={handleSubmit} className="space-y-5" noValidate>
        {errorMessage && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-elevated px-3.5 py-2.5 text-[13px] text-ink"
          >
            {errorMessage}
          </div>
        )}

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
          variant="primary"
          size="md"
          disabled={mutation.isPending}
          className="w-full"
        >
          {mutation.isPending ? "Signing in..." : "Sign in"}
        </Button>
      </form>
    </AuthLayout>
  );
}
