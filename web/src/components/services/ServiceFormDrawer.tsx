import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InventoryNodeTreeItem,
  type InventoryService,
  type InventoryTag,
  createService,
  listIPAllocations,
  updateService,
} from "@/lib/api/client";
import { flattenNodeTree } from "@/lib/inventory";
import {
  SERVICE_PROTOCOL_OPTIONS,
  SERVICE_STATUS_OPTIONS,
  type ServiceProtocolValue,
  type ServiceStatusValue,
} from "@/lib/services";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

interface ServiceFormDrawerProps {
  open: boolean;
  service?: InventoryService | null;
  defaultNodeId?: string;
  treeRoots: InventoryNodeTreeItem[];
  tags: InventoryTag[];
  onClose: () => void;
}

export function ServiceFormDrawer({
  open,
  service,
  defaultNodeId,
  treeRoots,
  tags,
  onClose,
}: ServiceFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(service);

  const nameId = useId();
  const nodeFieldId = useId();
  const ipFieldId = useId();
  const portId = useId();
  const protocolId = useId();
  const statusId = useId();
  const urlId = useId();
  const appTypeId = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [nodeId, setNodeId] = useState("");
  const [ipAllocationId, setIpAllocationId] = useState("");
  const [portInput, setPortInput] = useState("");
  const [protocol, setProtocol] = useState<ServiceProtocolValue>("https");
  const [status, setStatus] = useState<ServiceStatusValue>("active");
  const [url, setUrl] = useState("");
  const [appType, setAppType] = useState("");
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const nodeAllocationsQuery = useQuery({
    queryKey: ["inventory", "ip-allocations", "service-picker", "node", nodeId],
    queryFn: () => listIPAllocations({ node_id: nodeId, page: 1, page_size: 100 }),
    enabled: open && nodeId.length > 0,
    retry: false,
  });

  const allAllocationsQuery = useQuery({
    queryKey: ["inventory", "ip-allocations", "service-picker", "floating"],
    queryFn: () => listIPAllocations({ page: 1, page_size: 100 }),
    enabled: open,
    retry: false,
  });

  const invalidateInventory = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "nodes"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const createMutation = useMutation({
    mutationFn: createService,
    onSuccess: async () => {
      await invalidateInventory();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({
      id,
      payload,
    }: {
      id: string;
      payload: Parameters<typeof updateService>[1];
    }) => updateService(id, payload),
    onSuccess: async () => {
      await invalidateInventory();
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
    if (service) {
      setName(service.name);
      setNodeId(service.node_id);
      setIpAllocationId(service.ip_allocation_id ?? "");
      setPortInput(service.port !== undefined ? String(service.port) : "");
      setProtocol(service.protocol as ServiceProtocolValue);
      setStatus(service.status as ServiceStatusValue);
      setUrl(service.url ?? "");
      setAppType(service.app_type ?? "");
      setSelectedTagIds((service.tags ?? []).map((t) => t.id));
      setNotes(service.notes ?? "");
    } else {
      setName("");
      setNodeId(defaultNodeId ?? "");
      setIpAllocationId("");
      setPortInput("");
      setProtocol("https");
      setStatus("active");
      setUrl("");
      setAppType("");
      setSelectedTagIds([]);
      setNotes("");
    }
  }, [defaultNodeId, open, resetCreate, resetUpdate, service]);

  const nodeOptions = useMemo(() => flattenNodeTree(treeRoots), [treeRoots]);

  const eligibleAllocations = useMemo(() => {
    const byId = new Map<
      string,
      { id: string; address: string; subnet_name: string; node_id?: string }
    >();
    if (nodeId) {
      for (const alloc of nodeAllocationsQuery.data?.items ?? []) {
        if (alloc.node_id === nodeId) {
          byId.set(alloc.id, alloc);
        }
      }
    }
    for (const alloc of allAllocationsQuery.data?.items ?? []) {
      if (!alloc.node_id || (nodeId && alloc.node_id === nodeId)) {
        byId.set(alloc.id, alloc);
      }
    }
    if (
      service?.ip_allocation_id &&
      service.ip_address &&
      service.node_id === nodeId &&
      !byId.has(service.ip_allocation_id)
    ) {
      byId.set(service.ip_allocation_id, {
        id: service.ip_allocation_id,
        address: service.ip_address,
        subnet_name: service.subnet_name ?? "Assigned subnet",
        node_id: nodeId,
      });
    }
    return Array.from(byId.values());
  }, [allAllocationsQuery.data?.items, nodeAllocationsQuery.data?.items, nodeId, service]);

  const handleNodeChange = (nextNodeId: string) => {
    setNodeId(nextNodeId);
    if (ipAllocationId) {
      const current = eligibleAllocations.find((a) => a.id === ipAllocationId);
      if (current?.node_id && current.node_id !== nextNodeId) {
        setIpAllocationId("");
      }
    }
  };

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
      setValidationError("Service name is required.");
      return;
    }

    if (!nodeId) {
      setValidationError("Hosting node is required.");
      return;
    }

    let parsedPort: number | undefined;
    const trimmedPort = portInput.trim();
    if (trimmedPort !== "") {
      if (!/^\d+$/.test(trimmedPort)) {
        setValidationError("Port must be a whole number between 1 and 65535.");
        return;
      }
      const num = Number(trimmedPort);
      if (!Number.isInteger(num) || num < 1 || num > 65535) {
        setValidationError("Port must be between 1 and 65535.");
        return;
      }
      parsedPort = num;
    }

    const trimmedURL = url.trim();
    const trimmedAppType = appType.trim();

    if (isEdit && service) {
      updateMutation.mutate({
        id: service.id,
        payload: {
          name: trimmedName,
          node_id: nodeId,
          ip_allocation_id: ipAllocationId,
          port: parsedPort ?? 0,
          protocol,
          url: trimmedURL,
          app_type: trimmedAppType,
          status,
          tag_ids: selectedTagIds,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      node_id: nodeId,
      ...(ipAllocationId ? { ip_allocation_id: ipAllocationId } : {}),
      ...(parsedPort !== undefined ? { port: parsedPort } : {}),
      protocol,
      ...(trimmedURL ? { url: trimmedURL } : {}),
      ...(trimmedAppType ? { app_type: trimmedAppType } : {}),
      status,
      tag_ids: selectedTagIds,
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
      title={isEdit ? `Edit ${service?.name ?? "Service"}` : "New Service"}
      description={
        isEdit
          ? "Update hosting Node, IP allocation, port, protocol, URL, tags, or Markdown documentation."
          : "Catalog an application or network service running on a homelab Node."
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

        <div className="space-y-1.5">
          <label htmlFor={nameId} className="block text-[12px] font-medium text-ink-muted">
            Service name
          </label>
          <Input
            id={nameId}
            type="text"
            placeholder="e.g. Proxmox VE UI, Grafana, Jellyfin"
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
          />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={nodeFieldId} className="block text-[12px] font-medium text-ink-muted">
              Hosting node
            </label>
            <Select
              id={nodeFieldId}
              value={nodeId}
              onChange={(e) => handleNodeChange(e.target.value)}
              className="w-full"
              required
            >
              <option value="">Select node...</option>
              {nodeOptions.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  {"  ".repeat(opt.depth)}
                  {opt.name}
                </option>
              ))}
            </Select>
          </div>

          <div className="space-y-1.5">
            <label htmlFor={ipFieldId} className="block text-[12px] font-medium text-ink-muted">
              IP allocation
            </label>
            <Select
              id={ipFieldId}
              value={ipAllocationId}
              onChange={(e) => setIpAllocationId(e.target.value)}
              className="w-full font-mono text-[12px]"
            >
              <option value="">None (node default)</option>
              {eligibleAllocations.map((alloc) => (
                <option key={alloc.id} value={alloc.id}>
                  {alloc.address} ({alloc.subnet_name}
                  {alloc.node_id ? "" : " · Unassigned"})
                </option>
              ))}
            </Select>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div className="space-y-1.5">
            <label htmlFor={portId} className="block text-[12px] font-medium text-ink-muted">
              Port
            </label>
            <Input
              id={portId}
              type="text"
              inputMode="numeric"
              placeholder="e.g. 8006"
              value={portInput}
              onChange={(e) => setPortInput(e.target.value)}
              className="font-mono tabular-nums"
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={protocolId} className="block text-[12px] font-medium text-ink-muted">
              Protocol
            </label>
            <Select
              id={protocolId}
              value={protocol}
              onChange={(e) => setProtocol(e.target.value as ServiceProtocolValue)}
              className="w-full"
            >
              {SERVICE_PROTOCOL_OPTIONS.map((opt) => (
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
              onChange={(e) => setStatus(e.target.value as ServiceStatusValue)}
              className="w-full"
            >
              {SERVICE_STATUS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor={urlId} className="block text-[12px] font-medium text-ink-muted">
            URL / path
          </label>
          <Input
            id={urlId}
            type="text"
            placeholder="https://app.homelab.local or /admin"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            className="font-mono text-[12px]"
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor={appTypeId} className="block text-[12px] font-medium text-ink-muted">
            Application type / signature
          </label>
          <Input
            id={appTypeId}
            type="text"
            placeholder="e.g. proxmox, grafana, technitium, jellyfin"
            value={appType}
            onChange={(e) => setAppType(e.target.value)}
            className="font-mono text-[12px]"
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
            placeholder="Credentials location, compose stack path, backup schedule..."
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
            {pending ? "Saving..." : isEdit ? "Save Changes" : "Create Service"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
