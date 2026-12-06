import {
  AppWindow,
  ArrowLeftRight,
  FileText,
  Globe,
  Hash,
  HeartPulse,
  ListTree,
  Network,
  Server,
  Workflow,
} from "lucide-react";

interface MentionIconProps {
  type: string;
  size?: number;
  className?: string;
}

export function MentionIcon({ type, size = 12, className = "shrink-0" }: MentionIconProps) {
  switch (type) {
    case "node":
      return <Server size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "subnet":
      return <Network size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "ip":
      return <Hash size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "service":
      return <AppWindow size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "dns_zone":
      return <Globe size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "dns_record":
      return <ListTree size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "proxy_route":
      return (
        <ArrowLeftRight size={size} strokeWidth={1.5} className={className} aria-hidden="true" />
      );
    case "automation_target":
      return <Workflow size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    case "check":
      return <HeartPulse size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
    default:
      return <FileText size={size} strokeWidth={1.5} className={className} aria-hidden="true" />;
  }
}
