import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InboxItem,
  type InventoryNode,
  type InventoryService,
  type InventorySubnet,
  mergeDiscoveryInboxItem,
} from "@/lib/api/client";
import { SERVICE_PROTOCOL_OPTIONS } from "@/lib/services";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useRef, useState } from "react";

interface InboxMergeDrawerProps {
  item: InboxItem | null;
  nodes: InventoryNode[];
  services: InventoryService[];
  subnets: InventorySubnet[];
  onClose: () => void;
}

export function InboxMergeDrawer({
  item,
  nodes,
  services,
  subnets,
  onClose,
}: InboxMergeDrawerProps) {
  const queryClient = useQueryClient();
  const targetTypeId = useId();
  const targetNodeIdField = useId();
  const targetServiceIdField = useId();
  const subnetIdField = useId();
  const svcNameId = useId();
  const svcProtoId = useId();
  const noteId = useId();

  const [targetType, setTargetType] = useState<"node" | "service">("node");
  const [targetNodeId, setTargetNodeId] = useState("");
  const [attachIP, setAttachIP] = useState(true);
  const [subnetId, setSubnetId] = useState("");
  const [createService, setCreateService] = useState(false);
  const [serviceName, setServiceName] = useState("");
  const [protocol, setProtocol] = useState("http");

  const [targetServiceId, setTargetServiceId] = useState("");
  const [updatePort, setUpdatePort] = useState(true);
  const [updateURL, setUpdateURL] = useState(true);
  const [updateAppType, setUpdateAppType] = useState(true);
  const [resolutionNote, setResolutionNote] = useState("");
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
    setTargetType(isServiceItem && services.length > 0 ? "service" : "node");
    setTargetNodeId(item.matched_node_id ?? nodes[0]?.id ?? "");
    setAttachIP(!isServiceItem);
    setSubnetId(item.subnet_id ?? subnets[0]?.id ?? "");
    setCreateService(isServiceItem || Boolean(item.port));
    setServiceName(
      item.app_name || item.app_type || (item.port ? `service-${item.port}` : item.ip_address),
    );
    setProtocol(item.protocol || "http");

    setTargetServiceId(services[0]?.id ?? "");
    setUpdatePort(Boolean(item.port));
    setUpdateURL(Boolean(item.url));
    setUpdateAppType(Boolean(item.app_type));
    setResolutionNote("");
  }, [item, nodes, services, subnets]);

  const mergeMutation = useMutation({
    mutationFn: async () => {
      if (!item) {
        throw new Error("No inbox item selected.");
      }
      if (targetType === "node") {
        if (!targetNodeId) {
          throw new Error("Select an existing Node to merge into.");
        }
        return mergeDiscoveryInboxItem(item.id, {
          target_type: "node",
          target_node_id: targetNodeId,
          attach_ip: attachIP,
          subnet_id: attachIP ? subnetId : undefined,
          create_service: createService,
          service_name: createService ? serviceName.trim() : undefined,
          protocol: createService ? protocol : undefined,
          resolution_note: resolutionNote.trim() || undefined,
        });
      }
      if (!targetServiceId) {
        throw new Error("Select an existing Service to merge into.");
      }
      return mergeDiscoveryInboxItem(item.id, {
        target_type: "service",
        target_service_id: targetServiceId,
        update_port: updatePort,
        update_url: updateURL,
        update_app_type: updateAppType,
        resolution_note: resolutionNote.trim() || undefined,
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
      setFormError(err instanceof Error ? err.message : "Failed to merge finding.");
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    mergeMutation.mutate();
  };

  return (
    <Drawer
      open={Boolean(item)}
      size="md"
      title="Merge into Existing Asset"
      description={
        item
          ? `Attach ${item.ip_address}${item.port ? `:${item.port}` : ""} to an existing inventory Node or Service.`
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

        <div className="space-y-1.5">
          <label htmlFor={targetTypeId} className="block text-[12px] font-medium text-ink">
            Merge Target Type
          </label>
          <Select
            id={targetTypeId}
            value={targetType}
            onChange={(e) => setTargetType(e.target.value as "node" | "service")}
          >
            <option value="node">Existing Node (attach IP/MAC or add Service)</option>
            <option value="service">Existing Service (link port, URL, or app fingerprint)</option>
          </Select>
        </div>

        {targetType === "node" ? (
          <div className="space-y-4 bg-surface p-4">
            <div className="space-y-1.5">
              <label htmlFor={targetNodeIdField} className="block text-[12px] font-medium text-ink">
                Target Node
              </label>
              <Select
                id={targetNodeIdField}
                value={targetNodeId}
                onChange={(e) => setTargetNodeId(e.target.value)}
              >
                <option value="">Select existing node...</option>
                {nodes.map((node) => (
                  <option key={node.id} value={node.id}>
                    {node.name}
                  </option>
                ))}
              </Select>
            </div>

            <label
              htmlFor="merge-attach-ip"
              className="flex cursor-pointer items-center gap-2.5 text-[13px] text-ink"
            >
              <Checkbox
                id="merge-attach-ip"
                checked={attachIP}
                onChange={(e) => setAttachIP(e.target.checked)}
              />
              <span>
                Attach IP <span className="font-mono text-[12px]">{item?.ip_address}</span>
                {item?.mac_address ? (
                  <span className="font-mono text-[12px] text-ink-muted">
                    {" "}
                    ({item.mac_address})
                  </span>
                ) : null}{" "}
                to this Node
              </span>
            </label>

            {attachIP && (
              <div className="space-y-1">
                <label htmlFor={subnetIdField} className="block text-[12px] font-medium text-ink">
                  Subnet (for new IP allocation)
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
            )}

            <label
              htmlFor="merge-create-service"
              className="flex cursor-pointer items-center gap-2.5 text-[13px] text-ink"
            >
              <Checkbox
                id="merge-create-service"
                checked={createService}
                onChange={(e) => setCreateService(e.target.checked)}
              />
              <span>
                Add discovered service
                {item?.port ? (
                  <>
                    {" "}
                    (<span className="font-mono text-[12px]">port {item.port}</span>)
                  </>
                ) : null}{" "}
                to this Node
              </span>
            </label>

            {createService && (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <label htmlFor={svcNameId} className="block text-[12px] font-medium text-ink">
                    Service Name
                  </label>
                  <Input
                    id={svcNameId}
                    value={serviceName}
                    onChange={(e) => setServiceName(e.target.value)}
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
              </div>
            )}
          </div>
        ) : (
          <div className="space-y-4 bg-surface p-4">
            <div className="space-y-1.5">
              <label
                htmlFor={targetServiceIdField}
                className="block text-[12px] font-medium text-ink"
              >
                Target Service
              </label>
              <Select
                id={targetServiceIdField}
                value={targetServiceId}
                onChange={(e) => setTargetServiceId(e.target.value)}
              >
                <option value="">Select existing service...</option>
                {services.map((svc) => (
                  <option key={svc.id} value={svc.id}>
                    {svc.name} ({svc.node_name}
                    {svc.port ? ` :${svc.port}` : ""})
                  </option>
                ))}
              </Select>
            </div>

            <div className="space-y-2">
              <label
                htmlFor="merge-update-port"
                className="flex cursor-pointer items-center gap-2.5 text-[13px] text-ink"
              >
                <Checkbox
                  id="merge-update-port"
                  checked={updatePort}
                  onChange={(e) => setUpdatePort(e.target.checked)}
                />
                <span>
                  Update port &amp; protocol
                  {item?.port ? (
                    <>
                      {" "}
                      (
                      <span className="font-mono text-[12px]">
                        {item.port}/{item.protocol || "tcp"}
                      </span>
                      )
                    </>
                  ) : null}
                </span>
              </label>
              <label
                htmlFor="merge-update-url"
                className="flex cursor-pointer items-center gap-2.5 text-[13px] text-ink"
              >
                <Checkbox
                  id="merge-update-url"
                  checked={updateURL}
                  onChange={(e) => setUpdateURL(e.target.checked)}
                />
                <span>Update URL{item?.url ? ` (${item.url})` : ""}</span>
              </label>
              <label
                htmlFor="merge-update-app"
                className="flex cursor-pointer items-center gap-2.5 text-[13px] text-ink"
              >
                <Checkbox
                  id="merge-update-app"
                  checked={updateAppType}
                  onChange={(e) => setUpdateAppType(e.target.checked)}
                />
                <span>Update app fingerprint{item?.app_type ? ` (${item.app_type})` : ""}</span>
              </label>
            </div>
          </div>
        )}

        <div className="space-y-1.5">
          <label htmlFor={noteId} className="block text-[12px] font-medium text-ink">
            Resolution Note (optional)
          </label>
          <Input
            id={noteId}
            value={resolutionNote}
            onChange={(e) => setResolutionNote(e.target.value)}
            placeholder="e.g. Secondary VLAN NIC on main Proxmox node"
          />
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-hairline pt-4">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={mergeMutation.isPending}>
            {mergeMutation.isPending ? "Merging..." : "Merge Finding"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
