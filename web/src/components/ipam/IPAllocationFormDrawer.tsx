import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InventoryIPAllocation,
  type InventoryNodeTreeItem,
  type InventorySubnet,
  createIPAllocation,
  getNextAvailableIP,
  updateIPAllocation,
} from "@/lib/api/client";
import { flattenNodeTree } from "@/lib/inventory";
import {
  ALLOCATION_STATUS_OPTIONS,
  ALLOCATION_TYPE_OPTIONS,
  type AllocationStatusValue,
  type AllocationTypeValue,
} from "@/lib/ipam";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Sparkles } from "lucide-react";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

interface IPAllocationFormDrawerProps {
  open: boolean;
  allocation?: InventoryIPAllocation | null;
  fixedSubnet?: InventorySubnet | null;
  subnets?: InventorySubnet[];
  defaultNodeId?: string;
  initialAddress?: string;
  initialInDhcpRange?: boolean;
  treeRoots: InventoryNodeTreeItem[];
  onClose: () => void;
}

const EMPTY_SUBNETS: InventorySubnet[] = [];

export function IPAllocationFormDrawer({
  open,
  allocation,
  fixedSubnet,
  subnets = EMPTY_SUBNETS,
  defaultNodeId,
  initialAddress,
  initialInDhcpRange,
  treeRoots,
  onClose,
}: IPAllocationFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(allocation);

  const subnetSelectId = useId();
  const addressId = useId();
  const macId = useId();
  const typeId = useId();
  const statusId = useId();
  const nodeIdField = useId();
  const notesId = useId();

  const [subnetId, setSubnetId] = useState("");
  const [address, setAddress] = useState("");
  const [suggestedInDhcp, setSuggestedInDhcp] = useState<boolean | null>(null);
  const [macAddress, setMacAddress] = useState("");
  const [allocationType, setAllocationType] = useState<AllocationTypeValue>("static");
  const [status, setStatus] = useState<AllocationStatusValue>("active");
  const [nodeId, setNodeId] = useState("");
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const invalidateIPAM = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "subnets"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "proxy-routes"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const createMutation = useMutation({
    mutationFn: createIPAllocation,
    onSuccess: async () => {
      await invalidateIPAM();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({
      id,
      payload,
    }: {
      id: string;
      payload: Parameters<typeof updateIPAllocation>[1];
    }) => updateIPAllocation(id, payload),
    onSuccess: async () => {
      await invalidateIPAM();
      onClose();
    },
  });

  const nextIPMutation = useMutation({
    mutationFn: (targetSubnetId: string) => getNextAvailableIP(targetSubnetId),
    onSuccess: (res) => {
      setAddress(res.address);
      setSuggestedInDhcp(res.in_dhcp_range);
      setValidationError(null);
    },
  });

  const resetCreate = createMutation.reset;
  const resetUpdate = updateMutation.reset;
  const resetNextIP = nextIPMutation.reset;

  const firstSubnetId = subnets[0]?.id ?? "";

  useEffect(() => {
    if (!open) {
      return;
    }
    setValidationError(null);
    resetCreate();
    resetUpdate();
    resetNextIP();

    if (allocation) {
      setSubnetId(allocation.subnet_id);
      setAddress(allocation.address);
      setSuggestedInDhcp(null);
      setMacAddress(allocation.mac_address ?? "");
      setAllocationType(allocation.allocation_type as AllocationTypeValue);
      setStatus(allocation.status as AllocationStatusValue);
      setNodeId(allocation.node_id ?? "");
      setNotes(allocation.notes ?? "");
    } else {
      const initialSub = fixedSubnet?.id ?? firstSubnetId;
      setSubnetId(initialSub);
      setAddress(initialAddress ?? "");
      setSuggestedInDhcp(initialAddress ? (initialInDhcpRange ?? null) : null);
      setMacAddress("");
      setAllocationType("static");
      setStatus("active");
      setNodeId(defaultNodeId ?? "");
      setNotes("");
    }
  }, [
    allocation,
    defaultNodeId,
    firstSubnetId,
    fixedSubnet?.id,
    initialAddress,
    initialInDhcpRange,
    open,
    resetCreate,
    resetNextIP,
    resetUpdate,
  ]);

  const nodeOptions = useMemo(() => flattenNodeTree(treeRoots), [treeRoots]);

  const handleSuggestNextIP = () => {
    const targetSubnet = fixedSubnet?.id ?? subnetId;
    if (!targetSubnet) {
      setValidationError("Select a subnet first to suggest the next available IP.");
      return;
    }
    setValidationError(null);
    nextIPMutation.mutate(targetSubnet);
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const targetSubnetId = fixedSubnet?.id ?? subnetId;
    if (!isEdit && !targetSubnetId) {
      setValidationError("Subnet is required.");
      return;
    }

    const trimmedAddress = address.trim();
    if (!trimmedAddress) {
      setValidationError("IP address is required.");
      return;
    }

    if (isEdit && allocation) {
      updateMutation.mutate({
        id: allocation.id,
        payload: {
          address: trimmedAddress,
          mac_address: macAddress.trim(),
          allocation_type: allocationType,
          status,
          node_id: nodeId,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      subnet_id: targetSubnetId,
      address: trimmedAddress,
      ...(macAddress.trim() ? { mac_address: macAddress.trim() } : {}),
      allocation_type: allocationType,
      status,
      ...(nodeId ? { node_id: nodeId } : {}),
      notes,
    });
  };

  const pending = createMutation.isPending || updateMutation.isPending;
  const activeError =
    validationError ??
    (nextIPMutation.error instanceof Error
      ? nextIPMutation.error.message
      : createMutation.error instanceof Error
        ? createMutation.error.message
        : updateMutation.error instanceof Error
          ? updateMutation.error.message
          : null);

  const effectiveSubnetId = fixedSubnet?.id ?? subnetId;

  return (
    <Drawer
      open={open}
      title={isEdit ? `Edit ${allocation?.address ?? "IP Allocation"}` : "Allocate IP"}
      description={
        isEdit
          ? "Update IP assignment, MAC address, allocation type, status, or linked Node."
          : "Assign a static, DHCP, reserved, or VIP address inside a subnet."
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

        {!isEdit && !fixedSubnet && (
          <div className="space-y-1.5">
            <label
              htmlFor={subnetSelectId}
              className="block text-[12px] font-medium text-ink-muted"
            >
              Subnet
            </label>
            <Select
              id={subnetSelectId}
              value={subnetId}
              onChange={(e) => {
                setSubnetId(e.target.value);
                setSuggestedInDhcp(null);
              }}
              className="w-full"
            >
              <option value="">Select subnet...</option>
              {subnets.map((sub) => (
                <option key={sub.id} value={sub.id}>
                  {sub.name} ({sub.cidr})
                </option>
              ))}
            </Select>
          </div>
        )}

        {fixedSubnet && !isEdit && (
          <div className="bg-surface px-3.5 py-2.5">
            <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
              Target Subnet
            </div>
            <div className="mt-0.5 flex items-center gap-2 text-[13px] text-ink">
              <span className="font-medium">{fixedSubnet.name}</span>
              <span className="font-mono text-[12px] text-ink-muted">{fixedSubnet.cidr}</span>
            </div>
          </div>
        )}

        <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <label htmlFor={addressId} className="block text-[12px] font-medium text-ink-muted">
              IP address
            </label>
            {!isEdit && (
              <Button
                variant="secondary"
                size="sm"
                disabled={!effectiveSubnetId || nextIPMutation.isPending}
                onClick={handleSuggestNextIP}
              >
                <Sparkles size={16} strokeWidth={1.5} />
                <span>{nextIPMutation.isPending ? "Finding..." : "Suggest Next IP"}</span>
              </Button>
            )}
          </div>
          <Input
            id={addressId}
            type="text"
            placeholder="10.0.10.20 or fd00:10::20"
            value={address}
            onChange={(e) => {
              setAddress(e.target.value);
              setSuggestedInDhcp(null);
            }}
            className="font-mono"
            required
          />
          {suggestedInDhcp !== null && (
            <p className="text-[12px] text-ink-muted">
              {suggestedInDhcp
                ? "Suggested address falls inside the configured DHCP pool."
                : "Suggested address is outside the DHCP pool."}
            </p>
          )}
        </div>

        <div className="space-y-1.5">
          <label htmlFor={macId} className="block text-[12px] font-medium text-ink-muted">
            MAC address
          </label>
          <Input
            id={macId}
            type="text"
            placeholder="aa:bb:cc:dd:ee:ff"
            value={macAddress}
            onChange={(e) => setMacAddress(e.target.value)}
            className="font-mono"
          />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={typeId} className="block text-[12px] font-medium text-ink-muted">
              Allocation type
            </label>
            <Select
              id={typeId}
              value={allocationType}
              onChange={(e) => setAllocationType(e.target.value as AllocationTypeValue)}
              className="w-full"
            >
              {ALLOCATION_TYPE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>

          <div className="space-y-1.5">
            <label htmlFor={statusId} className="block text-[12px] font-medium text-ink-muted">
              Status
            </label>
            <Select
              id={statusId}
              value={status}
              onChange={(e) => setStatus(e.target.value as AllocationStatusValue)}
              className="w-full"
            >
              {ALLOCATION_STATUS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={nodeIdField} className="block text-[12px] font-medium text-ink-muted">
            Linked node
          </label>
          <Select
            id={nodeIdField}
            value={nodeId}
            onChange={(e) => setNodeId(e.target.value)}
            className="w-full"
          >
            <option value="">Unassigned</option>
            {nodeOptions.map((opt) => (
              <option key={opt.id} value={opt.id}>
                {"  ".repeat(opt.depth)}
                {opt.name}
              </option>
            ))}
          </Select>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Notes
          </label>
          <textarea
            id={notesId}
            rows={4}
            placeholder="Interface name (e.g. vmbr0), reservation purpose, or DNS note..."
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
            {pending ? "Saving..." : isEdit ? "Save Changes" : "Save Allocation"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
