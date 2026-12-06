import { EntityChecksPauseSection } from "@/components/checks/EntityChecksPauseSection";
import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { EntityWikiSection } from "@/components/wiki/EntityWikiSection";
import {
  type InventoryDNSRecord,
  type InventoryDNSZone,
  createDNSRecord,
  listIPAllocations,
  listServices,
  updateDNSRecord,
} from "@/lib/api/client";
import {
  type DNSRecordTypeValue,
  DNS_RECORD_TYPE_OPTIONS,
  matchesRecordIPFamily,
  placeholderForRecordType,
  supportsDynamicIPLink,
} from "@/lib/dns";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

type ValueSourceMode = "static" | "ip_allocation" | "service";

interface DNSRecordFormDrawerProps {
  open: boolean;
  record?: InventoryDNSRecord | null;
  fixedZone?: InventoryDNSZone | null;
  zones?: InventoryDNSZone[];
  defaultIPAllocationId?: string;
  defaultServiceId?: string;
  defaultRecordType?: DNSRecordTypeValue;
  onClose: () => void;
}

const EMPTY_ZONES: InventoryDNSZone[] = [];

export function DNSRecordFormDrawer({
  open,
  record,
  fixedZone,
  zones = EMPTY_ZONES,
  defaultIPAllocationId,
  defaultServiceId,
  defaultRecordType = "A",
  onClose,
}: DNSRecordFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(record);

  const zoneSelectId = useId();
  const typeId = useId();
  const nameId = useId();
  const valueId = useId();
  const ipSelectId = useId();
  const serviceSelectId = useId();
  const ttlId = useId();
  const managedId = useId();
  const notesId = useId();

  const [zoneId, setZoneId] = useState("");
  const [recordType, setRecordType] = useState<DNSRecordTypeValue>(defaultRecordType);
  const [name, setName] = useState("");
  const [sourceMode, setSourceMode] = useState<ValueSourceMode>("static");
  const [staticValue, setStaticValue] = useState("");
  const [ipAllocationId, setIpAllocationId] = useState("");
  const [serviceId, setServiceId] = useState("");
  const [ttl, setTtl] = useState("");
  const [managed, setManaged] = useState(true);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const allocationsQuery = useQuery({
    queryKey: ["inventory", "ip-allocations", "for-dns-form"],
    queryFn: () => listIPAllocations({ page: 1, page_size: 100 }),
    enabled: open,
    retry: false,
  });

  const servicesQuery = useQuery({
    queryKey: ["inventory", "services", "for-dns-form"],
    queryFn: () => listServices({ page: 1, page_size: 100 }),
    enabled: open,
    retry: false,
  });

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const createMutation = useMutation({
    mutationFn: createDNSRecord,
    onSuccess: async () => {
      await invalidateAll();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({
      id,
      payload,
    }: {
      id: string;
      payload: Parameters<typeof updateDNSRecord>[1];
    }) => updateDNSRecord(id, payload),
    onSuccess: async () => {
      await invalidateAll();
      onClose();
    },
  });

  const resetCreate = createMutation.reset;
  const resetUpdate = updateMutation.reset;
  const firstZoneId = zones[0]?.id ?? "";

  useEffect(() => {
    if (!open) {
      return;
    }
    setValidationError(null);
    resetCreate();
    resetUpdate();

    if (record) {
      setZoneId(record.zone_id);
      setRecordType(record.record_type as DNSRecordTypeValue);
      setName(record.name);
      if (record.ip_allocation_id) {
        setSourceMode("ip_allocation");
        setIpAllocationId(record.ip_allocation_id);
        setServiceId("");
        setStaticValue("");
      } else if (record.service_id) {
        setSourceMode("service");
        setServiceId(record.service_id);
        setIpAllocationId("");
        setStaticValue("");
      } else {
        setSourceMode("static");
        setStaticValue(record.value ?? record.resolved_value ?? "");
        setIpAllocationId("");
        setServiceId("");
      }
      setTtl(record.ttl !== undefined ? String(record.ttl) : "");
      setManaged(record.managed);
      setNotes(record.notes ?? "");
    } else {
      setZoneId(fixedZone?.id ?? firstZoneId);
      setRecordType(defaultRecordType);
      setName("");
      if (defaultIPAllocationId) {
        setSourceMode("ip_allocation");
        setIpAllocationId(defaultIPAllocationId);
        setServiceId("");
      } else if (defaultServiceId) {
        setSourceMode("service");
        setServiceId(defaultServiceId);
        setIpAllocationId("");
      } else {
        setSourceMode("static");
        setIpAllocationId("");
        setServiceId("");
      }
      setStaticValue("");
      setTtl("");
      setManaged(true);
      setNotes("");
    }
  }, [
    defaultIPAllocationId,
    defaultRecordType,
    defaultServiceId,
    firstZoneId,
    fixedZone?.id,
    open,
    record,
    resetCreate,
    resetUpdate,
  ]);

  const canLinkDynamically = supportsDynamicIPLink(recordType);

  useEffect(() => {
    if (!canLinkDynamically && sourceMode !== "static") {
      setSourceMode("static");
      setIpAllocationId("");
      setServiceId("");
    }
  }, [canLinkDynamically, sourceMode]);

  const compatibleAllocations = useMemo(() => {
    const items = allocationsQuery.data?.items ?? [];
    return items.filter((a) => matchesRecordIPFamily(recordType, a.address));
  }, [allocationsQuery.data?.items, recordType]);

  const compatibleServices = useMemo(() => {
    const items = servicesQuery.data?.items ?? [];
    return items.filter(
      (s) => Boolean(s.ip_address) && matchesRecordIPFamily(recordType, s.ip_address ?? ""),
    );
  }, [recordType, servicesQuery.data?.items]);

  const selectedAllocation = useMemo(
    () => (allocationsQuery.data?.items ?? []).find((a) => a.id === ipAllocationId),
    [allocationsQuery.data?.items, ipAllocationId],
  );

  const selectedService = useMemo(
    () => (servicesQuery.data?.items ?? []).find((s) => s.id === serviceId),
    [serviceId, servicesQuery.data?.items],
  );

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const targetZoneId = fixedZone?.id ?? zoneId;
    if (!isEdit && !targetZoneId) {
      setValidationError("DNS zone is required.");
      return;
    }

    const trimmedName = name.trim();
    if (!trimmedName) {
      setValidationError("Record name is required (use @ for zone apex).");
      return;
    }

    let parsedTTL: number | undefined;
    if (ttl.trim() !== "") {
      const n = Number(ttl.trim());
      if (!Number.isInteger(n) || n < 1 || n > 2147483647) {
        setValidationError("TTL override must be a positive integer in seconds.");
        return;
      }
      parsedTTL = n;
    }

    if (sourceMode === "ip_allocation" && !ipAllocationId) {
      setValidationError("Select an IP allocation to link dynamically.");
      return;
    }
    if (sourceMode === "service" && !serviceId) {
      setValidationError("Select a service with a compatible IP allocation.");
      return;
    }
    if (sourceMode === "static" && !staticValue.trim()) {
      setValidationError(`Static value is required for ${recordType} records.`);
      return;
    }

    if (isEdit && record) {
      updateMutation.mutate({
        id: record.id,
        payload: {
          record_type: recordType,
          name: trimmedName,
          value: sourceMode === "static" ? staticValue.trim() : "",
          ip_allocation_id: sourceMode === "ip_allocation" ? ipAllocationId : "",
          service_id: sourceMode === "service" ? serviceId : "",
          ttl: parsedTTL ?? 0,
          managed,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      zone_id: targetZoneId,
      record_type: recordType,
      name: trimmedName,
      ...(sourceMode === "static" ? { value: staticValue.trim() } : {}),
      ...(sourceMode === "ip_allocation" ? { ip_allocation_id: ipAllocationId } : {}),
      ...(sourceMode === "service" ? { service_id: serviceId } : {}),
      ...(parsedTTL !== undefined ? { ttl: parsedTTL } : {}),
      managed,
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

  const activeZoneName =
    fixedZone?.name ?? zones.find((z) => z.id === zoneId)?.name ?? record?.zone_name ?? "";

  return (
    <Drawer
      open={open}
      title={isEdit ? `Edit ${record?.fqdn ?? "DNS Record"}` : "New DNS Record"}
      description={
        isEdit
          ? "Update record target, dynamic asset link, TTL override, or managed ownership."
          : "Add a static DNS record or link an A/AAAA record dynamically to an IP Allocation or Service."
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5" noValidate>
        {activeError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
          >
            {activeError}
          </div>
        )}

        {!isEdit && !fixedZone && (
          <div className="space-y-1.5">
            <label htmlFor={zoneSelectId} className="block text-[12px] font-medium text-ink-muted">
              DNS zone
            </label>
            <Select
              id={zoneSelectId}
              value={zoneId}
              onChange={(e) => setZoneId(e.target.value)}
              className="w-full"
            >
              <option value="">Select zone...</option>
              {zones.map((z) => (
                <option key={z.id} value={z.id}>
                  {z.name}
                </option>
              ))}
            </Select>
          </div>
        )}

        {fixedZone && !isEdit && (
          <div className="bg-surface px-3.5 py-2.5">
            <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
              Target Zone
            </div>
            <div className="mt-0.5 flex items-center gap-2 text-[13px] text-ink">
              <span className="font-mono font-medium">{fixedZone.name}</span>
              <span className="font-mono text-[12px] tabular-nums text-ink-muted">
                Default TTL {fixedZone.default_ttl}s
              </span>
            </div>
          </div>
        )}

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div className="space-y-1.5">
            <label htmlFor={typeId} className="block text-[12px] font-medium text-ink-muted">
              Record type
            </label>
            <Select
              id={typeId}
              value={recordType}
              onChange={(e) => setRecordType(e.target.value as DNSRecordTypeValue)}
              className="w-full font-mono"
            >
              {DNS_RECORD_TYPE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>

          <div className="space-y-1.5 sm:col-span-2">
            <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
              Record name
            </label>
            <Input
              id={nameId}
              type="text"
              placeholder="pve-01 or @"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="font-mono"
              required
            />
            {activeZoneName && name.trim() && (
              <p className="font-mono text-[11px] text-ink-subtle">
                FQDN:{" "}
                {name.trim() === "@" || name.trim().toLowerCase() === activeZoneName
                  ? activeZoneName
                  : `${name.trim().replace(/\.$/, "")}.${activeZoneName}`}
              </p>
            )}
          </div>
        </div>

        <div className="space-y-3">
          <span className="block text-[12px] font-medium text-ink-muted">Value source</span>
          <div className="grid grid-cols-3 gap-1 bg-surface p-1">
            {(
              [
                { id: "static", label: "Static Value", disabled: false },
                { id: "ip_allocation", label: "Link IP", disabled: !canLinkDynamically },
                { id: "service", label: "Link Service", disabled: !canLinkDynamically },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                disabled={opt.disabled}
                onClick={() => setSourceMode(opt.id)}
                className={cn(
                  "h-8 cursor-pointer px-2 text-[12px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-not-allowed disabled:opacity-40",
                  sourceMode === opt.id
                    ? "bg-accent text-white"
                    : "text-ink-muted hover:bg-elevated hover:text-ink",
                )}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {sourceMode === "static" && (
            <div className="space-y-1.5">
              <label htmlFor={valueId} className="block text-[12px] font-medium text-ink-muted">
                Record value
              </label>
              <Input
                id={valueId}
                type="text"
                placeholder={placeholderForRecordType(recordType)}
                value={staticValue}
                onChange={(e) => setStaticValue(e.target.value)}
                className="font-mono"
                required
              />
            </div>
          )}

          {sourceMode === "ip_allocation" && (
            <div className="space-y-2">
              <label htmlFor={ipSelectId} className="block text-[12px] font-medium text-ink-muted">
                Linked IP allocation ({recordType === "AAAA" ? "IPv6" : "IPv4"})
              </label>
              <Select
                id={ipSelectId}
                value={ipAllocationId}
                onChange={(e) => setIpAllocationId(e.target.value)}
                className="w-full font-mono"
              >
                <option value="">Select IP allocation...</option>
                {compatibleAllocations.map((alloc) => (
                  <option key={alloc.id} value={alloc.id}>
                    {alloc.address}
                    {alloc.node_name ? ` — ${alloc.node_name}` : ""} ({alloc.subnet_name})
                  </option>
                ))}
              </Select>
              {selectedAllocation && (
                <div className="bg-surface px-3 py-2 text-[12px] text-ink-muted">
                  Resolves dynamically to{" "}
                  <span className="font-mono font-medium text-ink">
                    {selectedAllocation.address}
                  </span>
                </div>
              )}
            </div>
          )}

          {sourceMode === "service" && (
            <div className="space-y-2">
              <label
                htmlFor={serviceSelectId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Linked service ({recordType === "AAAA" ? "IPv6" : "IPv4"} bound)
              </label>
              <Select
                id={serviceSelectId}
                value={serviceId}
                onChange={(e) => setServiceId(e.target.value)}
                className="w-full"
              >
                <option value="">Select service...</option>
                {compatibleServices.map((svc) => (
                  <option key={svc.id} value={svc.id}>
                    {svc.name} ({svc.ip_address} · {svc.node_name})
                  </option>
                ))}
              </Select>
              {selectedService?.ip_address && (
                <div className="bg-surface px-3 py-2 text-[12px] text-ink-muted">
                  Resolves dynamically from {selectedService.name} to{" "}
                  <span className="font-mono font-medium text-ink">
                    {selectedService.ip_address}
                  </span>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={ttlId} className="block text-[12px] font-medium text-ink-muted">
              TTL override (optional)
            </label>
            <Input
              id={ttlId}
              type="number"
              min={1}
              max={2147483647}
              placeholder="Inherit zone default"
              value={ttl}
              onChange={(e) => setTtl(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="flex flex-col justify-end space-y-1.5">
            <label
              htmlFor={managedId}
              className="flex cursor-pointer items-center justify-between bg-surface px-3 py-2"
            >
              <span className="text-[12px] font-medium text-ink">Homa managed</span>
              <Switch
                id={managedId}
                aria-label="Homa managed"
                checked={managed}
                onCheckedChange={setManaged}
              />
            </label>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Notes
          </label>
          <textarea
            id={notesId}
            rows={3}
            placeholder="Record purpose, split-DNS notes, or external owner..."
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
            {pending ? "Saving..." : isEdit ? "Save Record" : "Create Record"}
          </Button>
        </div>
      </form>

      {open && record && (
        <div className="mt-6">
          <EntityChecksPauseSection
            entityType="dns_record"
            entityId={record.id}
            entityLabel={`${record.record_type} ${record.fqdn}`}
          />
        </div>
      )}

      {open && record && (
        <EntityWikiSection
          entityType="dns_record"
          entityId={record.id}
          entityLabel={`${record.record_type} ${record.fqdn}`}
          suggestedTitle={record.fqdn}
          variant="drawer"
        />
      )}
    </Drawer>
  );
}
