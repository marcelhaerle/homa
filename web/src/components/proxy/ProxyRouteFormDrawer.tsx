import { EntityChecksPauseSection } from "@/components/checks/EntityChecksPauseSection";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { EntityWikiSection } from "@/components/wiki/EntityWikiSection";
import {
  type InventoryProxyRoute,
  type InventoryTag,
  createProxyRoute,
  listServices,
  updateProxyRoute,
} from "@/lib/api/client";
import { PROXY_TLS_MODE_OPTIONS, type ProxyTLSModeValue } from "@/lib/proxy-routes";
import { formatServiceEndpoint } from "@/lib/services";
import { cn } from "@/lib/utils";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useMemo, useState } from "react";

type UpstreamMode = "service" | "url";

interface ProxyRouteFormDrawerProps {
  open: boolean;
  route?: InventoryProxyRoute | null;
  tags: InventoryTag[];
  defaultServiceId?: string;
  onClose: () => void;
}

export function ProxyRouteFormDrawer({
  open,
  route,
  tags,
  defaultServiceId,
  onClose,
}: ProxyRouteFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(route);

  const hostnameId = useId();
  const serviceSelectId = useId();
  const upstreamUrlId = useId();
  const targetIdField = useId();
  const tlsModeId = useId();
  const directivesId = useId();
  const enabledId = useId();
  const notesId = useId();

  const [hostname, setHostname] = useState("");
  const [upstreamMode, setUpstreamMode] = useState<UpstreamMode>("service");
  const [serviceId, setServiceId] = useState("");
  const [upstreamUrl, setUpstreamUrl] = useState("");
  const [targetId, setTargetId] = useState("");
  const [tlsMode, setTlsMode] = useState<ProxyTLSModeValue>("auto");
  const [customDirectives, setCustomDirectives] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const servicesQuery = useQuery({
    queryKey: ["inventory", "services", "for-proxy-form"],
    queryFn: () => listServices({ page: 1, page_size: 100 }),
    enabled: open,
    retry: false,
  });

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "proxy-routes"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "services"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "ip-allocations"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const createMutation = useMutation({
    mutationFn: createProxyRoute,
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
      payload: Parameters<typeof updateProxyRoute>[1];
    }) => updateProxyRoute(id, payload),
    onSuccess: async () => {
      await invalidateAll();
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

    if (route) {
      setHostname(route.hostname);
      if (route.service_id) {
        setUpstreamMode("service");
        setServiceId(route.service_id);
        setUpstreamUrl("");
      } else {
        setUpstreamMode("url");
        setServiceId("");
        setUpstreamUrl(route.upstream_url ?? route.resolved_upstream ?? "");
      }
      setTargetId(route.target_id ?? "");
      setTlsMode(route.tls_mode as ProxyTLSModeValue);
      setCustomDirectives(route.custom_directives ?? "");
      setEnabled(route.enabled);
      setSelectedTagIds((route.tags ?? []).map((t) => t.id));
      setNotes(route.notes ?? "");
    } else {
      setHostname("");
      setUpstreamMode(defaultServiceId ? "service" : "service");
      setServiceId(defaultServiceId ?? "");
      setUpstreamUrl("");
      setTargetId("");
      setTlsMode("auto");
      setCustomDirectives("");
      setEnabled(true);
      setSelectedTagIds([]);
      setNotes("");
    }
  }, [defaultServiceId, open, resetCreate, resetUpdate, route]);

  const selectedService = useMemo(
    () => (servicesQuery.data?.items ?? []).find((s) => s.id === serviceId),
    [serviceId, servicesQuery.data?.items],
  );

  const toggleTag = (tagId: string) => {
    setSelectedTagIds((prev) =>
      prev.includes(tagId) ? prev.filter((id) => id !== tagId) : [...prev, tagId],
    );
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setValidationError(null);

    const trimmedHost = hostname.trim();
    if (!trimmedHost) {
      setValidationError("Hostname is required.");
      return;
    }

    if (upstreamMode === "service" && !serviceId) {
      setValidationError("Select an upstream service or switch to explicit upstream URL.");
      return;
    }
    if (upstreamMode === "url" && !upstreamUrl.trim()) {
      setValidationError("Explicit upstream URL is required.");
      return;
    }

    const trimmedTarget = targetId.trim();

    if (isEdit && route) {
      updateMutation.mutate({
        id: route.id,
        payload: {
          hostname: trimmedHost,
          service_id: upstreamMode === "service" ? serviceId : "",
          upstream_url: upstreamMode === "url" ? upstreamUrl.trim() : "",
          target_id: trimmedTarget,
          tls_mode: tlsMode,
          custom_directives: customDirectives,
          enabled,
          tag_ids: selectedTagIds,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      hostname: trimmedHost,
      ...(upstreamMode === "service" ? { service_id: serviceId } : {}),
      ...(upstreamMode === "url" ? { upstream_url: upstreamUrl.trim() } : {}),
      ...(trimmedTarget ? { target_id: trimmedTarget } : {}),
      tls_mode: tlsMode,
      custom_directives: customDirectives,
      enabled,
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
      title={isEdit ? `Edit ${route?.hostname ?? "Proxy Route"}` : "New Reverse Proxy Route"}
      description={
        isEdit
          ? "Update hostname, upstream target, TLS mode, custom Caddy directives, or enabled state."
          : "Map an external or internal domain to a homelab Service or explicit upstream URL."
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
          <label htmlFor={hostnameId} className="block text-[12px] font-medium text-ink-muted">
            Hostname / Domain
          </label>
          <Input
            id={hostnameId}
            type="text"
            placeholder="grafana.homelab.local or *.apps.homelab.local"
            value={hostname}
            onChange={(e) => setHostname(e.target.value)}
            className="font-mono"
            required
          />
        </div>

        <div className="space-y-3">
          <span className="block text-[12px] font-medium text-ink-muted">Upstream target</span>
          <div className="grid grid-cols-2 gap-1 bg-surface p-1">
            {(
              [
                { id: "service", label: "Linked Service" },
                { id: "url", label: "Explicit URL" },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => setUpstreamMode(opt.id)}
                className={cn(
                  "h-8 cursor-pointer px-2 text-[12px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  upstreamMode === opt.id
                    ? "bg-accent text-white"
                    : "text-ink-muted hover:bg-elevated hover:text-ink",
                )}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {upstreamMode === "service" ? (
            <div className="space-y-2">
              <label
                htmlFor={serviceSelectId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Upstream service
              </label>
              <Select
                id={serviceSelectId}
                value={serviceId}
                onChange={(e) => setServiceId(e.target.value)}
                className="w-full"
              >
                <option value="">Select service...</option>
                {(servicesQuery.data?.items ?? []).map((svc) => {
                  const endpoint = formatServiceEndpoint(svc.ip_address, svc.port);
                  return (
                    <option key={svc.id} value={svc.id}>
                      {svc.name} ({endpoint || svc.node_name})
                    </option>
                  );
                })}
              </Select>
              {selectedService && (
                <div className="bg-surface px-3 py-2 text-[12px] text-ink-muted">
                  Upstream resolves dynamically from{" "}
                  <span className="font-medium text-ink">{selectedService.name}</span>
                  {selectedService.ip_address && (
                    <>
                      {" "}
                      (
                      <span className="font-mono text-ink">
                        {selectedService.protocol === "https" ? "https" : "http"}://
                        {selectedService.ip_address}
                        {selectedService.port ? `:${selectedService.port}` : ""}
                      </span>
                      )
                    </>
                  )}
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor={upstreamUrlId}
                className="block text-[12px] font-medium text-ink-muted"
              >
                Upstream URL
              </label>
              <Input
                id={upstreamUrlId}
                type="url"
                placeholder="http://10.0.10.20:8096"
                value={upstreamUrl}
                onChange={(e) => setUpstreamUrl(e.target.value)}
                className="font-mono"
                required
              />
            </div>
          )}
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={targetIdField} className="block text-[12px] font-medium text-ink-muted">
              Proxy target (optional)
            </label>
            <Input
              id={targetIdField}
              type="text"
              placeholder="caddy-internal"
              value={targetId}
              onChange={(e) => setTargetId(e.target.value)}
              className="font-mono"
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={tlsModeId} className="block text-[12px] font-medium text-ink-muted">
              TLS mode
            </label>
            <Select
              id={tlsModeId}
              value={tlsMode}
              onChange={(e) => setTlsMode(e.target.value as ProxyTLSModeValue)}
              className="w-full"
            >
              {PROXY_TLS_MODE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </Select>
          </div>
        </div>

        <label
          htmlFor={enabledId}
          className="flex cursor-pointer items-center justify-between bg-surface px-3.5 py-2.5"
        >
          <div>
            <div className="text-[13px] font-medium text-ink">Route enabled</div>
            <div className="text-[11px] text-ink-muted">
              Disabled routes stay in inventory without being deployed to Caddy.
            </div>
          </div>
          <Switch
            id={enabledId}
            aria-label="Route enabled"
            checked={enabled}
            onCheckedChange={setEnabled}
          />
        </label>

        <div className="space-y-1.5">
          <label htmlFor={directivesId} className="block text-[12px] font-medium text-ink-muted">
            Custom Caddy directives (optional)
          </label>
          <textarea
            id={directivesId}
            rows={4}
            placeholder={"encode zstd gzip\nheader_up X-Real-IP {remote_host}"}
            value={customDirectives}
            onChange={(e) => setCustomDirectives(e.target.value)}
            className="w-full border border-hairline bg-canvas p-3 font-mono text-[12px] leading-relaxed text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          />
        </div>

        <div className="space-y-2">
          <span className="block text-[12px] font-medium text-ink-muted">Shared tags</span>
          {tags.length === 0 ? (
            <p className="text-[12px] text-ink-subtle">
              No shared tags yet. Create tags from the Manage Tags drawer.
            </p>
          ) : (
            <div className="flex flex-wrap gap-2 bg-surface p-3">
              {tags.map((tag) => {
                const checked = selectedTagIds.includes(tag.id);
                const checkboxId = `proxy-route-tag-${tag.id}`;
                return (
                  <label
                    key={tag.id}
                    htmlFor={checkboxId}
                    className="inline-flex cursor-pointer items-center gap-2 bg-canvas px-2.5 py-1 text-[12px] text-ink"
                  >
                    <Checkbox
                      id={checkboxId}
                      checked={checked}
                      onChange={() => toggleTag(tag.id)}
                    />
                    <span
                      aria-hidden="true"
                      className="h-2 w-2 shrink-0"
                      style={{ backgroundColor: tag.color }}
                    />
                    <span>{tag.name}</span>
                  </label>
                );
              })}
            </div>
          )}
        </div>

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[12px] font-medium text-ink-muted">
            Markdown notes
          </label>
          <textarea
            id={notesId}
            rows={4}
            placeholder="Auth middleware notes, split-horizon routing, or cert details..."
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
            {pending ? "Saving..." : isEdit ? "Save Route" : "Create Route"}
          </Button>
        </div>
      </form>

      {open && route && (
        <div className="mt-6">
          <EntityChecksPauseSection
            entityType="proxy_route"
            entityId={route.id}
            entityLabel={route.hostname}
          />
        </div>
      )}

      {open && route && (
        <EntityWikiSection
          entityType="proxy_route"
          entityId={route.id}
          entityLabel={route.hostname}
          variant="drawer"
        />
      )}
    </Drawer>
  );
}
