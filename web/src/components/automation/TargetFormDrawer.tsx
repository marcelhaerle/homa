import { EntityChecksPauseSection } from "@/components/checks/EntityChecksPauseSection";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { EntityWikiSection } from "@/components/wiki/EntityWikiSection";
import {
  type AutomationProvider,
  type AutomationTarget,
  type UpdateAutomationTargetPayload,
  createAutomationTarget,
  updateAutomationTarget,
} from "@/lib/api/client";
import {
  CADDY_DELIVERY_MODE_OPTIONS,
  type CaddyDeliveryModeValue,
  PROVIDER_OPTIONS,
  type ProviderTypeValue,
} from "@/lib/automation";
import { cn } from "@/lib/utils";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { KeyRound, RotateCw, Trash2 } from "lucide-react";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

interface TargetFormDrawerProps {
  open: boolean;
  target?: AutomationTarget | null;
  providers?: AutomationProvider[];
  vaultConfigured: boolean;
  vaultError?: string;
  onClose: () => void;
}

interface SecretFieldDef {
  key: string;
  label: string;
  required: boolean;
  multiline?: boolean;
  placeholder: string;
  helperText: string;
}

function getSecretFieldsForSelection(
  providerType: ProviderTypeValue,
  deliveryMode: CaddyDeliveryModeValue,
): SecretFieldDef[] {
  if (providerType === "technitium_dns") {
    return [
      {
        key: "api_token",
        label: "API Token",
        required: true,
        placeholder: "Enter Technitium API token",
        helperText: "Encrypted at rest with AES-256-GCM; write-only after save.",
      },
    ];
  }
  if (providerType === "miniprox") {
    return [
      {
        key: "api_token",
        label: "API Token",
        required: true,
        placeholder: "Enter miniprox Bearer API token",
        helperText:
          "Sent as Authorization: Bearer on /api/v1/routes requests; encrypted at rest with AES-256-GCM.",
      },
    ];
  }
  if (deliveryMode === "admin_api") {
    return [
      {
        key: "admin_api_token",
        label: "Admin API Token (optional)",
        required: false,
        placeholder: "Optional bearer token for proxied Admin API",
        helperText: "Sent as Authorization: Bearer when Caddy Admin API requires authentication.",
      },
    ];
  }
  if (deliveryMode === "ssh_sftp") {
    return [
      {
        key: "ssh_private_key",
        label: "SSH Private Key",
        required: true,
        multiline: true,
        placeholder: "-----BEGIN OPENSSH PRIVATE KEY-----\n...",
        helperText: "OpenSSH or PEM private key encrypted at rest with AES-256-GCM.",
      },
      {
        key: "ssh_passphrase",
        label: "SSH Key Passphrase (optional)",
        required: false,
        placeholder: "Leave blank if key has no passphrase",
        helperText: "Optional passphrase used to unlock an encrypted private key.",
      },
    ];
  }
  return [];
}

function readStringCfg(
  cfg: Record<string, unknown> | undefined,
  key: string,
  fallback = "",
): string {
  const val = cfg?.[key];
  return typeof val === "string" ? val : fallback;
}

function readBoolCfg(cfg: Record<string, unknown> | undefined, key: string): boolean {
  return cfg?.[key] === true;
}

function readNumberCfg(
  cfg: Record<string, unknown> | undefined,
  key: string,
  fallback: string,
): string {
  const val = cfg?.[key];
  return typeof val === "number" && Number.isFinite(val) ? String(val) : fallback;
}

export function TargetFormDrawer({
  open,
  target,
  providers = [],
  vaultConfigured,
  vaultError,
  onClose,
}: TargetFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(target);

  const nameId = useId();
  const providerId = useId();
  const baseUrlId = useId();
  const adminUrlId = useId();
  const customImportPathId = useId();
  const skipVerifyId = useId();
  const timeoutId = useId();
  const filePathId = useId();
  const reloadCmdId = useId();
  const reloadUrlId = useId();
  const sshHostId = useId();
  const sshPortId = useId();
  const sshUserId = useId();
  const remoteFilePathId = useId();
  const caddyConfigPathId = useId();
  const sshHostKeyId = useId();
  const enabledId = useId();
  const autoSyncId = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [providerType, setProviderType] = useState<ProviderTypeValue>("technitium_dns");
  const [deliveryMode, setDeliveryMode] = useState<CaddyDeliveryModeValue>("admin_api");

  // Technitium & shared HTTP config
  const [baseUrl, setBaseUrl] = useState("");
  const [adminUrl, setAdminUrl] = useState("");
  const [customImportPath, setCustomImportPath] = useState("");
  const [insecureSkipVerify, setInsecureSkipVerify] = useState(false);
  const [timeoutSeconds, setTimeoutSeconds] = useState("10");

  // Caddy local file config
  const [filePath, setFilePath] = useState("");
  const [reloadCommand, setReloadCommand] = useState("");
  const [reloadUrl, setReloadUrl] = useState("");

  // Caddy SSH config
  const [sshHost, setSshHost] = useState("");
  const [sshPort, setSshPort] = useState("22");
  const [sshUser, setSshUser] = useState("");
  const [remoteFilePath, setRemoteFilePath] = useState("");
  const [caddyConfigPath, setCaddyConfigPath] = useState("");
  const [sshHostKey, setSshHostKey] = useState("");

  // Write-only secrets state
  const [secretInputs, setSecretInputs] = useState<Record<string, string>>({});
  const [rotatingSecrets, setRotatingSecrets] = useState<Record<string, boolean>>({});
  const [clearedSecrets, setClearedSecrets] = useState<Record<string, boolean>>({});

  // Target toggles & notes
  const [enabled, setEnabled] = useState(true);
  const [autoSync, setAutoSync] = useState(false);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const invalidateTargets = async () => {
    await queryClient.invalidateQueries({ queryKey: ["automation", "targets"] });
  };

  const createMutation = useMutation({
    mutationFn: createAutomationTarget,
    onSuccess: async () => {
      await invalidateTargets();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpdateAutomationTargetPayload }) =>
      updateAutomationTarget(id, payload),
    onSuccess: async () => {
      await invalidateTargets();
      onClose();
    },
  });

  const resetCreate = createMutation.reset;
  const resetUpdate = updateMutation.reset;

  useEffect(() => {
    if (!open) {
      return;
    }
    setValidationError(null);
    resetCreate();
    resetUpdate();
    setSecretInputs({});
    setRotatingSecrets({});
    setClearedSecrets({});

    if (target) {
      const cfg = target.config ?? {};
      const nextProvider: ProviderTypeValue =
        target.provider_type === "caddy"
          ? "caddy"
          : target.provider_type === "miniprox"
            ? "miniprox"
            : "technitium_dns";
      const rawMode = readStringCfg(cfg, "delivery_mode", "admin_api");
      const nextMode: CaddyDeliveryModeValue =
        rawMode === "local_file" || rawMode === "ssh_sftp" ? rawMode : "admin_api";

      setName(target.name);
      setProviderType(nextProvider);
      setDeliveryMode(nextMode);
      setBaseUrl(readStringCfg(cfg, "base_url"));
      setAdminUrl(readStringCfg(cfg, "admin_url"));
      setCustomImportPath(readStringCfg(cfg, "custom_import_path"));
      setInsecureSkipVerify(readBoolCfg(cfg, "insecure_skip_verify"));
      setTimeoutSeconds(readNumberCfg(cfg, "timeout_seconds", "10"));
      setFilePath(readStringCfg(cfg, "file_path"));
      setReloadCommand(readStringCfg(cfg, "reload_command"));
      setReloadUrl(readStringCfg(cfg, "reload_url"));
      setSshHost(readStringCfg(cfg, "ssh_host"));
      setSshPort(readNumberCfg(cfg, "ssh_port", "22"));
      setSshUser(readStringCfg(cfg, "ssh_user"));
      setRemoteFilePath(readStringCfg(cfg, "remote_file_path"));
      setCaddyConfigPath(readStringCfg(cfg, "caddy_config_path"));
      setSshHostKey(readStringCfg(cfg, "ssh_host_key"));
      setEnabled(target.enabled);
      setAutoSync(target.auto_sync);
      setNotes(target.notes ?? "");
    } else {
      setName("");
      setProviderType("technitium_dns");
      setDeliveryMode("admin_api");
      setBaseUrl("");
      setAdminUrl("");
      setCustomImportPath("");
      setInsecureSkipVerify(false);
      setTimeoutSeconds("10");
      setFilePath("");
      setReloadCommand("");
      setReloadUrl("");
      setSshHost("");
      setSshPort("22");
      setSshUser("");
      setRemoteFilePath("");
      setCaddyConfigPath("");
      setSshHostKey("");
      setEnabled(true);
      setAutoSync(false);
      setNotes("");
    }
  }, [open, resetCreate, resetUpdate, target]);

  const storedSecretsByKey = useMemo(() => {
    const map: Record<string, { configured: boolean; maskedValue: string }> = {};
    for (const sec of target?.secrets ?? []) {
      map[sec.key] = {
        configured: sec.configured,
        maskedValue: sec.masked_value ?? "••••••••",
      };
    }
    return map;
  }, [target?.secrets]);

  const activeSecretFields = useMemo(
    () => getSecretFieldsForSelection(providerType, deliveryMode),
    [deliveryMode, providerType],
  );

  const providerSelectOptions = useMemo(() => {
    if (providers.length === 0) {
      return PROVIDER_OPTIONS;
    }
    return providers.map((p) => ({
      value: p.type as ProviderTypeValue,
      label: p.display_name,
    }));
  }, [providers]);

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setValidationError("Target name is required.");
      return;
    }

    const usesNetworkTimeout =
      providerType === "technitium_dns" ||
      providerType === "miniprox" ||
      deliveryMode !== "local_file";
    const parsedTimeout = Number(timeoutSeconds.trim() || "10");
    if (
      usesNetworkTimeout &&
      (!Number.isInteger(parsedTimeout) || parsedTimeout < 1 || parsedTimeout > 120)
    ) {
      setValidationError("Timeout must be an integer between 1 and 120 seconds.");
      return;
    }

    let config: Record<string, unknown> = {};
    if (providerType === "technitium_dns" || providerType === "miniprox") {
      if (!baseUrl.trim()) {
        setValidationError(
          providerType === "miniprox"
            ? "miniprox Control-Plane Base URL is required."
            : "Technitium Server Base URL is required.",
        );
        return;
      }
      config = {
        base_url: baseUrl.trim(),
        insecure_skip_verify: insecureSkipVerify,
        timeout_seconds: parsedTimeout,
      };
    } else if (deliveryMode === "admin_api") {
      if (!adminUrl.trim()) {
        setValidationError("Caddy Admin API URL is required.");
        return;
      }
      config = {
        delivery_mode: "admin_api",
        admin_url: adminUrl.trim(),
        insecure_skip_verify: insecureSkipVerify,
        timeout_seconds: parsedTimeout,
        ...(customImportPath.trim() ? { custom_import_path: customImportPath.trim() } : {}),
      };
    } else if (deliveryMode === "local_file") {
      if (!filePath.trim()) {
        setValidationError("Caddy snippet file path is required.");
        return;
      }
      config = {
        delivery_mode: "local_file",
        file_path: filePath.trim(),
        ...(reloadCommand.trim() ? { reload_command: reloadCommand.trim() } : {}),
        ...(reloadUrl.trim() ? { reload_url: reloadUrl.trim() } : {}),
      };
    } else {
      const parsedPort = Number(sshPort.trim() || "22");
      if (!Number.isInteger(parsedPort) || parsedPort < 1 || parsedPort > 65535) {
        setValidationError("SSH port must be an integer between 1 and 65535.");
        return;
      }
      if (!sshHost.trim() || !sshUser.trim() || !remoteFilePath.trim()) {
        setValidationError("SSH host, username, and remote snippet path are required.");
        return;
      }
      config = {
        delivery_mode: "ssh_sftp",
        ssh_host: sshHost.trim(),
        ssh_port: parsedPort,
        ssh_user: sshUser.trim(),
        remote_file_path: remoteFilePath.trim(),
        ...(caddyConfigPath.trim() ? { caddy_config_path: caddyConfigPath.trim() } : {}),
        ...(sshHostKey.trim() ? { ssh_host_key: sshHostKey.trim() } : {}),
        timeout_seconds: parsedTimeout,
      };
    }

    const secretsPayload: Record<string, string> = {};
    const clearSecretsList: string[] = [];

    for (const field of activeSecretFields) {
      const isStored = isEdit && Boolean(storedSecretsByKey[field.key]?.configured);
      const isCleared = Boolean(clearedSecrets[field.key]);
      const typed = secretInputs[field.key] ?? "";

      if (isCleared && !field.required) {
        clearSecretsList.push(field.key);
        continue;
      }
      if (typed.trim() !== "") {
        secretsPayload[field.key] = typed;
        continue;
      }
      if (field.required && !isStored) {
        setValidationError(`${field.label} is required.`);
        return;
      }
    }

    if (isEdit && target) {
      const payload: UpdateAutomationTargetPayload = {
        name: trimmedName,
        config,
        enabled,
        auto_sync: autoSync,
        notes,
      };
      if (Object.keys(secretsPayload).length > 0) {
        payload.secrets = secretsPayload;
      }
      if (clearSecretsList.length > 0) {
        payload.clear_secrets = clearSecretsList;
      }
      updateMutation.mutate({ id: target.id, payload });
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      provider_type: providerType,
      config,
      ...(Object.keys(secretsPayload).length > 0 ? { secrets: secretsPayload } : {}),
      enabled,
      auto_sync: autoSync,
      notes,
    });
  };

  const pending = createMutation.isPending || updateMutation.isPending;
  const activeError =
    validationError ??
    (createMutation.error instanceof Error
      ? createMutation.error.message
      : updateMutation.error instanceof Error
        ? updateMutation.error.message
        : null);

  return (
    <Drawer
      open={open}
      title={isEdit ? `Edit ${target?.name ?? "Automation Target"}` : "New Automation Target"}
      description={
        isEdit
          ? "Update connection settings or toggles without re-entering stored credentials, or rotate a secret explicitly."
          : "Configure a Technitium DNS, Caddy, or miniprox target. Credentials are encrypted at rest with AES-256-GCM."
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5" noValidate>
        {!vaultConfigured && activeSecretFields.length > 0 && (
          <output className="block border-l-2 border-status-warn bg-surface px-3.5 py-2.5 text-[12px] text-ink">
            <div className="font-medium">Secrets vault is not configured</div>
            <p className="mt-0.5 text-ink-muted">
              {vaultError ||
                "Set HOMA_MASTER_KEY to a 32-byte key before saving encrypted credentials."}
            </p>
          </output>
        )}

        {activeError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
          >
            {activeError}
          </div>
        )}

        <div className="space-y-1.5">
          <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
            Target name
          </label>
          <Input
            id={nameId}
            type="text"
            placeholder={
              providerType === "caddy"
                ? "caddy-edge"
                : providerType === "miniprox"
                  ? "miniprox-edge"
                  : "technitium-primary"
            }
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="font-mono"
            required
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor={providerId} className="block text-[12px] font-medium text-ink-muted">
            Provider
          </label>
          {isEdit ? (
            <div className="flex h-9 items-center justify-between border border-hairline bg-surface px-3 text-[13px] text-ink">
              <span className="font-medium">{target?.provider_display_name}</span>
              <span className="font-mono text-[11px] text-ink-subtle">{target?.provider_type}</span>
            </div>
          ) : (
            <Select
              id={providerId}
              value={providerType}
              onChange={(e) => {
                setProviderType(e.target.value as ProviderTypeValue);
                setSecretInputs({});
                setValidationError(null);
              }}
              className="w-full"
            >
              {providerSelectOptions.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          )}
        </div>

        {providerType === "technitium_dns" || providerType === "miniprox" ? (
          <div className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor={baseUrlId} className="block text-[12px] font-medium text-ink-muted">
                {providerType === "miniprox" ? "Control-Plane Base URL" : "Server Base URL"}
              </label>
              <Input
                id={baseUrlId}
                type="url"
                placeholder={
                  providerType === "miniprox" ? "http://10.0.10.4:8080" : "http://10.0.10.2:5380"
                }
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
                className="font-mono"
                required
              />
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label htmlFor={timeoutId} className="block text-[12px] font-medium text-ink-muted">
                  Timeout (seconds)
                </label>
                <Input
                  id={timeoutId}
                  type="number"
                  min={1}
                  max={120}
                  value={timeoutSeconds}
                  onChange={(e) => setTimeoutSeconds(e.target.value)}
                  className="font-mono tabular-nums"
                />
              </div>

              <label
                htmlFor={skipVerifyId}
                className="flex cursor-pointer items-center gap-2.5 self-end bg-surface px-3 py-2 text-[12px] text-ink"
              >
                <Checkbox
                  id={skipVerifyId}
                  checked={insecureSkipVerify}
                  onChange={(e) => setInsecureSkipVerify(e.target.checked)}
                />
                <span>Skip TLS verification</span>
              </label>
            </div>
          </div>
        ) : (
          <div className="space-y-4">
            <div className="space-y-1.5">
              <span className="block text-[12px] font-medium text-ink-muted">Delivery adapter</span>
              <div className="grid grid-cols-3 gap-1 bg-surface p-1">
                {CADDY_DELIVERY_MODE_OPTIONS.map((opt) => (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => {
                      setDeliveryMode(opt.value);
                      setValidationError(null);
                    }}
                    className={cn(
                      "h-8 cursor-pointer px-2 text-[12px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                      deliveryMode === opt.value
                        ? "bg-accent text-white"
                        : "text-ink-muted hover:bg-elevated hover:text-ink",
                    )}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>

            {deliveryMode === "admin_api" && (
              <>
                <div className="space-y-1.5">
                  <label
                    htmlFor={adminUrlId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Admin API URL
                  </label>
                  <Input
                    id={adminUrlId}
                    type="url"
                    placeholder="http://10.0.10.3:2019"
                    value={adminUrl}
                    onChange={(e) => setAdminUrl(e.target.value)}
                    className="font-mono"
                    required
                  />
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor={customImportPathId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Custom Directives Import Path (optional)
                  </label>
                  <Input
                    id={customImportPathId}
                    type="text"
                    placeholder="/etc/caddy/custom.caddy"
                    value={customImportPath}
                    onChange={(e) => setCustomImportPath(e.target.value)}
                    className="font-mono"
                  />
                  <p className="text-[11px] text-ink-subtle">
                    Emits <code className="text-ink-muted">import &lt;path&gt;</code> at the top of
                    the rendered Caddyfile to preserve custom operator directives.
                  </p>
                </div>

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <label
                      htmlFor={timeoutId}
                      className="block text-[12px] font-medium text-ink-muted"
                    >
                      Timeout (seconds)
                    </label>
                    <Input
                      id={timeoutId}
                      type="number"
                      min={1}
                      max={120}
                      value={timeoutSeconds}
                      onChange={(e) => setTimeoutSeconds(e.target.value)}
                      className="font-mono tabular-nums"
                    />
                  </div>
                  <label
                    htmlFor={skipVerifyId}
                    className="flex cursor-pointer items-center gap-2.5 self-end bg-surface px-3 py-2 text-[12px] text-ink"
                  >
                    <Checkbox
                      id={skipVerifyId}
                      checked={insecureSkipVerify}
                      onChange={(e) => setInsecureSkipVerify(e.target.checked)}
                    />
                    <span>Skip TLS verification</span>
                  </label>
                </div>
              </>
            )}

            {deliveryMode === "local_file" && (
              <>
                <div className="space-y-1.5">
                  <label
                    htmlFor={filePathId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Snippet File Path
                  </label>
                  <Input
                    id={filePathId}
                    type="text"
                    placeholder="/etc/caddy/conf.d/homa.caddy"
                    value={filePath}
                    onChange={(e) => setFilePath(e.target.value)}
                    className="font-mono"
                    required
                  />
                </div>
                <div className="space-y-1.5">
                  <label
                    htmlFor={reloadCmdId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Reload Command (optional)
                  </label>
                  <Input
                    id={reloadCmdId}
                    type="text"
                    placeholder="caddy reload --config /etc/caddy/Caddyfile"
                    value={reloadCommand}
                    onChange={(e) => setReloadCommand(e.target.value)}
                    className="font-mono"
                  />
                </div>
                <div className="space-y-1.5">
                  <label
                    htmlFor={reloadUrlId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Reload Endpoint URL (optional)
                  </label>
                  <Input
                    id={reloadUrlId}
                    type="url"
                    placeholder="http://127.0.0.1:8081/reload"
                    value={reloadUrl}
                    onChange={(e) => setReloadUrl(e.target.value)}
                    className="font-mono"
                  />
                  <p className="text-[11px] text-ink-subtle">
                    Written atomically via temp file + rename; rolls back automatically if reload
                    fails.
                  </p>
                </div>
              </>
            )}

            {deliveryMode === "ssh_sftp" && (
              <>
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                  <div className="space-y-1.5 sm:col-span-2">
                    <label
                      htmlFor={sshHostId}
                      className="block text-[12px] font-medium text-ink-muted"
                    >
                      SSH Host
                    </label>
                    <Input
                      id={sshHostId}
                      type="text"
                      placeholder="10.0.10.3"
                      value={sshHost}
                      onChange={(e) => setSshHost(e.target.value)}
                      className="font-mono"
                      required
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label
                      htmlFor={sshPortId}
                      className="block text-[12px] font-medium text-ink-muted"
                    >
                      SSH Port
                    </label>
                    <Input
                      id={sshPortId}
                      type="number"
                      min={1}
                      max={65535}
                      value={sshPort}
                      onChange={(e) => setSshPort(e.target.value)}
                      className="font-mono tabular-nums"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <label
                      htmlFor={sshUserId}
                      className="block text-[12px] font-medium text-ink-muted"
                    >
                      SSH Username
                    </label>
                    <Input
                      id={sshUserId}
                      type="text"
                      placeholder="caddy"
                      value={sshUser}
                      onChange={(e) => setSshUser(e.target.value)}
                      className="font-mono"
                      required
                    />
                  </div>
                  <div className="space-y-1.5">
                    <label
                      htmlFor={timeoutId}
                      className="block text-[12px] font-medium text-ink-muted"
                    >
                      Timeout (seconds)
                    </label>
                    <Input
                      id={timeoutId}
                      type="number"
                      min={1}
                      max={120}
                      value={timeoutSeconds}
                      onChange={(e) => setTimeoutSeconds(e.target.value)}
                      className="font-mono tabular-nums"
                    />
                  </div>
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor={remoteFilePathId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Remote Snippet Path
                  </label>
                  <Input
                    id={remoteFilePathId}
                    type="text"
                    placeholder="/etc/caddy/conf.d/homa.caddy"
                    value={remoteFilePath}
                    onChange={(e) => setRemoteFilePath(e.target.value)}
                    className="font-mono"
                    required
                  />
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor={caddyConfigPathId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Remote Caddyfile Path (optional)
                  </label>
                  <Input
                    id={caddyConfigPathId}
                    type="text"
                    placeholder="/etc/caddy/Caddyfile"
                    value={caddyConfigPath}
                    onChange={(e) => setCaddyConfigPath(e.target.value)}
                    className="font-mono"
                  />
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor={sshHostKeyId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Pinned SSH Host Public Key (optional)
                  </label>
                  <Input
                    id={sshHostKeyId}
                    type="text"
                    placeholder="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA..."
                    value={sshHostKey}
                    onChange={(e) => setSshHostKey(e.target.value)}
                    className="font-mono"
                  />
                </div>
              </>
            )}
          </div>
        )}

        {activeSecretFields.length > 0 && (
          <div className="space-y-3 pt-2">
            <div className="flex items-center gap-2 text-[12px] font-medium text-ink-muted">
              <KeyRound size={16} strokeWidth={1.5} />
              <span>Encrypted Credentials (AES-256-GCM)</span>
            </div>

            {activeSecretFields.map((field) => {
              const stored = isEdit ? storedSecretsByKey[field.key] : undefined;
              const isStored = Boolean(stored?.configured);
              const isRotating = Boolean(rotatingSecrets[field.key]);
              const isCleared = Boolean(clearedSecrets[field.key]);
              const inputId = `secret-field-${field.key}`;

              return (
                <div key={field.key} className="space-y-2 bg-surface p-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label htmlFor={inputId} className="text-[12px] font-medium text-ink">
                      {isStored && isRotating ? `New ${field.label}` : field.label}
                    </label>

                    {isStored && (
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-[11px] text-ink-muted">
                          {isCleared
                            ? "Will be cleared on save"
                            : `Stored · ${stored?.maskedValue ?? "••••••••"}`}
                        </span>
                        {!isCleared && (
                          <Button
                            variant="secondary"
                            size="sm"
                            onClick={() => {
                              setRotatingSecrets((prev) => ({
                                ...prev,
                                [field.key]: !prev[field.key],
                              }));
                              if (isRotating) {
                                setSecretInputs((prev) => {
                                  const next = { ...prev };
                                  delete next[field.key];
                                  return next;
                                });
                              }
                            }}
                          >
                            <RotateCw size={16} strokeWidth={1.5} />
                            <span>{isRotating ? "Keep existing" : "Rotate secret"}</span>
                          </Button>
                        )}
                        {!field.required && (
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => {
                              setClearedSecrets((prev) => ({
                                ...prev,
                                [field.key]: !prev[field.key],
                              }));
                              setRotatingSecrets((prev) => ({ ...prev, [field.key]: false }));
                              setSecretInputs((prev) => {
                                const next = { ...prev };
                                delete next[field.key];
                                return next;
                              });
                            }}
                          >
                            <Trash2 size={16} strokeWidth={1.5} />
                            <span>{isCleared ? "Undo clear" : "Clear"}</span>
                          </Button>
                        )}
                      </div>
                    )}
                  </div>

                  {(!isStored || isRotating) && !isCleared ? (
                    field.multiline ? (
                      <textarea
                        id={inputId}
                        rows={4}
                        placeholder={field.placeholder}
                        value={secretInputs[field.key] ?? ""}
                        onChange={(e) =>
                          setSecretInputs((prev) => ({ ...prev, [field.key]: e.target.value }))
                        }
                        autoComplete="off"
                        spellCheck={false}
                        className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
                      />
                    ) : (
                      <Input
                        id={inputId}
                        type="password"
                        autoComplete="new-password"
                        placeholder={
                          isStored
                            ? "Enter new secret (leave blank to keep existing)"
                            : field.placeholder
                        }
                        value={secretInputs[field.key] ?? ""}
                        onChange={(e) =>
                          setSecretInputs((prev) => ({ ...prev, [field.key]: e.target.value }))
                        }
                        className="font-mono"
                      />
                    )
                  ) : null}

                  <p className="text-[11px] text-ink-subtle">
                    {isStored && !isRotating && !isCleared
                      ? "Existing encrypted credential is preserved on save. Use Rotate secret to replace it."
                      : field.helperText}
                  </p>
                </div>
              );
            })}
          </div>
        )}

        <div className="space-y-2 pt-2">
          <label
            htmlFor={enabledId}
            className="flex cursor-pointer items-center justify-between bg-surface px-3.5 py-2.5"
          >
            <div>
              <div className="text-[13px] font-medium text-ink">Target enabled</div>
              <div className="text-[11px] text-ink-muted">
                Disabled targets are excluded from Plan &amp; Apply runs.
              </div>
            </div>
            <Switch
              id={enabledId}
              aria-label="Target enabled"
              checked={enabled}
              onCheckedChange={setEnabled}
            />
          </label>

          <label
            htmlFor={autoSyncId}
            className="flex cursor-pointer items-center justify-between bg-surface px-3.5 py-2.5"
          >
            <div>
              <div className="text-[13px] font-medium text-ink">Auto-Sync</div>
              <div className="text-[11px] text-ink-muted">
                Automatically run Plan &amp; Apply when linked inventory changes are saved.
              </div>
            </div>
            <Switch
              id={autoSyncId}
              aria-label="Auto-Sync"
              checked={autoSync}
              onCheckedChange={setAutoSync}
            />
          </label>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Markdown notes
          </label>
          <textarea
            id={notesId}
            rows={3}
            placeholder="Network placement, split-horizon role, or maintenance instructions..."
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          />
        </div>

        <div className="flex items-center justify-end gap-3 pt-2">
          <Button variant="secondary" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" size="sm" disabled={pending}>
            {pending ? "Saving..." : isEdit ? "Save Target" : "Create Target"}
          </Button>
        </div>
      </form>

      {open && target && (
        <div className="mt-6">
          <EntityChecksPauseSection
            entityType="automation_target"
            entityId={target.id}
            entityLabel={target.name}
          />
        </div>
      )}

      {open && target && (
        <EntityWikiSection
          entityType="automation_target"
          entityId={target.id}
          entityLabel={target.name}
          variant="drawer"
        />
      )}
    </Drawer>
  );
}
