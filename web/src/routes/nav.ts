import {
  Activity,
  AppWindow,
  ArrowLeftRight,
  BookText,
  Globe,
  HeartPulse,
  Inbox,
  LayoutDashboard,
  Network,
  Radar,
  Server,
  Settings,
  Workflow,
} from "lucide-react";
import type { ComponentType } from "react";

export interface NavItem {
  label: string;
  to: string;
  description: string;
  icon: ComponentType<{ className?: string; size?: number; strokeWidth?: number }>;
}

export interface NavGroup {
  heading: string;
  items: NavItem[];
}

export const navGroups: NavGroup[] = [
  {
    heading: "Overview",
    items: [
      {
        label: "Dashboard",
        to: "/",
        description: "Control plane status and operational summary.",
        icon: LayoutDashboard,
      },
    ],
  },
  {
    heading: "Inventory",
    items: [
      {
        label: "Nodes",
        to: "/nodes",
        description: "Hierarchical bare-metal hosts, VMs, LXCs, and network devices.",
        icon: Server,
      },
      {
        label: "Networks & IPAM",
        to: "/networks",
        description: "VLANs, CIDR subnets, and IPv4/IPv6 allocations.",
        icon: Network,
      },
      {
        label: "Services",
        to: "/services",
        description: "Applications and endpoints running across homelab nodes.",
        icon: AppWindow,
      },
      {
        label: "DNS",
        to: "/dns",
        description: "Managed DNS zones and records synchronized with Technitium DNS.",
        icon: Globe,
      },
      {
        label: "Proxy Routes",
        to: "/proxy-routes",
        description: "Reverse proxy hostnames and upstreams deployed to Caddy.",
        icon: ArrowLeftRight,
      },
    ],
  },
  {
    heading: "Monitoring",
    items: [
      {
        label: "Checks",
        to: "/checks",
        description: "Recurring HTTP(S) and TCP probes with Health and state history.",
        icon: HeartPulse,
      },
    ],
  },
  {
    heading: "Documentation",
    items: [
      {
        label: "Wiki",
        to: "/wiki",
        description: "Long-form homelab documentation organized as a page tree.",
        icon: BookText,
      },
    ],
  },
  {
    heading: "Discovery",
    items: [
      {
        label: "Scans",
        to: "/scans",
        description: "Scheduled and on-demand pure-Go network and service scans.",
        icon: Radar,
      },
      {
        label: "Discovery Inbox",
        to: "/inbox",
        description: "Review queue for newly discovered devices and applications.",
        icon: Inbox,
      },
    ],
  },
  {
    heading: "Automation",
    items: [
      {
        label: "Automation Targets",
        to: "/targets",
        description: "Technitium DNS and Caddy target instances with Plan & Apply.",
        icon: Workflow,
      },
      {
        label: "Job History",
        to: "/jobs",
        description: "Persistent audit log and live SSE console for scans and runs.",
        icon: Activity,
      },
    ],
  },
  {
    heading: "System",
    items: [
      {
        label: "Settings",
        to: "/settings",
        description: "Authentication, OIDC, API tokens, and outgoing webhooks.",
        icon: Settings,
      },
    ],
  },
];

export const allNavItems: NavItem[] = navGroups.flatMap((group) => group.items);
