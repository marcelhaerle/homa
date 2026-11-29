import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { Switch } from "@/components/ui/switch";
import {
  type ForwardAuthConfig,
  type OIDCConfig,
  fetchAuthSettings,
  updateForwardAuthSettings,
  updateOIDCSettings,
} from "@/lib/api/client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Save } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";

function parseCIDRTextarea(raw: string): string[] {
  return raw
    .split(/[\n,\s]+/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

interface FormFeedbackProps {
  error: unknown;
  savedMessage: string | null;
}

function FormFeedback({ error, savedMessage }: FormFeedbackProps) {
  return (
    <>
      {error instanceof Error && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-elevated px-3.5 py-2.5 text-[13px] text-ink"
        >
          {error.message}
        </div>
      )}
      {savedMessage && (
        <output className="block border-l-2 border-status-ok bg-elevated px-3.5 py-2.5 text-[13px] text-ink">
          {savedMessage}
        </output>
      )}
    </>
  );
}

interface ProvisioningControlsProps {
  idPrefix: string;
  switchLabel: string;
  helperText: string;
  autoProvision: boolean;
  onAutoProvisionChange: (checked: boolean) => void;
  defaultRole: "user" | "admin";
  onDefaultRoleChange: (role: "user" | "admin") => void;
}

function ProvisioningControls({
  idPrefix,
  switchLabel,
  helperText,
  autoProvision,
  onAutoProvisionChange,
  defaultRole,
  onDefaultRoleChange,
}: ProvisioningControlsProps) {
  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
      <div className="flex items-center justify-between gap-3 bg-canvas px-3.5 py-3">
        <div className="space-y-0.5">
          <span className="block text-[12px] font-medium text-ink">Auto-provision users</span>
          <span className="block text-[11px] text-ink-muted">{helperText}</span>
        </div>
        <Switch
          checked={autoProvision}
          aria-label={switchLabel}
          onCheckedChange={onAutoProvisionChange}
        />
      </div>

      <div className="space-y-1.5">
        <label
          htmlFor={`${idPrefix}-default-role`}
          className="block text-[12px] font-medium text-ink-muted"
        >
          Default role for provisioned users
        </label>
        <Select
          id={`${idPrefix}-default-role`}
          value={defaultRole}
          onChange={(e) => onDefaultRoleChange(e.target.value === "admin" ? "admin" : "user")}
        >
          <option value="user">user (read, write, automation)</option>
          <option value="admin">admin (full access including settings)</option>
        </Select>
      </div>
    </div>
  );
}

interface OIDCSettingsFormProps {
  config: OIDCConfig;
  vaultConfigured: boolean;
  vaultError?: string;
  isPrimaryCTA: boolean;
  onActivate: () => void;
}

function OIDCSettingsForm({
  config,
  vaultConfigured,
  vaultError,
  isPrimaryCTA,
  onActivate,
}: OIDCSettingsFormProps) {
  const queryClient = useQueryClient();
  const idPrefix = useId();

  const [enabled, setEnabled] = useState(config.enabled);
  const [displayName, setDisplayName] = useState(config.display_name || "SSO");
  const [issuerURL, setIssuerURL] = useState(config.issuer_url ?? "");
  const [clientID, setClientID] = useState(config.client_id ?? "");
  const [clientSecret, setClientSecret] = useState("");
  const [clearClientSecret, setClearClientSecret] = useState(false);
  const [scopes, setScopes] = useState(config.scopes || "openid profile email");
  const [autoProvision, setAutoProvision] = useState(config.auto_provision);
  const [defaultRole, setDefaultRole] = useState<"user" | "admin">(
    config.default_role === "admin" ? "admin" : "user",
  );
  const [savedMessage, setSavedMessage] = useState<string | null>(null);
  const [copiedCallback, setCopiedCallback] = useState(false);

  useEffect(() => {
    setEnabled(config.enabled);
    setDisplayName(config.display_name || "SSO");
    setIssuerURL(config.issuer_url ?? "");
    setClientID(config.client_id ?? "");
    setClientSecret("");
    setClearClientSecret(false);
    setScopes(config.scopes || "openid profile email");
    setAutoProvision(config.auto_provision);
    setDefaultRole(config.default_role === "admin" ? "admin" : "user");
  }, [config]);

  const mutation = useMutation({
    mutationFn: updateOIDCSettings,
    onSuccess: async () => {
      setClientSecret("");
      setClearClientSecret(false);
      setSavedMessage("OIDC settings saved.");
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["auth", "settings"] }),
        queryClient.invalidateQueries({ queryKey: ["auth", "status"] }),
      ]);
    },
    onError: () => {
      setSavedMessage(null);
    },
  });

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSavedMessage(null);
    mutation.mutate({
      enabled,
      display_name: displayName.trim() || "SSO",
      issuer_url: issuerURL.trim(),
      client_id: clientID.trim(),
      ...(clientSecret ? { client_secret: clientSecret } : {}),
      clear_client_secret: clearClientSecret,
      scopes: scopes.trim() || "openid profile email",
      auto_provision: autoProvision,
      default_role: defaultRole,
    });
  };

  const callbackURI =
    typeof window !== "undefined"
      ? `${window.location.origin}/api/v1/auth/oidc/callback`
      : "/api/v1/auth/oidc/callback";

  const handleCopyCallback = async () => {
    try {
      await navigator.clipboard.writeText(callbackURI);
      setCopiedCallback(true);
      setTimeout(() => setCopiedCallback(false), 2000);
    } catch {
      setCopiedCallback(false);
    }
  };

  return (
    <section className="space-y-6" onFocusCapture={onActivate}>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Identity Provider
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">OpenID Connect (OIDC)</h2>
          <p className="max-w-2xl text-[13px] leading-relaxed text-ink-muted">
            Sign in via Pocket ID, Authentik, Authelia, or any OIDC provider using the
            authorization-code flow with PKCE, state, nonce, and JWKS signature verification. Local
            administrator login always remains available as a fallback.
          </p>
        </div>

        <div className="flex items-center gap-3 pt-1">
          <span className="text-[12px] font-medium text-ink-muted">
            {enabled ? "Enabled" : "Disabled"}
          </span>
          <Switch
            checked={enabled}
            aria-label="Enable OIDC SSO"
            onCheckedChange={(checked) => {
              onActivate();
              setEnabled(checked);
              setSavedMessage(null);
            }}
          />
        </div>
      </div>

      {!vaultConfigured && (
        <div
          role="alert"
          className="border-l-2 border-status-warn bg-surface px-4 py-3 text-[13px] text-ink"
        >
          <p className="font-medium">Secrets vault is not configured</p>
          <p className="mt-1 text-[12px] text-ink-muted">
            {vaultError ||
              "Set HOMA_MASTER_KEY to encrypt an OIDC client secret. Public PKCE clients without a client secret can still be saved."}
          </p>
        </div>
      )}

      <form onSubmit={handleSubmit} className="space-y-5 bg-surface p-6" noValidate>
        <FormFeedback error={mutation.error} savedMessage={savedMessage} />

        <div className="space-y-1.5">
          <span className="block text-[12px] font-medium text-ink-muted">
            Redirect / Callback URI
          </span>
          <div className="flex items-center justify-between gap-3 border border-hairline bg-canvas px-3 py-2">
            <code className="truncate font-mono text-[12px] text-ink">{callbackURI}</code>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => void handleCopyCallback()}
            >
              {copiedCallback ? (
                <Check size={16} strokeWidth={1.5} />
              ) : (
                <Copy size={16} strokeWidth={1.5} />
              )}
              <span>{copiedCallback ? "Copied" : "Copy"}</span>
            </Button>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-display-name`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Provider display name
            </label>
            <Input
              id={`${idPrefix}-display-name`}
              type="text"
              placeholder="Pocket ID"
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-scopes`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Scopes
            </label>
            <Input
              id={`${idPrefix}-scopes`}
              type="text"
              className="font-mono"
              placeholder="openid profile email"
              value={scopes}
              onChange={(e) => setScopes(e.target.value)}
            />
          </div>
        </div>

        <div className="space-y-1.5">
          <label
            htmlFor={`${idPrefix}-issuer`}
            className="block text-[12px] font-medium text-ink-muted"
          >
            Issuer URL
          </label>
          <Input
            id={`${idPrefix}-issuer`}
            type="url"
            className="font-mono"
            placeholder="https://id.homelab.local"
            value={issuerURL}
            onChange={(e) => setIssuerURL(e.target.value)}
          />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-client-id`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Client ID
            </label>
            <Input
              id={`${idPrefix}-client-id`}
              type="text"
              className="font-mono"
              placeholder="homa"
              value={clientID}
              onChange={(e) => setClientID(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <label
                htmlFor={`${idPrefix}-client-secret`}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Client Secret
              </label>
              {config.client_secret_configured && (
                <StatusIndicator tone="ok" label="Configured" className="text-[11px]" />
              )}
            </div>
            <Input
              id={`${idPrefix}-client-secret`}
              type="password"
              autoComplete="new-password"
              placeholder={
                config.client_secret_configured
                  ? "Leave blank to keep stored secret"
                  : "Optional for PKCE"
              }
              value={clientSecret}
              onChange={(e) => {
                setClientSecret(e.target.value);
                if (e.target.value) {
                  setClearClientSecret(false);
                }
              }}
            />
          </div>
        </div>

        {config.client_secret_configured && (
          <div className="flex items-center gap-2.5">
            <Checkbox
              id={`${idPrefix}-clear-secret`}
              checked={clearClientSecret}
              onChange={(e) => {
                setClearClientSecret(e.target.checked);
                if (e.target.checked) {
                  setClientSecret("");
                }
              }}
            />
            <label
              htmlFor={`${idPrefix}-clear-secret`}
              className="cursor-pointer text-[12px] text-ink-muted"
            >
              Clear stored client secret on save
            </label>
          </div>
        )}

        <ProvisioningControls
          idPrefix={idPrefix}
          switchLabel="OIDC auto-provision users"
          helperText="Create accounts automatically for new OIDC identities"
          autoProvision={autoProvision}
          onAutoProvisionChange={setAutoProvision}
          defaultRole={defaultRole}
          onDefaultRoleChange={setDefaultRole}
        />

        <div className="pt-1">
          <Button
            type="submit"
            variant={isPrimaryCTA ? "primary" : "secondary"}
            size="sm"
            disabled={mutation.isPending}
          >
            <Save size={16} strokeWidth={1.5} />
            <span>{mutation.isPending ? "Saving..." : "Save OIDC Settings"}</span>
          </Button>
        </div>
      </form>
    </section>
  );
}

interface ForwardAuthSettingsFormProps {
  config: ForwardAuthConfig;
  isPrimaryCTA: boolean;
  onActivate: () => void;
}

function ForwardAuthSettingsForm({
  config,
  isPrimaryCTA,
  onActivate,
}: ForwardAuthSettingsFormProps) {
  const queryClient = useQueryClient();
  const idPrefix = useId();

  const [enabled, setEnabled] = useState(config.enabled);
  const [userHeader, setUserHeader] = useState(config.user_header ?? "");
  const [emailHeader, setEmailHeader] = useState(config.email_header ?? "");
  const [nameHeader, setNameHeader] = useState(config.name_header ?? "");
  const [trustedCIDRsText, setTrustedCIDRsText] = useState(
    (config.trusted_proxy_cidrs ?? []).join("\n"),
  );
  const [autoProvision, setAutoProvision] = useState(config.auto_provision);
  const [defaultRole, setDefaultRole] = useState<"user" | "admin">(
    config.default_role === "admin" ? "admin" : "user",
  );
  const [savedMessage, setSavedMessage] = useState<string | null>(null);

  useEffect(() => {
    setEnabled(config.enabled);
    setUserHeader(config.user_header ?? "");
    setEmailHeader(config.email_header ?? "");
    setNameHeader(config.name_header ?? "");
    setTrustedCIDRsText((config.trusted_proxy_cidrs ?? []).join("\n"));
    setAutoProvision(config.auto_provision);
    setDefaultRole(config.default_role === "admin" ? "admin" : "user");
  }, [config]);

  const mutation = useMutation({
    mutationFn: updateForwardAuthSettings,
    onSuccess: async () => {
      setSavedMessage("Forward-Auth settings saved.");
      await queryClient.invalidateQueries({ queryKey: ["auth", "settings"] });
    },
    onError: () => {
      setSavedMessage(null);
    },
  });

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSavedMessage(null);
    mutation.mutate({
      enabled,
      user_header: userHeader.trim(),
      email_header: emailHeader.trim(),
      name_header: nameHeader.trim(),
      trusted_proxy_cidrs: parseCIDRTextarea(trustedCIDRsText),
      auto_provision: autoProvision,
      default_role: defaultRole,
    });
  };

  return (
    <section className="space-y-6" onFocusCapture={onActivate}>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
            Reverse Proxy
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-ink">Forward-Auth Headers</h2>
          <p className="max-w-2xl text-[13px] leading-relaxed text-ink-muted">
            Authenticate transparently from reverse proxies such as Caddy, Traefik, Authelia, or
            Authentik Outpost. Forward-Auth headers are trusted exclusively when the direct
            connection originates from a configured proxy CIDR.
          </p>
        </div>

        <div className="flex items-center gap-3 pt-1">
          <span className="text-[12px] font-medium text-ink-muted">
            {enabled ? "Enabled" : "Disabled"}
          </span>
          <Switch
            checked={enabled}
            aria-label="Enable Forward-Auth"
            onCheckedChange={(checked) => {
              onActivate();
              setEnabled(checked);
              setSavedMessage(null);
            }}
          />
        </div>
      </div>

      <form onSubmit={handleSubmit} className="space-y-5 bg-surface p-6" noValidate>
        <FormFeedback error={mutation.error} savedMessage={savedMessage} />

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-user-header`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              User header
            </label>
            <Input
              id={`${idPrefix}-user-header`}
              type="text"
              className="font-mono"
              placeholder="Remote-User"
              value={userHeader}
              onChange={(e) => setUserHeader(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-email-header`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Email header
            </label>
            <Input
              id={`${idPrefix}-email-header`}
              type="text"
              className="font-mono"
              placeholder="Remote-Email"
              value={emailHeader}
              onChange={(e) => setEmailHeader(e.target.value)}
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${idPrefix}-name-header`}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Display name header
            </label>
            <Input
              id={`${idPrefix}-name-header`}
              type="text"
              className="font-mono"
              placeholder="Remote-Name"
              value={nameHeader}
              onChange={(e) => setNameHeader(e.target.value)}
            />
          </div>
        </div>

        <div className="space-y-1.5">
          <label
            htmlFor={`${idPrefix}-cidrs`}
            className="block text-[12px] font-medium text-ink-muted"
          >
            Trusted proxy CIDRs
          </label>
          <textarea
            id={`${idPrefix}-cidrs`}
            rows={3}
            placeholder={"172.18.0.0/16\n10.0.10.3/32\n127.0.0.1/32"}
            value={trustedCIDRsText}
            onChange={(e) => setTrustedCIDRsText(e.target.value)}
            className="w-full border border-hairline bg-canvas px-3 py-2 font-mono text-[13px] text-ink placeholder:text-ink-subtle transition-colors duration-150 focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          />
          <p className="text-[11px] text-ink-muted">
            One IPv4 or IPv6 CIDR per line (or comma-separated). Requests from any peer IP outside
            these CIDRs ignore all identity headers.
          </p>
        </div>

        <ProvisioningControls
          idPrefix={idPrefix}
          switchLabel="Forward-Auth auto-provision users"
          helperText="Create accounts automatically for trusted proxy users"
          autoProvision={autoProvision}
          onAutoProvisionChange={setAutoProvision}
          defaultRole={defaultRole}
          onDefaultRoleChange={setDefaultRole}
        />

        <div className="pt-1">
          <Button
            type="submit"
            variant={isPrimaryCTA ? "primary" : "secondary"}
            size="sm"
            disabled={mutation.isPending}
          >
            <Save size={16} strokeWidth={1.5} />
            <span>{mutation.isPending ? "Saving..." : "Save Forward-Auth Settings"}</span>
          </Button>
        </div>
      </form>
    </section>
  );
}

export function AuthenticationSection() {
  const [activeSection, setActiveSection] = useState<"oidc" | "forward_auth">("oidc");

  const settingsQuery = useQuery({
    queryKey: ["auth", "settings"],
    queryFn: fetchAuthSettings,
    retry: false,
  });

  if (settingsQuery.isLoading) {
    return (
      <div aria-label="Loading authentication settings" className="max-w-3xl space-y-6">
        <div className="h-48 w-full animate-pulse bg-surface" />
        <div className="h-48 w-full animate-pulse bg-surface" />
      </div>
    );
  }

  if (settingsQuery.isError || !settingsQuery.data) {
    return (
      <div
        role="alert"
        className="max-w-3xl border-l-2 border-status-err bg-surface px-4 py-4 text-[13px] text-ink"
      >
        {settingsQuery.error instanceof Error
          ? settingsQuery.error.message
          : "Failed to load authentication settings."}
      </div>
    );
  }

  return (
    <div className="max-w-3xl space-y-10">
      <OIDCSettingsForm
        config={settingsQuery.data.oidc}
        vaultConfigured={settingsQuery.data.vault_configured}
        vaultError={settingsQuery.data.vault_error}
        isPrimaryCTA={activeSection === "oidc"}
        onActivate={() => setActiveSection("oidc")}
      />

      <ForwardAuthSettingsForm
        config={settingsQuery.data.forward_auth}
        isPrimaryCTA={activeSection === "forward_auth"}
        onActivate={() => setActiveSection("forward_auth")}
      />
    </div>
  );
}
