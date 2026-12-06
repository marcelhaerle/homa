import { StatusIndicator } from "@/components/ui/status-indicator";
import { globalSearch } from "@/lib/api/client";
import { formatCheckType, resolveCheckHealth } from "@/lib/checks";
import { formatNodeType, resolveNodeStatus } from "@/lib/inventory";
import { resolveAllocationStatus } from "@/lib/ipam";
import { formatTLSMode } from "@/lib/proxy-routes";
import { formatServiceEndpoint, formatServiceProtocol, resolveServiceStatus } from "@/lib/services";
import { cn } from "@/lib/utils";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import {
  AppWindow,
  ArrowLeftRight,
  BookOpen,
  CornerDownLeft,
  Globe,
  Hash,
  HeartPulse,
  ListTree,
  Network,
  Search,
  Server,
  Tag,
  X,
} from "lucide-react";
import { type KeyboardEvent, useEffect, useId, useMemo, useRef, useState } from "react";

interface GlobalSearchPaletteProps {
  open: boolean;
  onClose: () => void;
}

interface PaletteItem {
  key: string;
  group:
    | "Nodes"
    | "Services"
    | "DNS Zones"
    | "DNS Records"
    | "Proxy Routes"
    | "Checks"
    | "Subnets"
    | "IP Allocations"
    | "Tags"
    | "Pages";
  title: string;
  subtitle?: string;
  monoBadge?: string;
  statusTone?: "ok" | "warn" | "err" | "neutral";
  statusLabel?: string;
  tagColor?: string;
  onSelect: () => void;
}

export function GlobalSearchPalette({ open, onClose }: GlobalSearchPaletteProps) {
  const navigate = useNavigate();
  const inputRef = useRef<HTMLInputElement>(null);
  const titleId = useId();

  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  const trimmedQuery = query.trim();

  useEffect(() => {
    if (!open) {
      return;
    }
    setQuery("");
    setActiveIndex(0);
    const frame = window.requestAnimationFrame(() => {
      inputRef.current?.focus();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [open]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handleGlobalKey = (event: globalThis.KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", handleGlobalKey);
    return () => window.removeEventListener("keydown", handleGlobalKey);
  }, [onClose, open]);

  const searchQuery = useQuery({
    queryKey: ["inventory", "search", trimmedQuery],
    queryFn: () => globalSearch(trimmedQuery, 5),
    enabled: open && trimmedQuery.length > 0,
    retry: false,
  });

  const { flatItems, groups } = useMemo(() => {
    const data = searchQuery.data;
    if (!data || trimmedQuery.length === 0) {
      return {
        flatItems: [] as PaletteItem[],
        groups: [] as { name: PaletteItem["group"]; items: PaletteItem[] }[],
      };
    }

    const go = (fn: () => Promise<void> | void) => {
      onClose();
      void fn();
    };

    const nodeItems: PaletteItem[] = (data.nodes ?? []).map((node) => {
      const resolved = resolveNodeStatus(node.status);
      return {
        key: `node:${node.id}`,
        group: "Nodes",
        title: node.name,
        subtitle: node.parent_name
          ? `${formatNodeType(node.node_type)} · parent: ${node.parent_name}`
          : formatNodeType(node.node_type),
        statusTone: resolved.tone,
        statusLabel: resolved.label,
        onSelect: () => go(() => navigate({ to: "/nodes/$nodeId", params: { nodeId: node.id } })),
      };
    });

    const serviceItems: PaletteItem[] = (data.services ?? []).map((svc) => {
      const resolved = resolveServiceStatus(svc.status);
      const endpoint = formatServiceEndpoint(svc.ip_address, svc.port);
      const subtitleParts = [svc.node_name, svc.app_type, svc.url].filter(Boolean);
      return {
        key: `service:${svc.id}`,
        group: "Services",
        title: svc.name,
        subtitle: subtitleParts.join(" · "),
        monoBadge: endpoint
          ? `${formatServiceProtocol(svc.protocol)} ${endpoint}`
          : formatServiceProtocol(svc.protocol),
        statusTone: resolved.tone,
        statusLabel: resolved.label,
        onSelect: () =>
          go(() => navigate({ to: "/services/$serviceId", params: { serviceId: svc.id } })),
      };
    });

    const subnetItems: PaletteItem[] = (data.subnets ?? []).map((sub) => ({
      key: `subnet:${sub.id}`,
      group: "Subnets",
      title: sub.name,
      subtitle:
        sub.vlan_id !== undefined
          ? `VLAN ${sub.vlan_id}${sub.description ? ` · ${sub.description}` : ""}`
          : sub.description || `IPv${sub.ip_version}`,
      monoBadge: sub.cidr,
      onSelect: () =>
        go(() => navigate({ to: "/networks/$subnetId", params: { subnetId: sub.id } })),
    }));

    const ipItems: PaletteItem[] = (data.ip_allocations ?? []).map((alloc) => {
      const resolved = resolveAllocationStatus(alloc.status);
      const parts = [alloc.subnet_name, alloc.node_name].filter(Boolean);
      return {
        key: `ip:${alloc.id}`,
        group: "IP Allocations",
        title: alloc.address,
        subtitle: parts.join(" · "),
        monoBadge: alloc.mac_address || undefined,
        statusTone: resolved.tone,
        statusLabel: resolved.label,
        onSelect: () =>
          go(() =>
            navigate({
              to: "/networks/$subnetId",
              params: { subnetId: alloc.subnet_id },
              search: { search: alloc.address },
            }),
          ),
      };
    });

    const dnsZoneItems: PaletteItem[] = (data.dns_zones ?? []).map((zone) => ({
      key: `dns-zone:${zone.id}`,
      group: "DNS Zones",
      title: zone.name,
      subtitle: zone.target_id
        ? `${zone.record_count} records · target: ${zone.target_id}`
        : `${zone.record_count} records`,
      monoBadge: `TTL ${zone.default_ttl}s`,
      statusTone: zone.impacted_record_count > 0 ? "warn" : undefined,
      statusLabel:
        zone.impacted_record_count > 0 ? `${zone.impacted_record_count} IP changed` : undefined,
      onSelect: () => go(() => navigate({ to: "/dns/$zoneId", params: { zoneId: zone.id } })),
    }));

    const dnsRecordItems: PaletteItem[] = (data.dns_records ?? []).map((rec) => ({
      key: `dns-record:${rec.id}`,
      group: "DNS Records",
      title: rec.fqdn,
      subtitle: `${rec.zone_name}${rec.managed ? " · Managed" : " · Unmanaged"}`,
      monoBadge: `${rec.record_type} ${rec.resolved_value || "unresolved"}`,
      statusTone: rec.ip_changed ? "warn" : undefined,
      statusLabel: rec.ip_changed ? "IP Changed" : undefined,
      onSelect: () =>
        go(() =>
          navigate({
            to: "/dns/$zoneId",
            params: { zoneId: rec.zone_id },
            search: { search: rec.name },
          }),
        ),
    }));

    const proxyRouteItems: PaletteItem[] = (data.proxy_routes ?? []).map((route) => ({
      key: `proxy-route:${route.id}`,
      group: "Proxy Routes",
      title: route.hostname,
      subtitle: [
        route.service_name || undefined,
        route.target_id ? `target: ${route.target_id}` : undefined,
      ]
        .filter(Boolean)
        .join(" · "),
      monoBadge: `${formatTLSMode(route.tls_mode)} · ${route.resolved_upstream}`,
      statusTone: route.enabled ? "ok" : "neutral",
      statusLabel: route.enabled ? "Enabled" : "Disabled",
      onSelect: () =>
        go(() =>
          navigate({
            to: "/proxy-routes",
            search: { search: route.hostname },
          }),
        ),
    }));

    const tagItems: PaletteItem[] = (data.tags ?? []).map((tag) => {
      const usageParts: string[] = [];
      if (tag.node_count > 0) {
        usageParts.push(`${tag.node_count} ${tag.node_count === 1 ? "node" : "nodes"}`);
      }
      if (tag.service_count > 0) {
        usageParts.push(`${tag.service_count} ${tag.service_count === 1 ? "service" : "services"}`);
      }
      if (tag.subnet_count > 0) {
        usageParts.push(`${tag.subnet_count} ${tag.subnet_count === 1 ? "subnet" : "subnets"}`);
      }
      if ((tag.dns_zone_count ?? 0) > 0) {
        usageParts.push(
          `${tag.dns_zone_count} ${tag.dns_zone_count === 1 ? "DNS zone" : "DNS zones"}`,
        );
      }
      if ((tag.proxy_route_count ?? 0) > 0) {
        usageParts.push(
          `${tag.proxy_route_count} ${tag.proxy_route_count === 1 ? "proxy route" : "proxy routes"}`,
        );
      }
      const targetRoute: "/nodes" | "/services" | "/networks" | "/dns" | "/proxy-routes" =
        tag.node_count > 0
          ? "/nodes"
          : tag.service_count > 0
            ? "/services"
            : (tag.dns_zone_count ?? 0) > 0
              ? "/dns"
              : (tag.proxy_route_count ?? 0) > 0
                ? "/proxy-routes"
                : tag.subnet_count > 0
                  ? "/networks"
                  : "/nodes";

      return {
        key: `tag:${tag.id}`,
        group: "Tags",
        title: tag.name,
        subtitle:
          usageParts.length > 0 ? `#${tag.slug} · ${usageParts.join(", ")}` : `#${tag.slug}`,
        tagColor: tag.color,
        onSelect: () =>
          go(() =>
            navigate({
              to: targetRoute,
              search: { tag_id: tag.id },
            }),
          ),
      };
    });

    const checkItems: PaletteItem[] = (data.checks ?? []).map((chk) => {
      const resolved = resolveCheckHealth(chk.health);
      return {
        key: `check:${chk.id}`,
        group: "Checks",
        title: chk.name,
        subtitle: chk.target,
        monoBadge: formatCheckType(chk.type),
        statusTone: resolved.tone,
        statusLabel: resolved.label,
        onSelect: () => go(() => navigate({ to: "/checks/$checkId", params: { checkId: chk.id } })),
      };
    });

    const pageItems: PaletteItem[] = (data.pages ?? []).map((page) => ({
      key: `page:${page.id}`,
      group: "Pages",
      title: page.title,
      subtitle: `/${page.path}`,
      onSelect: () => go(() => navigate({ to: `/wiki/${page.path}` })),
    }));

    const allGroups: { name: PaletteItem["group"]; items: PaletteItem[] }[] = [
      { name: "Nodes" as const, items: nodeItems },
      { name: "Services" as const, items: serviceItems },
      { name: "Checks" as const, items: checkItems },
      { name: "DNS Zones" as const, items: dnsZoneItems },
      { name: "DNS Records" as const, items: dnsRecordItems },
      { name: "Proxy Routes" as const, items: proxyRouteItems },
      { name: "Subnets" as const, items: subnetItems },
      { name: "IP Allocations" as const, items: ipItems },
      { name: "Tags" as const, items: tagItems },
      { name: "Pages" as const, items: pageItems },
    ].filter((g) => g.items.length > 0);

    return {
      groups: allGroups,
      flatItems: allGroups.flatMap((g) => g.items),
    };
  }, [navigate, onClose, searchQuery.data, trimmedQuery.length]);

  const safeActiveIndex = flatItems.length === 0 ? 0 : Math.min(activeIndex, flatItems.length - 1);

  const handleInputKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (flatItems.length === 0) {
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActiveIndex((safeActiveIndex + 1) % flatItems.length);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setActiveIndex((safeActiveIndex - 1 + flatItems.length) % flatItems.length);
    } else if (event.key === "Enter") {
      event.preventDefault();
      flatItems[safeActiveIndex]?.onSelect();
    }
  };

  if (!open) {
    return null;
  }

  const renderGroupIcon = (group: PaletteItem["group"]) => {
    switch (group) {
      case "Nodes":
        return <Server size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Services":
        return <AppWindow size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Checks":
        return <HeartPulse size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "DNS Zones":
        return <Globe size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "DNS Records":
        return <ListTree size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Proxy Routes":
        return <ArrowLeftRight size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Subnets":
        return <Network size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "IP Allocations":
        return <Hash size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Tags":
        return <Tag size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
      case "Pages":
        return <BookOpen size={16} strokeWidth={1.5} className="shrink-0 text-ink-subtle" />;
    }
  };

  let runningIndex = -1;

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center p-4 pt-[10vh]">
      <button
        type="button"
        aria-label="Close search backdrop"
        onClick={onClose}
        className="fixed inset-0 bg-black/65"
      />
      <dialog
        open
        aria-modal="true"
        aria-labelledby={titleId}
        className="relative z-10 m-0 flex max-h-[75vh] w-full max-w-2xl flex-col border border-hairline bg-elevated text-ink"
      >
        <h2 id={titleId} className="sr-only">
          Global Search
        </h2>

        <div className="flex items-center gap-3 border-b border-hairline px-4 py-3">
          <Search
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
            className="shrink-0 text-ink-subtle"
          />
          <input
            ref={inputRef}
            type="search"
            aria-label="Search inventory"
            placeholder="Search nodes, services, subnets, IPs, wiki pages, tags..."
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveIndex(0);
            }}
            onKeyDown={handleInputKeyDown}
            className="w-full bg-transparent text-[14px] text-ink placeholder:text-ink-subtle focus:outline-none"
          />
          {query && (
            <button
              type="button"
              onClick={() => {
                setQuery("");
                setActiveIndex(0);
                inputRef.current?.focus();
              }}
              aria-label="Clear search query"
              className="cursor-pointer p-1 text-ink-subtle transition-colors duration-150 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              <X size={16} strokeWidth={1.5} />
            </button>
          )}
          <kbd className="hidden bg-surface px-1.5 py-0.5 font-mono text-[11px] text-ink-subtle sm:inline-block">
            ESC
          </kbd>
        </div>

        <div aria-label="Search results" className="flex-1 overflow-y-auto">
          {trimmedQuery.length === 0 && (
            <div className="px-4 py-8 text-center text-[13px] text-ink-muted">
              Type a hostname, service name, port, URL, CIDR, IP address, MAC, or tag to jump
              directly to an entity.
            </div>
          )}

          {trimmedQuery.length > 0 && searchQuery.isLoading && (
            <div aria-label="Searching inventory" className="space-y-2 p-4">
              <div className="h-9 w-full animate-pulse bg-surface" />
              <div className="h-9 w-full animate-pulse bg-surface" />
              <div className="h-9 w-full animate-pulse bg-surface" />
            </div>
          )}

          {trimmedQuery.length > 0 && searchQuery.isError && (
            <div
              role="alert"
              className="m-4 border-l-2 border-status-err bg-surface px-3.5 py-2.5 text-[13px] text-ink"
            >
              {searchQuery.error instanceof Error ? searchQuery.error.message : "Search failed."}
            </div>
          )}

          {trimmedQuery.length > 0 &&
            !searchQuery.isLoading &&
            !searchQuery.isError &&
            flatItems.length === 0 && (
              <div className="px-4 py-8 text-center text-[13px] text-ink-muted">
                No inventory matches found for{" "}
                <span className="font-mono text-ink">{trimmedQuery}</span>.
              </div>
            )}

          {groups.map((group) => (
            <div key={group.name} className="border-b border-hairline last:border-b-0">
              <div className="flex items-center justify-between bg-surface px-4 py-1.5 text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                <span>{group.name}</span>
                <span className="font-mono tabular-nums">{group.items.length}</span>
              </div>
              <ul>
                {group.items.map((item) => {
                  runningIndex += 1;
                  const itemIndex = runningIndex;
                  const isActive = itemIndex === safeActiveIndex;
                  return (
                    <li key={item.key}>
                      <button
                        type="button"
                        aria-current={isActive ? "true" : undefined}
                        onMouseEnter={() => setActiveIndex(itemIndex)}
                        onClick={item.onSelect}
                        className={cn(
                          "flex w-full cursor-pointer items-center justify-between gap-4 border-l-2 px-4 py-2.5 text-left transition-colors duration-100 focus:outline-none",
                          isActive
                            ? "border-accent bg-surface text-ink"
                            : "border-transparent bg-elevated text-ink hover:bg-surface",
                        )}
                      >
                        <div className="flex min-w-0 items-center gap-3">
                          {item.tagColor ? (
                            <span
                              aria-hidden="true"
                              className="inline-block h-2.5 w-2.5 shrink-0"
                              style={{ backgroundColor: item.tagColor }}
                            />
                          ) : (
                            renderGroupIcon(item.group)
                          )}
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span
                                className={cn(
                                  "truncate text-[13px] font-medium text-ink",
                                  item.group === "IP Allocations" && "font-mono tabular-nums",
                                )}
                              >
                                {item.title}
                              </span>
                              {item.monoBadge && (
                                <span className="shrink-0 bg-canvas px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-ink-muted">
                                  {item.monoBadge}
                                </span>
                              )}
                            </div>
                            {item.subtitle && (
                              <div className="truncate text-[12px] text-ink-muted">
                                {item.subtitle}
                              </div>
                            )}
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-3">
                          {item.statusTone && item.statusLabel && (
                            <StatusIndicator
                              tone={item.statusTone}
                              label={item.statusLabel}
                              className="text-[12px]"
                            />
                          )}
                          {isActive && (
                            <CornerDownLeft size={16} strokeWidth={1.5} className="text-accent" />
                          )}
                        </div>
                      </button>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </div>

        <div className="flex items-center justify-between border-t border-hairline bg-surface px-4 py-2 text-[11px] text-ink-subtle">
          <div className="flex items-center gap-3 font-mono">
            <span>↑↓ Navigate</span>
            <span>↵ Open</span>
            <span>ESC Close</span>
          </div>
          {searchQuery.data && trimmedQuery.length > 0 && (
            <span className="font-mono tabular-nums">{searchQuery.data.total} results</span>
          )}
        </div>
      </dialog>
    </div>
  );
}
