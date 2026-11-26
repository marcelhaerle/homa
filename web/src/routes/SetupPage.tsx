import { AuthLayout } from "@/components/layout/AuthLayout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { bootstrapAdmin } from "@/lib/api/client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { type FormEvent, useId, useState } from "react";

export function SetupPage() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  const nameId = useId();
  const emailId = useId();
  const passwordId = useId();
  const confirmId = useId();

  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const mutation = useMutation({
    mutationFn: bootstrapAdmin,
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

    if (!displayName.trim()) {
      setValidationError("Display name is required.");
      return;
    }
    if (!email.trim()) {
      setValidationError("Email address is required.");
      return;
    }
    if (password.length < 8) {
      setValidationError("Password must be at least 8 characters.");
      return;
    }
    if (password !== confirmPassword) {
      setValidationError("Passwords do not match.");
      return;
    }

    mutation.mutate({
      display_name: displayName.trim(),
      email: email.trim(),
      password,
    });
  };

  const errorMessage =
    validationError ?? (mutation.error instanceof Error ? mutation.error.message : null);

  return (
    <AuthLayout
      eyebrow="First-Run Setup"
      title="Create initial administrator"
      description="Configure the first local administrator account for this Homa instance. Setup locks permanently once completed."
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
          <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
            Display name
          </label>
          <Input
            id={nameId}
            type="text"
            autoComplete="name"
            placeholder="Lab Operator"
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            required
          />
        </div>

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
            autoComplete="new-password"
            placeholder="Minimum 8 characters"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor={confirmId} className="block text-[12px] font-medium text-ink-muted">
            Confirm password
          </label>
          <Input
            id={confirmId}
            type="password"
            autoComplete="new-password"
            placeholder="Repeat password"
            value={confirmPassword}
            onChange={(e) => setConfirmPassword(e.target.value)}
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
          {mutation.isPending ? "Creating account..." : "Create administrator account"}
        </Button>
      </form>
    </AuthLayout>
  );
}
