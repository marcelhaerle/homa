import type { InventoryNodeTreeItem } from "@/lib/api/client";

export type NodeTypeValue = "bare_metal" | "vm" | "lxc" | "network_device" | "appliance" | "other";
export type NodeStatusValue = "active" | "planned" | "maintenance" | "offline" | "decommissioned";

export const NODE_TYPE_OPTIONS: { value: NodeTypeValue; label: string }[] = [
  { value: "bare_metal", label: "Bare Metal" },
  { value: "vm", label: "VM" },
  { value: "lxc", label: "LXC" },
  { value: "network_device", label: "Network Device" },
  { value: "appliance", label: "Appliance" },
  { value: "other", label: "Other" },
];

export const NODE_STATUS_OPTIONS: {
  value: NodeStatusValue;
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
}[] = [
  { value: "active", label: "Active", tone: "ok" },
  { value: "planned", label: "Planned", tone: "warn" },
  { value: "maintenance", label: "Maintenance", tone: "warn" },
  { value: "offline", label: "Offline", tone: "err" },
  { value: "decommissioned", label: "Decommissioned", tone: "neutral" },
];

export const TAG_COLOR_PRESETS = [
  "#4c8fd6",
  "#3ea875",
  "#d49a3a",
  "#d45d5d",
  "#8b7ec8",
  "#3e9fa8",
  "#c4749c",
  "#7c8799",
] as const;

const nodeTypeLabelMap = new Map<string, string>(
  NODE_TYPE_OPTIONS.map((opt) => [opt.value, opt.label]),
);

const nodeStatusMap = new Map(NODE_STATUS_OPTIONS.map((opt) => [opt.value, opt]));

export function formatNodeType(value: string): string {
  return nodeTypeLabelMap.get(value) ?? value;
}

export function resolveNodeStatus(value: string): {
  label: string;
  tone: "ok" | "warn" | "err" | "neutral";
} {
  const found = nodeStatusMap.get(value as NodeStatusValue);
  if (found) {
    return { label: found.label, tone: found.tone };
  }
  return { label: value, tone: "neutral" };
}

export function formatUTCTimestamp(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return `${date.toISOString().replace("T", " ").slice(0, 16)} UTC`;
}

export interface FlattenedNodeOption {
  id: string;
  name: string;
  depth: number;
}

export function flattenNodeTree(
  roots: InventoryNodeTreeItem[],
  excludeSubtreeOfId?: string,
): FlattenedNodeOption[] {
  const out: FlattenedNodeOption[] = [];
  const walk = (items: InventoryNodeTreeItem[], depth: number) => {
    for (const item of items) {
      if (excludeSubtreeOfId && item.id === excludeSubtreeOfId) {
        continue;
      }
      out.push({ id: item.id, name: item.name, depth });
      if (item.children && item.children.length > 0) {
        walk(item.children, depth + 1);
      }
    }
  };
  walk(roots, 0);
  return out;
}
