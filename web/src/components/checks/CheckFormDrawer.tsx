import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  type Check,
  type CheckCondition,
  type CheckHTTPAuthInput,
  type CheckSuggestion,
  type CreateCheckPayload,
  type UpdateCheckPayload,
  createCheck,
  updateCheck,
} from "@/lib/api/client";
import {
  type CheckType,
  DNS_RECORD_TYPES,
  conditionFieldsForType,
  conditionOperatorsForField,
  conditionValuePlaceholder,
  defaultConditionForField,
  defaultConditionsForType,
  isBooleanConditionField,
  isHTTPSTarget,
  parseCheckType,
  targetPlaceholderForType,
} from "@/lib/checks";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";

interface CheckFormDrawerProps {
  open: boolean;
  editingCheck?: Check | null;
  initialSuggestion?: CheckSuggestion | null;
  defaultEntityType?: string;
  defaultEntityId?: string;
  defaultEntityLabel?: string;
  vaultConfigured?: boolean;
  vaultError?: string;
  onClose: () => void;
  onSaved?: (check: Check) => void;
}

interface CustomHeaderDraft {
  name: string;
  value: string;
  originalName?: string;
  stored: boolean;
  masked?: string;
}

const HTTP_METHODS = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"];

export function CheckFormDrawer({
  open,
  editingCheck,
  initialSuggestion,
  defaultEntityType,
  defaultEntityId,
  defaultEntityLabel,
  vaultConfigured = true,
  vaultError,
  onClose,
  onSaved,
}: CheckFormDrawerProps) {
  const queryClient = useQueryClient();
  const nameId = useId();
  const typeId = useId();
  const methodId = useId();
  const dnsRecordTypeId = useId();
  const dnsResolverId = useId();
  const targetId = useId();
  const authHeaderId = useId();
  const clearAuthHeaderId = useId();
  const basicUserId = useId();
  const basicPassId = useId();
  const clearBasicAuthId = useId();
  const intervalId = useId();
  const timeoutId = useId();
  const failThresholdId = useId();
  const succThresholdId = useId();
  const reminderIntervalId = useId();
  const entityTypeId = useId();
  const entityIdInputId = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [type, setType] = useState<CheckType>("http");
  const [httpMethod, setHttpMethod] = useState("GET");
  const [verifyTls, setVerifyTls] = useState(true);
  const [dnsRecordType, setDnsRecordType] = useState("A");
  const [dnsResolver, setDnsResolver] = useState("");
  const [target, setTarget] = useState("");
  const [authHeader, setAuthHeader] = useState("");
  const [clearAuthHeader, setClearAuthHeader] = useState(false);
  const [basicAuthUsername, setBasicAuthUsername] = useState("");
  const [basicAuthPassword, setBasicAuthPassword] = useState("");
  const [clearBasicAuth, setClearBasicAuth] = useState(false);
  const [customHeaders, setCustomHeaders] = useState<CustomHeaderDraft[]>([]);
  const [headersModified, setHeadersModified] = useState(false);
  const [intervalSeconds, setIntervalSeconds] = useState("60");
  const [timeoutSeconds, setTimeoutSeconds] = useState("10");
  const [failureThreshold, setFailureThreshold] = useState("3");
  const [successThreshold, setSuccessThreshold] = useState("2");
  const [reminderIntervalSeconds, setReminderIntervalSeconds] = useState("0");
  const [enabled, setEnabled] = useState(true);
  const [entityType, setEntityType] = useState("");
  const [entityId, setEntityId] = useState("");
  const [conditions, setConditions] = useState<CheckCondition[]>(() =>
    defaultConditionsForType("http"),
  );
  const [notes, setNotes] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) {
      return;
    }
    setLocalError(null);
    setAuthHeader("");
    setClearAuthHeader(false);
    setBasicAuthUsername("");
    setBasicAuthPassword("");
    setClearBasicAuth(false);
    setHeadersModified(false);
    if (editingCheck) {
      const t = parseCheckType(editingCheck.type);
      setName(editingCheck.name);
      setType(t);
      setHttpMethod(editingCheck.http_method || "GET");
      setVerifyTls(editingCheck.verify_tls ?? true);
      setDnsRecordType(editingCheck.dns_record_type || "A");
      setDnsResolver(editingCheck.dns_resolver || "");
      setTarget(editingCheck.target);
      setCustomHeaders(
        (editingCheck.http_auth?.headers ?? []).map((h) => ({
          name: h.name,
          value: "",
          originalName: h.name,
          stored: true,
          masked: h.value_masked,
        })),
      );
      setIntervalSeconds(String(editingCheck.interval_seconds));
      setTimeoutSeconds(String(editingCheck.timeout_seconds));
      setFailureThreshold(String(editingCheck.failure_threshold));
      setSuccessThreshold(String(editingCheck.success_threshold));
      setReminderIntervalSeconds(String(editingCheck.reminder_interval_seconds ?? 0));
      setEnabled(editingCheck.enabled);
      setEntityType(editingCheck.entity_type ?? "");
      setEntityId(editingCheck.entity_id ?? "");
      setConditions(
        editingCheck.conditions && editingCheck.conditions.length > 0
          ? editingCheck.conditions.map((c) => ({ ...c }))
          : defaultConditionsForType(t),
      );
      setNotes(editingCheck.notes ?? "");
    } else {
      const t = initialSuggestion ? parseCheckType(initialSuggestion.type) : "http";
      setName(initialSuggestion?.name ?? "");
      setType(t);
      setHttpMethod(initialSuggestion?.http_method || "GET");
      setVerifyTls(true);
      setDnsRecordType(initialSuggestion?.dns_record_type || "A");
      setDnsResolver("");
      setTarget(initialSuggestion?.target ?? "");
      setCustomHeaders([]);
      setIntervalSeconds("60");
      setTimeoutSeconds("10");
      setFailureThreshold("3");
      setSuccessThreshold("2");
      setReminderIntervalSeconds("0");
      setEnabled(true);
      setEntityType(initialSuggestion?.entity_type ?? defaultEntityType ?? "");
      setEntityId(initialSuggestion?.entity_id ?? defaultEntityId ?? "");
      setConditions(
        initialSuggestion?.conditions && initialSuggestion.conditions.length > 0
          ? initialSuggestion.conditions.map((c) => ({ ...c }))
          : defaultConditionsForType(t),
      );
      setNotes("");
    }
  }, [open, editingCheck, initialSuggestion, defaultEntityType, defaultEntityId]);

  const buildHTTPAuthPayload = (): CheckHTTPAuthInput | undefined => {
    if (type !== "http") {
      return undefined;
    }
    const authPayload: CheckHTTPAuthInput = {};
    let hasChanges = false;

    if (editingCheck && clearAuthHeader) {
      authPayload.clear_auth_header = true;
      hasChanges = true;
    } else if (authHeader.length > 0) {
      authPayload.auth_header = authHeader;
      hasChanges = true;
    }

    if (editingCheck && clearBasicAuth) {
      authPayload.clear_basic_auth = true;
      hasChanges = true;
    } else if (basicAuthUsername.length > 0 || basicAuthPassword.length > 0) {
      authPayload.basic_auth = {
        username: basicAuthUsername,
        password: basicAuthPassword,
      };
      hasChanges = true;
    }

    if (editingCheck) {
      if (headersModified) {
        authPayload.headers = customHeaders.map((h) => ({
          name: h.name.trim(),
          ...(h.value.length > 0 ? { value: h.value } : {}),
        }));
        hasChanges = true;
      }
    } else if (customHeaders.length > 0) {
      authPayload.headers = customHeaders.map((h) => ({
        name: h.name.trim(),
        value: h.value,
      }));
      hasChanges = true;
    }

    return hasChanges ? authPayload : undefined;
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      const parsedInterval = Number.parseInt(intervalSeconds, 10);
      const parsedTimeout = Number.parseInt(timeoutSeconds, 10);
      const parsedFailure = Number.parseInt(failureThreshold, 10);
      const parsedSuccess = Number.parseInt(successThreshold, 10);
      const parsedReminder =
        reminderIntervalSeconds.trim() === "" ? 0 : Number.parseInt(reminderIntervalSeconds, 10);
      const httpAuth = buildHTTPAuthPayload();

      if (editingCheck) {
        const payload: UpdateCheckPayload = {
          name: name.trim(),
          type,
          target: target.trim(),
          http_method: type === "http" ? httpMethod : "",
          ...(type === "http" ? { verify_tls: isHTTPSTarget(target) ? verifyTls : true } : {}),
          ...(httpAuth ? { http_auth: httpAuth } : {}),
          dns_record_type: type === "dns" ? dnsRecordType : "",
          dns_resolver: type === "dns" ? dnsResolver.trim() : "",
          interval_seconds: Number.isNaN(parsedInterval) ? 0 : parsedInterval,
          timeout_seconds: Number.isNaN(parsedTimeout) ? 0 : parsedTimeout,
          failure_threshold: Number.isNaN(parsedFailure) ? 0 : parsedFailure,
          success_threshold: Number.isNaN(parsedSuccess) ? 0 : parsedSuccess,
          reminder_interval_seconds: Number.isNaN(parsedReminder) ? 0 : parsedReminder,
          enabled,
          entity_type: entityType.trim(),
          entity_id: entityId.trim(),
          conditions,
          notes,
        };
        return updateCheck(editingCheck.id, payload);
      }

      const payload: CreateCheckPayload = {
        name: name.trim(),
        type,
        target: target.trim(),
        http_method: type === "http" ? httpMethod : undefined,
        ...(type === "http" ? { verify_tls: isHTTPSTarget(target) ? verifyTls : true } : {}),
        ...(httpAuth ? { http_auth: httpAuth } : {}),
        dns_record_type: type === "dns" ? dnsRecordType : undefined,
        dns_resolver: type === "dns" && dnsResolver.trim() ? dnsResolver.trim() : undefined,
        interval_seconds: Number.isNaN(parsedInterval) ? 0 : parsedInterval,
        timeout_seconds: Number.isNaN(parsedTimeout) ? 0 : parsedTimeout,
        failure_threshold: Number.isNaN(parsedFailure) ? 0 : parsedFailure,
        success_threshold: Number.isNaN(parsedSuccess) ? 0 : parsedSuccess,
        reminder_interval_seconds: Number.isNaN(parsedReminder) ? 0 : parsedReminder,
        enabled,
        ...(entityType.trim() && entityId.trim()
          ? { entity_type: entityType.trim(), entity_id: entityId.trim() }
          : {}),
        conditions,
        notes,
      };
      return createCheck(payload);
    },
    onSuccess: async (saved) => {
      await queryClient.invalidateQueries({ queryKey: ["checks"] });
      await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
      onSaved?.(saved);
      onClose();
    },
  });

  const handleTypeChange = (nextType: CheckType) => {
    setType(nextType);
    setConditions(defaultConditionsForType(nextType));
  };

  const handleConditionFieldChange = (index: number, nextField: string) => {
    setConditions((prev) =>
      prev.map((item, idx) => (idx === index ? defaultConditionForField(nextField) : item)),
    );
  };

  const handleConditionOperatorChange = (index: number, nextOp: string) => {
    setConditions((prev) =>
      prev.map((item, idx) => (idx === index ? { ...item, operator: nextOp } : item)),
    );
  };

  const handleConditionValueChange = (index: number, nextValue: string) => {
    setConditions((prev) =>
      prev.map((item, idx) => (idx === index ? { ...item, value: nextValue } : item)),
    );
  };

  const handleAddCondition = () => {
    const fields = conditionFieldsForType(type);
    const fallbackField =
      type === "http" && conditions.some((c) => c.field === "status")
        ? "response_time_ms"
        : (fields[0]?.value ?? "status");
    setConditions((prev) => [...prev, defaultConditionForField(fallbackField)]);
  };

  const handleRemoveCondition = (index: number) => {
    setConditions((prev) => prev.filter((_, idx) => idx !== index));
  };

  const handleAddHeader = () => {
    setCustomHeaders((prev) => [...prev, { name: "", value: "", stored: false }]);
    setHeadersModified(true);
  };

  const handleHeaderNameChange = (index: number, nextName: string) => {
    setCustomHeaders((prev) =>
      prev.map((item, idx) =>
        idx === index
          ? {
              ...item,
              name: nextName,
              stored: Boolean(
                item.originalName &&
                  item.originalName.toLowerCase() === nextName.trim().toLowerCase(),
              ),
            }
          : item,
      ),
    );
    setHeadersModified(true);
  };

  const handleHeaderValueChange = (index: number, nextValue: string) => {
    setCustomHeaders((prev) =>
      prev.map((item, idx) => (idx === index ? { ...item, value: nextValue } : item)),
    );
    setHeadersModified(true);
  };

  const handleRemoveHeader = (index: number) => {
    setCustomHeaders((prev) => prev.filter((_, idx) => idx !== index));
    setHeadersModified(true);
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    setLocalError(null);
    if (!name.trim()) {
      setLocalError("Check name is required.");
      return;
    }
    if (!target.trim()) {
      setLocalError("Target is required.");
      return;
    }
    if (conditions.length === 0) {
      setLocalError("At least one Condition is required.");
      return;
    }
    saveMutation.mutate();
  };

  const errorMessage =
    localError ?? (saveMutation.error instanceof Error ? saveMutation.error.message : null);

  const availableFields = conditionFieldsForType(type);

  return (
    <Drawer
      open={open}
      title={editingCheck ? "Edit Check" : "New Check"}
      description={
        editingCheck
          ? "Update Check configuration, Conditions, thresholds, or Notes."
          : "Define a recurring HTTP(S), TCP, DNS, ICMP, or TLS-certificate Check with typed Conditions."
      }
      size="lg"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-6">
        {errorMessage && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-status-err"
          >
            {errorMessage}
          </div>
        )}

        <div className="space-y-4">
          <div className="space-y-1.5">
            <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
              Name
            </label>
            <Input
              id={nameId}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Caddy Reverse Proxy"
              required
            />
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label htmlFor={typeId} className="block text-[12px] font-medium text-ink-muted">
                Check Type
              </label>
              <Select
                id={typeId}
                value={type}
                onChange={(e) => handleTypeChange(parseCheckType(e.target.value))}
              >
                <option value="http">HTTP(S)</option>
                <option value="tcp">TCP</option>
                <option value="dns">DNS</option>
                <option value="icmp">ICMP Ping</option>
                <option value="tls">TLS Certificate</option>
              </Select>
            </div>

            {type === "http" && (
              <div className="space-y-1.5">
                <label htmlFor={methodId} className="block text-[12px] font-medium text-ink-muted">
                  HTTP Method
                </label>
                <Select
                  id={methodId}
                  value={httpMethod}
                  onChange={(e) => setHttpMethod(e.target.value)}
                >
                  {HTTP_METHODS.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </Select>
              </div>
            )}

            {type === "dns" && (
              <div className="space-y-1.5">
                <label
                  htmlFor={dnsRecordTypeId}
                  className="block text-[12px] font-medium text-ink-muted"
                >
                  DNS Record Type
                </label>
                <Select
                  id={dnsRecordTypeId}
                  value={dnsRecordType}
                  onChange={(e) => setDnsRecordType(e.target.value)}
                >
                  {DNS_RECORD_TYPES.map((rt) => (
                    <option key={rt} value={rt}>
                      {rt}
                    </option>
                  ))}
                </Select>
              </div>
            )}
          </div>

          <div className="space-y-1.5">
            <label htmlFor={targetId} className="block text-[12px] font-medium text-ink-muted">
              Target
            </label>
            <Input
              id={targetId}
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder={targetPlaceholderForType(type)}
              className="font-mono"
              required
            />
          </div>

          {type === "http" && isHTTPSTarget(target) && (
            <div className="flex items-center justify-between bg-surface px-4 py-3">
              <div>
                <p className="text-[13px] font-medium text-ink">Verify TLS Certificate</p>
                <p className="text-[12px] text-ink-muted">
                  Turn off to allow self-signed certificates for this HTTPS target.
                </p>
              </div>
              <Switch
                checked={verifyTls}
                onCheckedChange={setVerifyTls}
                aria-label="Verify TLS certificate"
              />
            </div>
          )}

          {type === "dns" && (
            <div className="space-y-1.5">
              <label
                htmlFor={dnsResolverId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                DNS Resolver <span className="text-ink-faint">(optional)</span>
              </label>
              <Input
                id={dnsResolverId}
                value={dnsResolver}
                onChange={(e) => setDnsResolver(e.target.value)}
                placeholder="System default (or e.g. 10.0.10.53:53)"
                className="font-mono"
              />
            </div>
          )}
        </div>

        {type === "http" && (
          <div className="space-y-4 pt-2">
            <div className="space-y-1">
              <h3 className="text-[13px] font-semibold text-ink">HTTP Credentials (Encrypted)</h3>
              <p className="text-[12px] text-ink-muted">
                Optional Authorization header, Basic Auth, and custom headers stored in the
                encrypted vault. Secret values are write-only and masked after saving.
              </p>
            </div>

            {!vaultConfigured && (
              <div className="border-l-2 border-status-warn bg-surface px-3 py-2 text-[12px] text-ink-muted">
                {vaultError ||
                  "HOMA_MASTER_KEY is not configured. Leave credentials blank or configure HOMA_MASTER_KEY to store encrypted HTTP credentials."}
              </div>
            )}

            <div className="space-y-1.5">
              <label
                htmlFor={authHeaderId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Authorization Header (write-only)
              </label>
              <Input
                id={authHeaderId}
                type="password"
                autoComplete="new-password"
                value={authHeader}
                disabled={clearAuthHeader}
                onChange={(e) => setAuthHeader(e.target.value)}
                placeholder={
                  editingCheck?.http_auth?.auth_header_configured
                    ? `${editingCheck.http_auth.auth_header_masked || "••••••••"} (leave blank to keep existing)`
                    : "e.g. Bearer your-api-token"
                }
                className="font-mono text-[12px]"
              />
              {editingCheck?.http_auth?.auth_header_configured && (
                <div className="flex items-center gap-2 pt-1">
                  <Checkbox
                    id={clearAuthHeaderId}
                    checked={clearAuthHeader}
                    onChange={(e) => {
                      const checked = e.target.checked;
                      setClearAuthHeader(checked);
                      if (checked) {
                        setAuthHeader("");
                      }
                    }}
                  />
                  <label
                    htmlFor={clearAuthHeaderId}
                    className="cursor-pointer text-[12px] text-ink-muted"
                  >
                    Clear stored Authorization header
                  </label>
                </div>
              )}
            </div>

            <div className="space-y-2">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <label
                    htmlFor={basicUserId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Basic Auth Username
                  </label>
                  <Input
                    id={basicUserId}
                    type="password"
                    autoComplete="new-password"
                    value={basicAuthUsername}
                    disabled={clearBasicAuth}
                    onChange={(e) => setBasicAuthUsername(e.target.value)}
                    placeholder={
                      editingCheck?.http_auth?.basic_auth_configured
                        ? `${editingCheck.http_auth.basic_auth_masked || "••••••••"} (leave blank to keep existing)`
                        : "Optional username"
                    }
                    className="font-mono text-[12px]"
                  />
                </div>
                <div className="space-y-1.5">
                  <label
                    htmlFor={basicPassId}
                    className="block text-[12px] font-medium text-ink-muted"
                  >
                    Basic Auth Password
                  </label>
                  <Input
                    id={basicPassId}
                    type="password"
                    autoComplete="new-password"
                    value={basicAuthPassword}
                    disabled={clearBasicAuth}
                    onChange={(e) => setBasicAuthPassword(e.target.value)}
                    placeholder={
                      editingCheck?.http_auth?.basic_auth_configured
                        ? `${editingCheck.http_auth.basic_auth_masked || "••••••••"} (leave blank to keep existing)`
                        : "Optional password"
                    }
                    className="font-mono text-[12px]"
                  />
                </div>
              </div>
              {editingCheck?.http_auth?.basic_auth_configured && (
                <div className="flex items-center gap-2 pt-0.5">
                  <Checkbox
                    id={clearBasicAuthId}
                    checked={clearBasicAuth}
                    onChange={(e) => {
                      const checked = e.target.checked;
                      setClearBasicAuth(checked);
                      if (checked) {
                        setBasicAuthUsername("");
                        setBasicAuthPassword("");
                      }
                    }}
                  />
                  <label
                    htmlFor={clearBasicAuthId}
                    className="cursor-pointer text-[12px] text-ink-muted"
                  >
                    Clear stored Basic Auth credentials
                  </label>
                </div>
              )}
            </div>

            <div className="space-y-2.5">
              <div className="flex items-center justify-between">
                <span className="text-[12px] font-medium text-ink-muted">Custom Headers</span>
                <Button type="button" variant="secondary" size="sm" onClick={handleAddHeader}>
                  <Plus size={14} strokeWidth={1.5} />
                  Add Header
                </Button>
              </div>

              {customHeaders.length > 0 && (
                <div className="space-y-2">
                  {customHeaders.map((header, index) => (
                    <div
                      key={`header-${index}-${header.stored ? header.name : "new"}`}
                      className="grid grid-cols-1 gap-2 bg-surface p-3 sm:grid-cols-[1fr_1.3fr_auto]"
                    >
                      <Input
                        aria-label={`Custom header ${index + 1} name`}
                        value={header.name}
                        onChange={(e) => handleHeaderNameChange(index, e.target.value)}
                        placeholder="e.g. X-API-Key"
                        className="font-mono text-[12px]"
                      />
                      <Input
                        aria-label={`Custom header ${index + 1} value`}
                        type="password"
                        autoComplete="new-password"
                        value={header.value}
                        onChange={(e) => handleHeaderValueChange(index, e.target.value)}
                        placeholder={
                          header.stored
                            ? `${header.masked || "••••••••"} (leave blank to keep existing)`
                            : "Header value"
                        }
                        className="font-mono text-[12px]"
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        aria-label={`Remove header ${index + 1}`}
                        onClick={() => handleRemoveHeader(index)}
                        className="text-ink-muted hover:text-status-err"
                      >
                        <Trash2 size={15} strokeWidth={1.5} />
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        <div className="space-y-3 pt-2">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-[13px] font-semibold text-ink">Conditions</h3>
              <p className="text-[12px] text-ink-muted">
                All Conditions must pass (AND) for a Check Result to pass.
              </p>
            </div>
            <Button type="button" variant="secondary" size="sm" onClick={handleAddCondition}>
              <Plus size={14} strokeWidth={1.5} />
              Add Condition
            </Button>
          </div>

          <div className="space-y-2.5">
            {conditions.map((cond, index) => {
              const operators = conditionOperatorsForField(cond.field);
              return (
                <div
                  key={`${cond.field}-${index}`}
                  className="grid grid-cols-1 gap-2 bg-surface p-3 sm:grid-cols-[1.2fr_1fr_1.2fr_auto]"
                >
                  <Select
                    aria-label={`Condition ${index + 1} field`}
                    value={cond.field}
                    onChange={(e) => handleConditionFieldChange(index, e.target.value)}
                  >
                    {availableFields.map((f) => (
                      <option key={f.value} value={f.value}>
                        {f.label}
                      </option>
                    ))}
                  </Select>

                  <Select
                    aria-label={`Condition ${index + 1} operator`}
                    value={cond.operator}
                    onChange={(e) => handleConditionOperatorChange(index, e.target.value)}
                  >
                    {operators.map((op) => (
                      <option key={op.value} value={op.value}>
                        {op.label}
                      </option>
                    ))}
                  </Select>

                  <Input
                    aria-label={`Condition ${index + 1} value`}
                    value={cond.value}
                    onChange={(e) => handleConditionValueChange(index, e.target.value)}
                    placeholder={conditionValuePlaceholder(cond.field)}
                    className="font-mono"
                    disabled={isBooleanConditionField(cond.field)}
                  />

                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    aria-label={`Remove condition ${index + 1}`}
                    onClick={() => handleRemoveCondition(index)}
                    disabled={conditions.length <= 1}
                    className="text-ink-muted hover:text-status-err"
                  >
                    <Trash2 size={15} strokeWidth={1.5} />
                  </Button>
                </div>
              );
            })}
          </div>
        </div>

        <div className="grid grid-cols-2 gap-4 pt-2 sm:grid-cols-4">
          <div className="space-y-1.5">
            <label htmlFor={intervalId} className="block text-[12px] font-medium text-ink-muted">
              Interval (s)
            </label>
            <Input
              id={intervalId}
              type="number"
              min={10}
              value={intervalSeconds}
              onChange={(e) => setIntervalSeconds(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={timeoutId} className="block text-[12px] font-medium text-ink-muted">
              Timeout (s)
            </label>
            <Input
              id={timeoutId}
              type="number"
              min={1}
              value={timeoutSeconds}
              onChange={(e) => setTimeoutSeconds(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={failThresholdId}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Fail Threshold
            </label>
            <Input
              id={failThresholdId}
              type="number"
              min={1}
              value={failureThreshold}
              onChange={(e) => setFailureThreshold(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={succThresholdId}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Success Threshold
            </label>
            <Input
              id={succThresholdId}
              type="number"
              min={1}
              value={successThreshold}
              onChange={(e) => setSuccessThreshold(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>
        </div>

        <div className="space-y-1.5">
          <label
            htmlFor={reminderIntervalId}
            className="block text-[12px] font-medium text-ink-muted"
          >
            Unhealthy Reminder Interval (s)
          </label>
          <Input
            id={reminderIntervalId}
            type="number"
            min={0}
            value={reminderIntervalSeconds}
            onChange={(e) => setReminderIntervalSeconds(e.target.value)}
            placeholder="0 (off)"
            className="font-mono tabular-nums"
          />
          <p className="text-[12px] text-ink-subtle">
            Optional repeat interval for <span className="font-mono">check.unhealthy</span> alerts
            while the Check stays Unhealthy. Set to <span className="font-mono">0</span> to disable
            reminders.
          </p>
        </div>

        <div className="space-y-3 bg-surface px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <p className="text-[13px] font-medium text-ink">Linked Entity (Optional)</p>
              <p className="text-[12px] text-ink-muted">
                Associate this Check with an Entity to roll up its Health and detect target drift.
                The Check keeps its own target value.
              </p>
            </div>
            {(entityType || entityId) && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setEntityType("");
                  setEntityId("");
                }}
              >
                Unlink
              </Button>
            )}
          </div>
          {defaultEntityLabel &&
            entityType === (defaultEntityType ?? "") &&
            entityId === (defaultEntityId ?? "") && (
              <p className="text-[12px] text-ink-muted">
                Linked to <span className="font-medium text-ink">{defaultEntityLabel}</span>
              </p>
            )}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <label
                htmlFor={entityTypeId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Entity Type
              </label>
              <Select
                id={entityTypeId}
                value={entityType}
                onChange={(e) => {
                  setEntityType(e.target.value);
                  if (!e.target.value) {
                    setEntityId("");
                  }
                }}
              >
                <option value="">None (Standalone)</option>
                <option value="node">Node</option>
                <option value="service">Service</option>
                <option value="dns_record">DNS Record</option>
                <option value="proxy_route">Proxy Route</option>
                <option value="dns_zone">DNS Zone</option>
                <option value="subnet">Subnet</option>
                <option value="ip">IP Allocation</option>
                <option value="automation_target">Automation Target</option>
              </Select>
            </div>
            <div className="space-y-1">
              <label
                htmlFor={entityIdInputId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Entity ID
              </label>
              <Input
                id={entityIdInputId}
                value={entityId}
                disabled={!entityType}
                onChange={(e) => setEntityId(e.target.value)}
                placeholder={entityType ? "Entity UUID" : "Select an Entity type first"}
                className="font-mono text-[12px]"
              />
            </div>
          </div>
        </div>

        <div className="flex items-center justify-between bg-surface px-4 py-3">
          <div>
            <p className="text-[13px] font-medium text-ink">Enabled</p>
            <p className="text-[12px] text-ink-muted">
              Run this Check automatically on its configured interval.
            </p>
          </div>
          <Switch checked={enabled} onCheckedChange={setEnabled} aria-label="Check enabled" />
        </div>

        <div className="space-y-1.5 pt-2">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Notes (Markdown)
          </label>
          <textarea
            id={notesId}
            rows={4}
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            placeholder="Optional operational notes or runbook context..."
            className="w-full border border-hairline bg-surface px-3 py-2 text-[13px] text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent focus:ring-offset-2 focus:ring-offset-canvas"
          />
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-hairline pt-4">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={saveMutation.isPending}>
            {saveMutation.isPending ? "Saving..." : editingCheck ? "Save Changes" : "Create Check"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
