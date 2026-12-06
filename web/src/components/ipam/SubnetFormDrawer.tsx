import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import {
  type InventorySubnet,
  type InventoryTag,
  createSubnet,
  updateSubnet,
} from "@/lib/api/client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useState } from "react";

interface SubnetFormDrawerProps {
  open: boolean;
  subnet?: InventorySubnet | null;
  tags: InventoryTag[];
  onClose: () => void;
}

export function SubnetFormDrawer({ open, subnet, tags, onClose }: SubnetFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(subnet);

  const nameId = useId();
  const vlanIdField = useId();
  const cidrId = useId();
  const gatewayId = useId();
  const dhcpStartId = useId();
  const dhcpEndId = useId();
  const countDhcpPoolId = useId();
  const descriptionId = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [vlanId, setVlanId] = useState("");
  const [cidr, setCidr] = useState("");
  const [gateway, setGateway] = useState("");
  const [dhcpStart, setDhcpStart] = useState("");
  const [dhcpEnd, setDhcpEnd] = useState("");
  const [countDhcpPool, setCountDhcpPool] = useState(false);
  const [description, setDescription] = useState("");
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const invalidateSubnets = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
  };

  const createMutation = useMutation({
    mutationFn: createSubnet,
    onSuccess: async () => {
      await invalidateSubnets();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: Parameters<typeof updateSubnet>[1] }) =>
      updateSubnet(id, payload),
    onSuccess: async () => {
      await invalidateSubnets();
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
    if (subnet) {
      setName(subnet.name);
      setVlanId(subnet.vlan_id !== undefined ? String(subnet.vlan_id) : "");
      setCidr(subnet.cidr);
      setGateway(subnet.gateway ?? "");
      setDhcpStart(subnet.dhcp_start ?? "");
      setDhcpEnd(subnet.dhcp_end ?? "");
      setCountDhcpPool(Boolean(subnet.count_dhcp_pool));
      setDescription(subnet.description ?? "");
      setSelectedTagIds((subnet.tags ?? []).map((t) => t.id));
      setNotes(subnet.notes ?? "");
    } else {
      setName("");
      setVlanId("");
      setCidr("");
      setGateway("");
      setDhcpStart("");
      setDhcpEnd("");
      setCountDhcpPool(false);
      setDescription("");
      setSelectedTagIds([]);
      setNotes("");
    }
  }, [open, resetCreate, resetUpdate, subnet]);

  const toggleTag = (tagId: string) => {
    setSelectedTagIds((prev) =>
      prev.includes(tagId) ? prev.filter((id) => id !== tagId) : [...prev, tagId],
    );
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setValidationError("Subnet name is required.");
      return;
    }

    const trimmedCidr = cidr.trim();
    if (!trimmedCidr) {
      setValidationError("CIDR prefix is required.");
      return;
    }

    let parsedVlan: number | undefined;
    const trimmedVlan = vlanId.trim();
    if (trimmedVlan !== "") {
      const n = Number(trimmedVlan);
      if (!Number.isInteger(n) || n < 1 || n > 4094) {
        setValidationError("VLAN ID must be a whole number between 1 and 4094.");
        return;
      }
      parsedVlan = n;
    }

    const trimmedGateway = gateway.trim();
    const trimmedDhcpStart = dhcpStart.trim();
    const trimmedDhcpEnd = dhcpEnd.trim();
    if ((trimmedDhcpStart === "") !== (trimmedDhcpEnd === "")) {
      setValidationError("Provide both DHCP pool start and end addresses, or leave both blank.");
      return;
    }

    if (isEdit && subnet) {
      updateMutation.mutate({
        id: subnet.id,
        payload: {
          name: trimmedName,
          vlan_id: parsedVlan ?? 0,
          cidr: trimmedCidr,
          gateway: trimmedGateway,
          dhcp_start: trimmedDhcpStart,
          dhcp_end: trimmedDhcpEnd,
          count_dhcp_pool: Boolean(trimmedDhcpStart && trimmedDhcpEnd && countDhcpPool),
          description: description.trim(),
          tag_ids: selectedTagIds,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      ...(parsedVlan !== undefined ? { vlan_id: parsedVlan } : {}),
      cidr: trimmedCidr,
      ...(trimmedGateway ? { gateway: trimmedGateway } : {}),
      ...(trimmedDhcpStart ? { dhcp_start: trimmedDhcpStart, dhcp_end: trimmedDhcpEnd } : {}),
      ...(trimmedDhcpStart && trimmedDhcpEnd && countDhcpPool ? { count_dhcp_pool: true } : {}),
      description: description.trim(),
      tag_ids: selectedTagIds,
      notes,
    });
  };

  const hasDhcpPool = Boolean(dhcpStart.trim() && dhcpEnd.trim());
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
      title={isEdit ? `Edit ${subnet?.name ?? "Subnet"}` : "New Subnet"}
      description={
        isEdit
          ? "Update CIDR configuration, VLAN scope, DHCP pool bounds, tags, or Markdown documentation."
          : "Define an IPv4 or IPv6 network/VLAN subnet with gateway and optional DHCP range."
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

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div className="space-y-1.5 sm:col-span-2">
            <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
              Subnet name
            </label>
            <Input
              id={nameId}
              type="text"
              placeholder="e.g. Management LAN, Servers IPv6"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={vlanIdField} className="block text-[12px] font-medium text-ink-muted">
              VLAN ID
            </label>
            <Input
              id={vlanIdField}
              type="text"
              inputMode="numeric"
              placeholder="e.g. 10"
              value={vlanId}
              onChange={(e) => setVlanId(e.target.value)}
              className="font-mono"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={cidrId} className="block text-[12px] font-medium text-ink-muted">
              CIDR prefix
            </label>
            <Input
              id={cidrId}
              type="text"
              placeholder="10.0.10.0/24 or fd00:10::/64"
              value={cidr}
              onChange={(e) => setCidr(e.target.value)}
              className="font-mono"
              required
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={gatewayId} className="block text-[12px] font-medium text-ink-muted">
              Gateway
            </label>
            <Input
              id={gatewayId}
              type="text"
              placeholder="10.0.10.1 or fd00:10::1"
              value={gateway}
              onChange={(e) => setGateway(e.target.value)}
              className="font-mono"
            />
          </div>
        </div>

        <div className="space-y-3">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label htmlFor={dhcpStartId} className="block text-[12px] font-medium text-ink-muted">
                DHCP pool start
              </label>
              <Input
                id={dhcpStartId}
                type="text"
                placeholder="10.0.10.100"
                value={dhcpStart}
                onChange={(e) => {
                  const nextVal = e.target.value;
                  setDhcpStart(nextVal);
                  if (!nextVal.trim()) {
                    setCountDhcpPool(false);
                  }
                }}
                className="font-mono"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor={dhcpEndId} className="block text-[12px] font-medium text-ink-muted">
                DHCP pool end
              </label>
              <Input
                id={dhcpEndId}
                type="text"
                placeholder="10.0.10.199"
                value={dhcpEnd}
                onChange={(e) => {
                  const nextVal = e.target.value;
                  setDhcpEnd(nextVal);
                  if (!nextVal.trim()) {
                    setCountDhcpPool(false);
                  }
                }}
                className="font-mono"
              />
            </div>
          </div>

          <div className="flex items-start gap-2.5 bg-surface px-3 py-2.5">
            <Checkbox
              id={countDhcpPoolId}
              checked={hasDhcpPool && countDhcpPool}
              disabled={!hasDhcpPool}
              onChange={(e) => setCountDhcpPool(e.target.checked)}
              className="mt-0.5"
            />
            <label
              htmlFor={countDhcpPoolId}
              className={
                !hasDhcpPool
                  ? "cursor-not-allowed space-y-0.5 text-[12px] text-ink-subtle"
                  : "cursor-pointer space-y-0.5 text-[12px] text-ink"
              }
            >
              <span className="block font-medium">Count DHCP pool as occupied</span>
              <span className="block text-[11px] text-ink-muted">
                Include the entire DHCP pool in subnet utilization and availability without
                double-counting tracked allocations inside the pool.
              </span>
            </label>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={descriptionId} className="block text-[12px] font-medium text-ink-muted">
            Description
          </label>
          <Input
            id={descriptionId}
            type="text"
            placeholder="Purpose, switch ports, or firewall zone"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
        </div>

        <fieldset className="space-y-2">
          <legend className="text-[12px] font-medium text-ink-muted">Tags</legend>
          {tags.length === 0 ? (
            <p className="bg-surface px-3 py-2.5 text-[12px] text-ink-subtle">
              No shared tags yet. Create tags via Manage Tags.
            </p>
          ) : (
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              {tags.map((tag) => {
                const checkboxId = `${nameId}-tag-${tag.id}`;
                const checked = selectedTagIds.includes(tag.id);
                return (
                  <div
                    key={tag.id}
                    className="flex items-center gap-2.5 bg-surface px-2.5 py-2 transition-colors duration-150 hover:bg-canvas"
                  >
                    <Checkbox
                      id={checkboxId}
                      checked={checked}
                      onChange={() => toggleTag(tag.id)}
                    />
                    <span
                      aria-hidden="true"
                      className="inline-block h-1.5 w-1.5 shrink-0"
                      style={{ backgroundColor: tag.color }}
                    />
                    <label
                      htmlFor={checkboxId}
                      className="cursor-pointer truncate text-[12px] text-ink"
                    >
                      {tag.name}
                    </label>
                  </div>
                );
              })}
            </div>
          )}
        </fieldset>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Markdown notes
          </label>
          <textarea
            id={notesId}
            rows={5}
            placeholder="Routing rules, VLAN trunking notes, DHCP server config..."
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle transition-colors duration-150 focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          />
        </div>

        <div className="flex items-center justify-end gap-3 pt-2">
          <Button variant="ghost" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" size="sm" disabled={pending}>
            {pending ? "Saving..." : isEdit ? "Save Changes" : "Create Subnet"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
