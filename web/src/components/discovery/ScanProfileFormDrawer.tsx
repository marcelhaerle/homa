import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  type InventorySubnet,
  type ScanProfile,
  type ScanProviderDescriptor,
  createScanProfile,
  updateScanProfile,
} from "@/lib/api/client";
import { CRON_PRESETS, parseCIDRsInput, parsePortsInput } from "@/lib/discovery";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

interface ScanProfileFormDrawerProps {
  open: boolean;
  profile?: ScanProfile | null;
  providers: ScanProviderDescriptor[];
  subnets: InventorySubnet[];
  onClose: () => void;
}

const DEFAULT_PORTS_TEXT =
  "22, 53, 80, 443, 2019, 3000, 5380, 8000, 8006, 8080, 8096, 8123, 8443, 9000, 9443";

export function ScanProfileFormDrawer({
  open,
  profile,
  providers,
  subnets,
  onClose,
}: ScanProfileFormDrawerProps) {
  const queryClient = useQueryClient();
  const nameId = useId();
  const descId = useId();
  const providerId = useId();
  const cidrsId = useId();
  const portsId = useId();
  const concurrencyId = useId();
  const timeoutId = useId();
  const cronId = useId();

  const isEditing = Boolean(profile);
  const defaultProvider = providers[0]?.type ?? "pure_go_active";

  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [providerType, setProviderType] = useState(defaultProvider);
  const [selectedSubnetIds, setSelectedSubnetIds] = useState<string[]>([]);
  const [cidrsText, setCidrsText] = useState("");
  const [portsText, setPortsText] = useState(DEFAULT_PORTS_TEXT);
  const [icmpPing, setIcmpPing] = useState(true);
  const [concurrency, setConcurrency] = useState("64");
  const [timeoutMs, setTimeoutMs] = useState("1500");
  const [cronExpr, setCronExpr] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [formError, setFormError] = useState<string | null>(null);

  const activeProvider = useMemo(
    () => providers.find((p) => p.type === providerType) ?? providers[0],
    [providerType, providers],
  );

  const liveParsedPorts = useMemo(() => parsePortsInput(portsText), [portsText]);
  const isPingOnly = icmpPing && !liveParsedPorts.error && liveParsedPorts.ports.length === 0;

  useEffect(() => {
    if (!open) {
      return;
    }
    setFormError(null);
    if (profile) {
      setName(profile.name);
      setDescription(profile.description ?? "");
      setProviderType(profile.provider_type || defaultProvider);
      setSelectedSubnetIds(profile.subnet_ids ?? []);
      setCidrsText((profile.cidrs ?? []).join(", "));
      setPortsText((profile.ports ?? []).join(", "));
      setIcmpPing(profile.icmp_ping ?? true);
      setConcurrency(String(profile.concurrency || 64));
      setTimeoutMs(String(profile.timeout_ms || 1500));
      setCronExpr(profile.cron_expr ?? "");
      setEnabled(profile.enabled);
    } else {
      setName("");
      setDescription("");
      setProviderType(defaultProvider);
      setSelectedSubnetIds([]);
      setCidrsText("");
      setPortsText(
        activeProvider?.default_ports?.length
          ? activeProvider.default_ports.join(", ")
          : DEFAULT_PORTS_TEXT,
      );
      setIcmpPing(true);
      setConcurrency(String(activeProvider?.default_concurrency || 64));
      setTimeoutMs(String(activeProvider?.default_timeout_ms || 1500));
      setCronExpr("");
      setEnabled(true);
    }
  }, [activeProvider, defaultProvider, open, profile]);

  const saveMutation = useMutation({
    mutationFn: async () => {
      const trimmedName = name.trim();
      if (!trimmedName) {
        throw new Error("Profile name is required.");
      }

      const cidrs = parseCIDRsInput(cidrsText);
      if (selectedSubnetIds.length === 0 && cidrs.length === 0) {
        throw new Error("Select at least one inventory subnet or enter an explicit CIDR.");
      }

      const parsedPorts = parsePortsInput(portsText);
      if (parsedPorts.error) {
        throw new Error(parsedPorts.error);
      }
      if (!icmpPing && parsedPorts.ports.length === 0) {
        throw new Error("At least one TCP port is required when ICMP Ping is disabled.");
      }

      const parsedConcurrency = Number.parseInt(concurrency, 10);
      if (!Number.isFinite(parsedConcurrency) || parsedConcurrency < 1 || parsedConcurrency > 512) {
        throw new Error("Concurrency must be between 1 and 512.");
      }

      const parsedTimeout = Number.parseInt(timeoutMs, 10);
      if (!Number.isFinite(parsedTimeout) || parsedTimeout < 100 || parsedTimeout > 15000) {
        throw new Error("Probe timeout must be between 100 and 15000 ms.");
      }

      if (profile) {
        return updateScanProfile(profile.id, {
          name: trimmedName,
          description: description.trim(),
          provider_type: providerType,
          subnet_ids: selectedSubnetIds,
          cidrs,
          ports: parsedPorts.ports,
          icmp_ping: icmpPing,
          concurrency: parsedConcurrency,
          timeout_ms: parsedTimeout,
          cron_expr: cronExpr.trim(),
          enabled,
        });
      }

      return createScanProfile({
        name: trimmedName,
        description: description.trim() || undefined,
        provider_type: providerType,
        subnet_ids: selectedSubnetIds,
        cidrs,
        ports: parsedPorts.ports,
        icmp_ping: icmpPing,
        concurrency: parsedConcurrency,
        timeout_ms: parsedTimeout,
        cron_expr: cronExpr.trim() || undefined,
        enabled,
      });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["discovery", "profiles"] });
      await queryClient.invalidateQueries({ queryKey: ["jobs", "schedules"] });
      onClose();
    },
    onError: (err) => {
      setFormError(err instanceof Error ? err.message : "Failed to save scan profile.");
    },
  });

  const toggleSubnet = (subnetId: string) => {
    setSelectedSubnetIds((prev) =>
      prev.includes(subnetId) ? prev.filter((id) => id !== subnetId) : [...prev, subnetId],
    );
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    saveMutation.mutate();
  };

  return (
    <Drawer
      open={open}
      size="md"
      title={isEditing ? "Edit Scan Profile" : "New Scan Profile"}
      description="Configure target subnets or CIDRs, TCP port sets, concurrency limits, and optional cron scheduling."
      onClose={onClose}
    >
      <form id="scan-profile-form" onSubmit={handleSubmit} className="space-y-6">
        {formError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {formError}
          </div>
        )}

        <div className="space-y-4">
          <div className="space-y-1.5">
            <label htmlFor={nameId} className="block text-[12px] font-medium text-ink">
              Profile Name
            </label>
            <Input
              id={nameId}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Core Homelab LAN"
              required
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={descId} className="block text-[12px] font-medium text-ink">
              Description
            </label>
            <Input
              id={descId}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Optional note about what this scan monitors"
            />
          </div>

          {providers.length > 0 && (
            <div className="space-y-1.5">
              <label htmlFor={providerId} className="block text-[12px] font-medium text-ink">
                Discovery Provider
              </label>
              <Select
                id={providerId}
                value={providerType}
                onChange={(e) => setProviderType(e.target.value)}
              >
                {providers.map((p) => (
                  <option key={p.type} value={p.type}>
                    {p.display_name}
                  </option>
                ))}
              </Select>
              {activeProvider?.description && (
                <p className="text-[12px] text-ink-muted">{activeProvider.description}</p>
              )}
            </div>
          )}
        </div>

        <div className="space-y-4 pt-2">
          <div>
            <h3 className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle">
              Scan Targets
            </h3>
            <p className="mt-1 text-[12px] text-ink-muted">
              Target inventory subnets, explicit CIDR prefixes, or both.
            </p>
          </div>

          {subnets.length > 0 && (
            <div className="space-y-2">
              <div className="text-[12px] font-medium text-ink">Inventory Subnets</div>
              <div className="max-h-40 space-y-1.5 overflow-y-auto bg-surface p-3">
                {subnets.map((subnet) => {
                  const checked = selectedSubnetIds.includes(subnet.id);
                  const checkboxId = `scan-subnet-${subnet.id}`;
                  return (
                    <label
                      key={subnet.id}
                      htmlFor={checkboxId}
                      className="flex cursor-pointer items-center justify-between gap-3 py-1 text-[13px] text-ink"
                    >
                      <span className="flex items-center gap-2.5">
                        <Checkbox
                          id={checkboxId}
                          checked={checked}
                          onChange={() => toggleSubnet(subnet.id)}
                          aria-label={`Select subnet ${subnet.name}`}
                        />
                        <span>{subnet.name}</span>
                      </span>
                      <span className="font-mono text-[12px] text-ink-muted">{subnet.cidr}</span>
                    </label>
                  );
                })}
              </div>
            </div>
          )}

          <div className="space-y-1.5">
            <label htmlFor={cidrsId} className="block text-[12px] font-medium text-ink">
              Explicit CIDRs
            </label>
            <Input
              id={cidrsId}
              value={cidrsText}
              onChange={(e) => setCidrsText(e.target.value)}
              placeholder="10.0.10.0/24, 192.168.1.50/32"
              className="font-mono text-[12px]"
            />
            <p className="text-[12px] text-ink-muted">
              Comma-separated IPv4/IPv6 CIDR blocks or single host IPs (max 4,096 hosts per
              profile).
            </p>
          </div>
        </div>

        <div className="space-y-4 pt-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle">
              Discovery &amp; Ports
            </h3>
            <span className="bg-surface px-2 py-0.5 font-mono text-[11px] tabular-nums text-ink-muted">
              {liveParsedPorts.error
                ? "Invalid ports"
                : isPingOnly
                  ? "Ping-only"
                  : liveParsedPorts.ports.length > 0
                    ? `${liveParsedPorts.ports.length} TCP ${liveParsedPorts.ports.length === 1 ? "port" : "ports"}`
                    : "TCP ports required"}
            </span>
          </div>

          <div className="flex items-center justify-between bg-surface px-4 py-3">
            <div>
              <div className="text-[13px] font-medium text-ink">ICMP Ping Discovery</div>
              <div className="text-[12px] text-ink-muted">
                Probe hosts with ICMP Echo before TCP port scanning. Disable to scan via TCP connect
                directly.
              </div>
            </div>
            <Switch
              checked={icmpPing}
              onCheckedChange={setIcmpPing}
              aria-label="ICMP Ping Discovery"
            />
          </div>

          <div className="flex flex-wrap gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="secondary"
              aria-pressed={isPingOnly}
              className={isPingOnly ? "border-b-2 border-accent text-ink" : undefined}
              onClick={() => {
                setIcmpPing(true);
                setPortsText("");
              }}
            >
              Ping Only
            </Button>
            {(activeProvider?.port_presets ?? []).map((preset) => (
              <Button
                key={preset.id}
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => setPortsText((preset.ports ?? []).join(", "))}
              >
                {preset.label}
              </Button>
            ))}
          </div>

          <div className="space-y-1.5">
            <label htmlFor={portsId} className="block text-[12px] font-medium text-ink">
              TCP Ports
            </label>
            <Input
              id={portsId}
              value={portsText}
              onChange={(e) => setPortsText(e.target.value)}
              placeholder={
                icmpPing
                  ? "Leave empty for ping-only, or e.g. 22, 80, 443"
                  : "22, 80, 443, 3000, 8006, 8123"
              }
              className="font-mono text-[12px]"
            />
            <p className="text-[12px] text-ink-muted">
              {!icmpPing
                ? "At least one TCP port is required when ICMP Ping is disabled."
                : isPingOnly
                  ? "Ping-only scan: skips TCP port scanning and still enriches MAC, reverse DNS, and mDNS."
                  : "Leave empty or select Ping Only to skip TCP port scanning."}
            </p>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <label htmlFor={concurrencyId} className="block text-[12px] font-medium text-ink">
                Concurrency
              </label>
              <Input
                id={concurrencyId}
                type="number"
                min={1}
                max={512}
                value={concurrency}
                onChange={(e) => setConcurrency(e.target.value)}
                className="font-mono tabular-nums"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor={timeoutId} className="block text-[12px] font-medium text-ink">
                Probe Timeout (ms)
              </label>
              <Input
                id={timeoutId}
                type="number"
                min={100}
                max={15000}
                value={timeoutMs}
                onChange={(e) => setTimeoutMs(e.target.value)}
                className="font-mono tabular-nums"
              />
            </div>
          </div>
        </div>

        <div className="space-y-4 pt-2">
          <div>
            <h3 className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle">
              Schedule &amp; State
            </h3>
          </div>

          <div className="space-y-2">
            <label htmlFor={cronId} className="block text-[12px] font-medium text-ink">
              Cron Schedule (optional)
            </label>
            <div className="flex flex-wrap gap-1.5">
              {CRON_PRESETS.map((preset) => {
                const selected = cronExpr.trim() === preset.expr;
                return (
                  <Button
                    key={preset.label}
                    type="button"
                    size="sm"
                    variant="secondary"
                    aria-pressed={selected}
                    className={selected ? "border-b-2 border-accent text-ink" : undefined}
                    onClick={() => setCronExpr(preset.expr)}
                  >
                    {preset.label}
                  </Button>
                );
              })}
            </div>
            <Input
              id={cronId}
              value={cronExpr}
              onChange={(e) => setCronExpr(e.target.value)}
              placeholder="Leave empty for manual-only, or e.g. */15 * * * *"
              className="font-mono text-[12px]"
            />
            <p className="text-[12px] text-ink-muted">
              Standard 5-field UTC cron expression (minute hour day-of-month month day-of-week).
            </p>
          </div>

          <div className="flex items-center justify-between bg-surface px-4 py-3">
            <div>
              <div className="text-[13px] font-medium text-ink">Profile Enabled</div>
              <div className="text-[12px] text-ink-muted">
                Disabled profiles cannot be manually triggered and pause their cron schedule.
              </div>
            </div>
            <Switch
              checked={enabled}
              onCheckedChange={setEnabled}
              aria-label="Enable scan profile"
            />
          </div>
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-hairline pt-4">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={saveMutation.isPending}>
            {saveMutation.isPending
              ? isEditing
                ? "Saving..."
                : "Creating..."
              : isEditing
                ? "Save Profile"
                : "Create Profile"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
