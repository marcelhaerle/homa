import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InboxItem,
  type InventoryNode,
  type InventorySubnet,
  promoteDiscoveryInboxItem,
} from "@/lib/api/client";
import { NODE_TYPE_OPTIONS } from "@/lib/inventory";
import { ALLOCATION_TYPE_OPTIONS } from "@/lib/ipam";
import { SERVICE_PROTOCOL_OPTIONS } from "@/lib/services";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useRef, useState } from "react";

interface InboxPromoteDrawerProps {
  item: InboxItem | null;
  nodes: InventoryNode[];
  subnets: InventorySubnet[];
  onClose: () => void;
}

export function InboxPromoteDrawer({ item, nodes, subnets, onClose }: InboxPromoteDrawerProps) {
  const queryClient = useQueryClient();
  const nodeNameId = useId();
  const nodeTypeId = useId();
  const existingNodeIdField = useId();
  const subnetIdField = useId();
  const addressId = useId();
  const macId = useId();
  const allocTypeId = useId();
  const svcNameId = useId();
  const svcPortId = useId();
  const svcProtoId = useId();
  const svcUrlId = useId();
  const svcAppId = useId();

  const [createNode, setCreateNode] = useState(true);
  const [nodeName, setNodeName] = useState("");
  const [nodeType, setNodeType] = useState("vm");
  const [existingNodeId, setExistingNodeId] = useState("");

  const [createIP, setCreateIP] = useState(true);
  const [subnetId, setSubnetId] = useState("");
  const [address, setAddress] = useState("");
  const [macAddress, setMacAddress] = useState("");
  const [allocationType, setAllocationType] = useState("static");

  const [createService, setCreateService] = useState(false);
  const [serviceName, setServiceName] = useState("");
  const [port, setPort] = useState("");
  const [protocol, setProtocol] = useState("http");
  const [url, setUrl] = useState("");
  const [appType, setAppType] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const initializedIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!item) {
      initializedIdRef.current = null;
      return;
    }
    if (initializedIdRef.current === item.id) {
      return;
    }
    initializedIdRef.current = item.id;
    setFormError(null);

    const isServiceItem = item.item_type === "service";
    const hasMatchedNode = Boolean(item.matched_node_id);
    setCreateNode(!isServiceItem && !hasMatchedNode);
    setNodeName(item.hostname || item.ip_address);
    setNodeType(
      item.app_type === "home_assistant" || item.app_type === "unifi" ? "appliance" : "vm",
    );
    setExistingNodeId(item.matched_node_id ?? "");

    const resolvedSubnet = item.subnet_id ?? subnets[0]?.id ?? "";
    setCreateIP(!isServiceItem && Boolean(resolvedSubnet));
    setSubnetId(resolvedSubnet);
    setAddress(item.ip_address);
    setMacAddress(item.mac_address ?? "");
    setAllocationType("static");

    const hasPortOrApp = Boolean(item.port || item.app_name || item.app_type);
    setCreateService(isServiceItem || hasPortOrApp);
    setServiceName(
      item.app_name ||
        item.app_type ||
        (item.port ? `service-${item.port}` : item.hostname || item.ip_address),
    );
    setPort(item.port ? String(item.port) : "");
    setProtocol(item.protocol || (item.url?.startsWith("https://") ? "https" : "http"));
    setUrl(item.url ?? "");
    setAppType(item.app_type ?? "");
  }, [item, subnets]);

  const promoteMutation = useMutation({
    mutationFn: async () => {
      if (!item) {
        throw new Error("No inbox item selected.");
      }
      if (!createNode && !createIP && !createService) {
        throw new Error("Select at least one inventory asset to create.");
      }
      if (createIP && !subnetId) {
        throw new Error("Select a subnet for the new IP allocation.");
      }
      if (createService && !createNode && !existingNodeId) {
        throw new Error("Select an existing hosting node or enable Create Node.");
      }

      const parsedPort = port.trim() ? Number.parseInt(port.trim(), 10) : undefined;
      if (
        createService &&
        port.trim() !== "" &&
        (!Number.isFinite(parsedPort) || (parsedPort ?? 0) < 1 || (parsedPort ?? 0) > 65535)
      ) {
        throw new Error("Port must be between 1 and 65535.");
      }

      return promoteDiscoveryInboxItem(item.id, {
        create_node: createNode,
        node_name: createNode ? nodeName.trim() : undefined,
        node_type: createNode ? nodeType : undefined,
        existing_node_id: !createNode && existingNodeId ? existingNodeId : undefined,
        create_ip_allocation: createIP,
        subnet_id: createIP ? subnetId : undefined,
        address: createIP ? address.trim() : undefined,
        mac_address: createIP ? macAddress.trim() : undefined,
        allocation_type: createIP ? allocationType : undefined,
        existing_ip_allocation_id:
          !createNode &&
          !createIP &&
          item.matched_ip_allocation_id &&
          (!existingNodeId || existingNodeId === item.matched_node_id)
            ? item.matched_ip_allocation_id
            : undefined,
        create_service: createService,
        service_name: createService ? serviceName.trim() : undefined,
        port: createService ? parsedPort : undefined,
        protocol: createService ? protocol : undefined,
        url: createService ? url.trim() : undefined,
        app_type: createService ? appType.trim() : undefined,
      });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["discovery", "inbox"] });
      await queryClient.invalidateQueries({ queryKey: ["nodes"] });
      await queryClient.invalidateQueries({ queryKey: ["ipam"] });
      await queryClient.invalidateQueries({ queryKey: ["services"] });
      onClose();
    },
    onError: (err) => {
      setFormError(err instanceof Error ? err.message : "Failed to promote finding.");
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    promoteMutation.mutate();
  };

  return (
    <Drawer
      open={Boolean(item)}
      size="md"
      title="Promote Discovery Finding"
      description={
        item
          ? `Create inventory assets from ${item.ip_address}${item.hostname ? ` (${item.hostname})` : ""}.`
          : undefined
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-6">
        {formError && (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {formError}
          </div>
        )}

        <div className="space-y-3 bg-surface p-4">
          <label
            htmlFor="promote-create-node"
            className="flex cursor-pointer items-center gap-2.5 text-[13px] font-medium text-ink"
          >
            <Checkbox
              id="promote-create-node"
              checked={createNode}
              onChange={(e) => setCreateNode(e.target.checked)}
            />
            <span>Create new Node</span>
          </label>

          {createNode ? (
            <div className="grid grid-cols-1 gap-3 pt-1 sm:grid-cols-2">
              <div className="space-y-1">
                <label htmlFor={nodeNameId} className="block text-[12px] font-medium text-ink">
                  Node Name
                </label>
                <Input
                  id={nodeNameId}
                  value={nodeName}
                  onChange={(e) => setNodeName(e.target.value)}
                  required={createNode}
                />
              </div>
              <div className="space-y-1">
                <label htmlFor={nodeTypeId} className="block text-[12px] font-medium text-ink">
                  Node Type
                </label>
                <Select
                  id={nodeTypeId}
                  value={nodeType}
                  onChange={(e) => setNodeType(e.target.value)}
                >
                  {NODE_TYPE_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </Select>
              </div>
            </div>
          ) : (
            <div className="space-y-1 pt-1">
              <label
                htmlFor={existingNodeIdField}
                className="block text-[12px] font-medium text-ink"
              >
                Link to Existing Node
              </label>
              <Select
                id={existingNodeIdField}
                value={existingNodeId}
                onChange={(e) => setExistingNodeId(e.target.value)}
              >
                <option value="">None (unassigned IP)</option>
                {nodes.map((node) => (
                  <option key={node.id} value={node.id}>
                    {node.name}
                  </option>
                ))}
              </Select>
            </div>
          )}
        </div>

        <div className="space-y-3 bg-surface p-4">
          <label
            htmlFor="promote-create-ip"
            className="flex cursor-pointer items-center gap-2.5 text-[13px] font-medium text-ink"
          >
            <Checkbox
              id="promote-create-ip"
              checked={createIP}
              onChange={(e) => setCreateIP(e.target.checked)}
            />
            <span>Create IP Allocation</span>
          </label>

          {createIP && (
            <div className="space-y-3 pt-1">
              <div className="space-y-1">
                <label htmlFor={subnetIdField} className="block text-[12px] font-medium text-ink">
                  Subnet
                </label>
                <Select
                  id={subnetIdField}
                  value={subnetId}
                  onChange={(e) => setSubnetId(e.target.value)}
                >
                  <option value="">Select subnet...</option>
                  {subnets.map((sub) => (
                    <option key={sub.id} value={sub.id}>
                      {sub.name} ({sub.cidr})
                    </option>
                  ))}
                </Select>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div className="space-y-1">
                  <label htmlFor={addressId} className="block text-[12px] font-medium text-ink">
                    IP Address
                  </label>
                  <Input
                    id={addressId}
                    value={address}
                    onChange={(e) => setAddress(e.target.value)}
                    className="font-mono text-[12px]"
                  />
                </div>
                <div className="space-y-1">
                  <label htmlFor={macId} className="block text-[12px] font-medium text-ink">
                    MAC Address
                  </label>
                  <Input
                    id={macId}
                    value={macAddress}
                    onChange={(e) => setMacAddress(e.target.value)}
                    className="font-mono text-[12px]"
                  />
                </div>
                <div className="space-y-1">
                  <label htmlFor={allocTypeId} className="block text-[12px] font-medium text-ink">
                    Allocation Type
                  </label>
                  <Select
                    id={allocTypeId}
                    value={allocationType}
                    onChange={(e) => setAllocationType(e.target.value)}
                  >
                    {ALLOCATION_TYPE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </Select>
                </div>
              </div>
            </div>
          )}
        </div>

        <div className="space-y-3 bg-surface p-4">
          <label
            htmlFor="promote-create-service"
            className="flex cursor-pointer items-center gap-2.5 text-[13px] font-medium text-ink"
          >
            <Checkbox
              id="promote-create-service"
              checked={createService}
              onChange={(e) => setCreateService(e.target.checked)}
            />
            <span>Create Service</span>
          </label>

          {createService && (
            <div className="space-y-3 pt-1">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <label htmlFor={svcNameId} className="block text-[12px] font-medium text-ink">
                    Service Name
                  </label>
                  <Input
                    id={svcNameId}
                    value={serviceName}
                    onChange={(e) => setServiceName(e.target.value)}
                    required={createService}
                  />
                </div>
                <div className="space-y-1">
                  <label htmlFor={svcAppId} className="block text-[12px] font-medium text-ink">
                    App Fingerprint
                  </label>
                  <Input
                    id={svcAppId}
                    value={appType}
                    onChange={(e) => setAppType(e.target.value)}
                    placeholder="e.g. proxmox, grafana"
                    className="font-mono text-[12px]"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div className="space-y-1">
                  <label htmlFor={svcPortId} className="block text-[12px] font-medium text-ink">
                    Port
                  </label>
                  <Input
                    id={svcPortId}
                    type="number"
                    min={1}
                    max={65535}
                    value={port}
                    onChange={(e) => setPort(e.target.value)}
                    className="font-mono tabular-nums text-[12px]"
                  />
                </div>
                <div className="space-y-1">
                  <label htmlFor={svcProtoId} className="block text-[12px] font-medium text-ink">
                    Protocol
                  </label>
                  <Select
                    id={svcProtoId}
                    value={protocol}
                    onChange={(e) => setProtocol(e.target.value)}
                  >
                    {SERVICE_PROTOCOL_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </Select>
                </div>
                <div className="space-y-1">
                  <label htmlFor={svcUrlId} className="block text-[12px] font-medium text-ink">
                    URL
                  </label>
                  <Input
                    id={svcUrlId}
                    value={url}
                    onChange={(e) => setUrl(e.target.value)}
                    placeholder="https://10.0.10.5:8006"
                    className="font-mono text-[12px]"
                  />
                </div>
              </div>
            </div>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-hairline pt-4">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={promoteMutation.isPending}>
            {promoteMutation.isPending ? "Promoting..." : "Promote to Inventory"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
