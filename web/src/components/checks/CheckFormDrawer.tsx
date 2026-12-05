import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  type Check,
  type CheckCondition,
  type CreateCheckPayload,
  type UpdateCheckPayload,
  createCheck,
  updateCheck,
} from "@/lib/api/client";
import {
  conditionFieldsForType,
  conditionOperatorsForField,
  defaultConditionForField,
  defaultConditionsForType,
} from "@/lib/checks";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { type FormEvent, useEffect, useId, useState } from "react";

interface CheckFormDrawerProps {
  open: boolean;
  editingCheck?: Check | null;
  onClose: () => void;
  onSaved?: (check: Check) => void;
}

const HTTP_METHODS = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"];

export function CheckFormDrawer({ open, editingCheck, onClose, onSaved }: CheckFormDrawerProps) {
  const queryClient = useQueryClient();
  const nameId = useId();
  const typeId = useId();
  const methodId = useId();
  const targetId = useId();
  const intervalId = useId();
  const timeoutId = useId();
  const failThresholdId = useId();
  const succThresholdId = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [type, setType] = useState<"http" | "tcp">("http");
  const [httpMethod, setHttpMethod] = useState("GET");
  const [target, setTarget] = useState("");
  const [intervalSeconds, setIntervalSeconds] = useState("60");
  const [timeoutSeconds, setTimeoutSeconds] = useState("10");
  const [failureThreshold, setFailureThreshold] = useState("3");
  const [successThreshold, setSuccessThreshold] = useState("2");
  const [enabled, setEnabled] = useState(true);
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
    if (editingCheck) {
      const t = editingCheck.type === "tcp" ? "tcp" : "http";
      setName(editingCheck.name);
      setType(t);
      setHttpMethod(editingCheck.http_method || "GET");
      setTarget(editingCheck.target);
      setIntervalSeconds(String(editingCheck.interval_seconds));
      setTimeoutSeconds(String(editingCheck.timeout_seconds));
      setFailureThreshold(String(editingCheck.failure_threshold));
      setSuccessThreshold(String(editingCheck.success_threshold));
      setEnabled(editingCheck.enabled);
      setConditions(
        editingCheck.conditions && editingCheck.conditions.length > 0
          ? editingCheck.conditions.map((c) => ({ ...c }))
          : defaultConditionsForType(t),
      );
      setNotes(editingCheck.notes ?? "");
    } else {
      setName("");
      setType("http");
      setHttpMethod("GET");
      setTarget("");
      setIntervalSeconds("60");
      setTimeoutSeconds("10");
      setFailureThreshold("3");
      setSuccessThreshold("2");
      setEnabled(true);
      setConditions(defaultConditionsForType("http"));
      setNotes("");
    }
  }, [open, editingCheck]);

  const saveMutation = useMutation({
    mutationFn: async () => {
      const parsedInterval = Number.parseInt(intervalSeconds, 10);
      const parsedTimeout = Number.parseInt(timeoutSeconds, 10);
      const parsedFailure = Number.parseInt(failureThreshold, 10);
      const parsedSuccess = Number.parseInt(successThreshold, 10);

      if (editingCheck) {
        const payload: UpdateCheckPayload = {
          name: name.trim(),
          type,
          target: target.trim(),
          http_method: type === "http" ? httpMethod : "",
          interval_seconds: Number.isNaN(parsedInterval) ? 0 : parsedInterval,
          timeout_seconds: Number.isNaN(parsedTimeout) ? 0 : parsedTimeout,
          failure_threshold: Number.isNaN(parsedFailure) ? 0 : parsedFailure,
          success_threshold: Number.isNaN(parsedSuccess) ? 0 : parsedSuccess,
          enabled,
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
        interval_seconds: Number.isNaN(parsedInterval) ? 0 : parsedInterval,
        timeout_seconds: Number.isNaN(parsedTimeout) ? 0 : parsedTimeout,
        failure_threshold: Number.isNaN(parsedFailure) ? 0 : parsedFailure,
        success_threshold: Number.isNaN(parsedSuccess) ? 0 : parsedSuccess,
        enabled,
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

  const handleTypeChange = (nextType: "http" | "tcp") => {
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
          : "Define a recurring HTTP(S) or TCP Check with typed Conditions."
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
                onChange={(e) => handleTypeChange(e.target.value === "tcp" ? "tcp" : "http")}
              >
                <option value="http">HTTP(S)</option>
                <option value="tcp">TCP</option>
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
          </div>

          <div className="space-y-1.5">
            <label htmlFor={targetId} className="block text-[12px] font-medium text-ink-muted">
              Target
            </label>
            <Input
              id={targetId}
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder={
                type === "http" ? "https://service.homelab.local/health" : "10.0.10.5:5432"
              }
              className="font-mono"
              required
            />
          </div>
        </div>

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
                    placeholder={
                      cond.field === "status"
                        ? "2xx or 200"
                        : cond.field === "response_time_ms"
                          ? "500"
                          : cond.field === "connected"
                            ? "true"
                            : "ok"
                    }
                    className="font-mono"
                    disabled={cond.field === "connected"}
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
