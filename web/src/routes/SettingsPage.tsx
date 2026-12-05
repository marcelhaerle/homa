import { AuthenticationSection } from "@/components/settings/AuthenticationSection";
import { MonitoringRetentionSection } from "@/components/settings/MonitoringRetentionSection";
import { WebhooksSection } from "@/components/settings/WebhooksSection";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Modal } from "@/components/ui/modal";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type APIToken,
  type CreatedAPIToken,
  createAPIToken,
  listAPITokens,
  revokeAPIToken,
} from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Bell, Check, Copy, KeyRound, Plus, ShieldCheck, Trash2 } from "lucide-react";
import { type FormEvent, useId, useState } from "react";

const SCOPE_OPTIONS = [
  { id: "read", label: "read", description: "Read inventory, status, and discovery data" },
  { id: "write", label: "write", description: "Modify inventory entities and triage inbox items" },
  { id: "automation", label: "automation", description: "Run Plan & Apply against targets" },
  { id: "admin", label: "admin", description: "Full access including API tokens and settings" },
] as const;

function formatTimestamp(iso?: string): string {
  if (!iso) {
    return "Never";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return `${date.toISOString().replace("T", " ").slice(0, 19)} UTC`;
}

function resolveTokenStatus(token: APIToken): {
  label: string;
  tone: "ok" | "err";
  active: boolean;
} {
  if (token.revoked_at) {
    return { label: "Revoked", tone: "err", active: false };
  }
  return { label: "Active", tone: "ok", active: true };
}

type SettingsTab = "tokens" | "auth" | "webhooks" | "monitoring";

export function SettingsPage() {
  const queryClient = useQueryClient();
  const tokenNameId = useId();
  const [activeTab, setActiveTab] = useState<SettingsTab>("tokens");

  const [showCreateForm, setShowCreateForm] = useState(false);
  const [name, setName] = useState("");
  const [selectedScopes, setSelectedScopes] = useState<string[]>(["read"]);
  const [formError, setFormError] = useState<string | null>(null);

  const [revealedToken, setRevealedToken] = useState<CreatedAPIToken | null>(null);
  const [copied, setCopied] = useState(false);
  const [tokenToRevoke, setTokenToRevoke] = useState<APIToken | null>(null);

  const tokensQuery = useQuery({
    queryKey: ["auth", "tokens"],
    queryFn: listAPITokens,
    retry: false,
  });

  const createMutation = useMutation({
    mutationFn: createAPIToken,
    onSuccess: async (created) => {
      setRevealedToken(created);
      setCopied(false);
      setName("");
      setSelectedScopes(["read"]);
      setFormError(null);
      setShowCreateForm(false);
      await queryClient.invalidateQueries({ queryKey: ["auth", "tokens"] });
    },
  });

  const revokeMutation = useMutation({
    mutationFn: revokeAPIToken,
    onSuccess: async () => {
      setTokenToRevoke(null);
      await queryClient.invalidateQueries({ queryKey: ["auth", "tokens"] });
    },
  });

  const toggleScope = (scope: string) => {
    setSelectedScopes((prev) =>
      prev.includes(scope) ? prev.filter((item) => item !== scope) : [...prev, scope],
    );
  };

  const handleCreateSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);

    if (!name.trim()) {
      setFormError("Token name is required.");
      return;
    }
    if (selectedScopes.length === 0) {
      setFormError("Select at least one scope.");
      return;
    }

    createMutation.mutate({
      name: name.trim(),
      scopes: selectedScopes,
    });
  };

  const handleCopySecret = async () => {
    if (!revealedToken) {
      return;
    }
    try {
      await navigator.clipboard.writeText(revealedToken.secret);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  const tokens = tokensQuery.data ?? [];
  const createErrorMessage =
    formError ?? (createMutation.error instanceof Error ? createMutation.error.message : null);

  return (
    <div className="max-w-5xl space-y-8">
      <div
        role="tablist"
        aria-label="Settings sections"
        className="flex items-center gap-6 border-b border-hairline"
      >
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "tokens"}
          onClick={() => setActiveTab("tokens")}
          className={cn(
            "-mb-px flex cursor-pointer items-center gap-2 border-b-2 pb-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "tokens"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <KeyRound size={16} strokeWidth={1.5} />
          <span>API Tokens</span>
        </button>

        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "auth"}
          onClick={() => setActiveTab("auth")}
          className={cn(
            "-mb-px flex cursor-pointer items-center gap-2 border-b-2 pb-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "auth"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <ShieldCheck size={16} strokeWidth={1.5} />
          <span>Authentication</span>
        </button>

        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "webhooks"}
          onClick={() => setActiveTab("webhooks")}
          className={cn(
            "-mb-px flex cursor-pointer items-center gap-2 border-b-2 pb-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "webhooks"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <Bell size={16} strokeWidth={1.5} />
          <span>Outgoing Webhooks</span>
        </button>

        <button
          type="button"
          role="tab"
          aria-selected={activeTab === "monitoring"}
          onClick={() => setActiveTab("monitoring")}
          className={cn(
            "-mb-px flex cursor-pointer items-center gap-2 border-b-2 pb-3 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
            activeTab === "monitoring"
              ? "border-accent text-ink"
              : "border-transparent text-ink-muted hover:text-ink",
          )}
        >
          <Activity size={16} strokeWidth={1.5} />
          <span>Monitoring</span>
        </button>
      </div>

      {activeTab === "auth" ? (
        <AuthenticationSection />
      ) : activeTab === "webhooks" ? (
        <WebhooksSection />
      ) : activeTab === "monitoring" ? (
        <MonitoringRetentionSection />
      ) : (
        <div className="space-y-8">
          <section className="flex flex-wrap items-end justify-between gap-4">
            <div className="space-y-1">
              <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Access Control
              </p>
              <h2 className="text-xl font-semibold tracking-tight text-ink">API Tokens</h2>
              <p className="max-w-2xl text-[13px] leading-relaxed text-ink-muted">
                Create named, scoped bearer tokens for scripts, Ansible playbooks, and CLI
                automation. Tokens are stored hashed and displayed once at creation.
              </p>
            </div>

            {!showCreateForm && tokens.length > 0 && (
              <Button
                variant="primary"
                size="sm"
                onClick={() => {
                  setFormError(null);
                  setShowCreateForm(true);
                }}
              >
                <Plus size={16} strokeWidth={1.5} />
                <span>Create API Token</span>
              </Button>
            )}
          </section>

          {showCreateForm && (
            <section className="max-w-xl space-y-5 bg-surface p-6">
              <div className="space-y-1">
                <h3 className="text-[14px] font-semibold text-ink">New API Token</h3>
                <p className="text-[12px] text-ink-muted">
                  Choose a descriptive label and the minimal scopes required by your workflow.
                </p>
              </div>

              <form onSubmit={handleCreateSubmit} className="space-y-5" noValidate>
                {createErrorMessage && (
                  <div
                    role="alert"
                    className="border-l-2 border-status-err bg-elevated px-3.5 py-2.5 text-[13px] text-ink"
                  >
                    {createErrorMessage}
                  </div>
                )}

                <div className="space-y-1.5">
                  <label
                    htmlFor={tokenNameId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Token name
                  </label>
                  <Input
                    id={tokenNameId}
                    type="text"
                    placeholder="e.g. Ansible Inventory Sync"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                  />
                </div>

                <fieldset className="space-y-2.5">
                  <legend className="text-[12px] font-medium text-ink-muted">Scopes</legend>
                  <div className="space-y-2">
                    {SCOPE_OPTIONS.map((scope) => {
                      const checked = selectedScopes.includes(scope.id);
                      const checkboxId = `${tokenNameId}-scope-${scope.id}`;
                      const descId = `${tokenNameId}-scope-desc-${scope.id}`;
                      return (
                        <div
                          key={scope.id}
                          className="flex items-start gap-3 bg-canvas px-3 py-2.5 transition-colors duration-150 hover:bg-elevated/60"
                        >
                          <Checkbox
                            id={checkboxId}
                            checked={checked}
                            aria-describedby={descId}
                            onChange={() => toggleScope(scope.id)}
                            className="mt-0.5"
                          />
                          <div className="space-y-0.5">
                            <label
                              htmlFor={checkboxId}
                              className="block cursor-pointer font-mono text-[12px] font-medium text-ink"
                            >
                              {scope.label}
                            </label>
                            <p id={descId} className="text-[12px] text-ink-muted">
                              {scope.description}
                            </p>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </fieldset>

                <div className="flex items-center gap-3 pt-1">
                  <Button
                    type="submit"
                    variant="primary"
                    size="sm"
                    disabled={createMutation.isPending}
                  >
                    <KeyRound size={16} strokeWidth={1.5} />
                    <span>{createMutation.isPending ? "Generating..." : "Generate token"}</span>
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setShowCreateForm(false);
                      setFormError(null);
                    }}
                  >
                    Cancel
                  </Button>
                </div>
              </form>
            </section>
          )}

          <section className="space-y-3">
            {tokensQuery.isLoading && (
              <div aria-label="Loading API tokens" className="space-y-2">
                <div className="h-10 w-full animate-pulse bg-surface" />
                <div className="h-10 w-full animate-pulse bg-surface" />
              </div>
            )}

            {tokensQuery.isError && (
              <div
                role="alert"
                className="border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink-muted"
              >
                {tokensQuery.error instanceof Error
                  ? tokensQuery.error.message
                  : "Failed to load API tokens."}
              </div>
            )}

            {!tokensQuery.isLoading && !tokensQuery.isError && tokens.length === 0 && (
              <div className="space-y-3 bg-surface px-6 py-8">
                <p className="text-[14px] font-medium text-ink">No API tokens created yet</p>
                <p className="max-w-md text-[13px] text-ink-muted">
                  Generate a scoped bearer token to authenticate scripts and external tooling
                  against Homa&apos;s OpenAPI endpoints.
                </p>
                {!showCreateForm && (
                  <div className="pt-1">
                    <Button variant="primary" size="sm" onClick={() => setShowCreateForm(true)}>
                      <Plus size={16} strokeWidth={1.5} />
                      <span>Create API Token</span>
                    </Button>
                  </div>
                )}
              </div>
            )}

            {!tokensQuery.isLoading && !tokensQuery.isError && tokens.length > 0 && (
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-[13px]">
                  <thead className="sticky top-0 z-10">
                    <tr className="border-b border-hairline bg-surface text-[11px] uppercase tracking-wider text-ink-subtle">
                      <th className="h-9 px-3 font-medium">Name</th>
                      <th className="h-9 px-3 font-medium">Prefix</th>
                      <th className="h-9 px-3 font-medium">Scopes</th>
                      <th className="h-9 px-3 font-medium">Status</th>
                      <th className="h-9 px-3 font-medium">Last Used</th>
                      <th className="h-9 px-3 font-medium">Created</th>
                      <th className="h-9 px-3 text-right font-medium">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {tokens.map((token) => {
                      const status = resolveTokenStatus(token);
                      return (
                        <tr
                          key={token.id}
                          className="h-10 border-b border-hairline transition-colors duration-150 hover:bg-surface"
                        >
                          <td className="px-3 font-medium text-ink">{token.name}</td>
                          <td className="px-3 font-mono text-[12px] text-ink-muted">
                            {token.token_prefix}
                          </td>
                          <td className="px-3">
                            <div className="flex flex-wrap gap-1.5">
                              {(token.scopes ?? []).map((scope) => (
                                <span
                                  key={scope}
                                  className="bg-elevated px-1.5 py-0.5 font-mono text-[11px] text-ink-muted"
                                >
                                  {scope}
                                </span>
                              ))}
                            </div>
                          </td>
                          <td className="px-3">
                            <StatusIndicator tone={status.tone} label={status.label} />
                          </td>
                          <td className="px-3 font-mono text-[12px] tabular-nums text-ink-muted">
                            {token.last_used_at ? (
                              <span>
                                {formatTimestamp(token.last_used_at)}
                                {token.last_used_ip ? ` · ${token.last_used_ip}` : ""}
                              </span>
                            ) : (
                              "Never"
                            )}
                          </td>
                          <td className="px-3 font-mono text-[12px] tabular-nums text-ink-muted">
                            {formatTimestamp(token.created_at)}
                          </td>
                          <td className="px-3 text-right">
                            {status.active && (
                              <Button
                                variant="destructive"
                                size="sm"
                                aria-label={`Revoke ${token.name}`}
                                onClick={() => setTokenToRevoke(token)}
                              >
                                <Trash2 size={16} strokeWidth={1.5} />
                                <span>Revoke</span>
                              </Button>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </section>

          <Modal
            open={revealedToken !== null}
            title="API Token Created"
            description={
              revealedToken
                ? `Token "${revealedToken.token.name}" is ready for bearer authentication.`
                : undefined
            }
            onClose={() => {
              setRevealedToken(null);
              setCopied(false);
            }}
          >
            {revealedToken && (
              <div className="space-y-4">
                <div className="border-l-2 border-status-warn bg-surface px-3.5 py-2.5 text-[12px] text-ink">
                  Copy and store this secret now. It is stored hashed in SQLite and will not be
                  shown again.
                </div>

                <div className="flex items-center justify-between gap-3 border border-hairline bg-canvas px-3 py-2.5">
                  <code className="break-all font-mono text-[12px] text-ink">
                    {revealedToken.secret}
                  </code>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => void handleCopySecret()}
                    aria-label="Copy API token secret"
                  >
                    {copied ? (
                      <Check size={16} strokeWidth={1.5} />
                    ) : (
                      <Copy size={16} strokeWidth={1.5} />
                    )}
                    <span>{copied ? "Copied" : "Copy"}</span>
                  </Button>
                </div>

                <div className="flex justify-end">
                  <Button
                    variant="primary"
                    size="sm"
                    onClick={() => {
                      setRevealedToken(null);
                      setCopied(false);
                    }}
                  >
                    Done
                  </Button>
                </div>
              </div>
            )}
          </Modal>

          <Modal
            open={tokenToRevoke !== null}
            title="Revoke API Token"
            description={
              tokenToRevoke
                ? `Revoking "${tokenToRevoke.name}" (${tokenToRevoke.token_prefix}) cannot be undone. Any client presenting this token will immediately receive 401 Unauthorized.`
                : undefined
            }
            onClose={() => setTokenToRevoke(null)}
          >
            {tokenToRevoke && (
              <div className="space-y-4">
                {revokeMutation.error instanceof Error && (
                  <div
                    role="alert"
                    className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
                  >
                    {revokeMutation.error.message}
                  </div>
                )}

                <div className="flex justify-end gap-3">
                  <Button variant="secondary" size="sm" onClick={() => setTokenToRevoke(null)}>
                    Cancel
                  </Button>
                  <Button
                    size="sm"
                    disabled={revokeMutation.isPending}
                    onClick={() => revokeMutation.mutate(tokenToRevoke.id)}
                    className="bg-status-err text-white hover:bg-status-err/90"
                  >
                    {revokeMutation.isPending ? "Revoking..." : "Revoke token"}
                  </Button>
                </div>
              </div>
            )}
          </Modal>
        </div>
      )}
    </div>
  );
}
