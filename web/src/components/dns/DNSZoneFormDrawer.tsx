import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Drawer } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  type InventoryDNSZone,
  type InventoryTag,
  createDNSZone,
  listAutomationTargets,
  updateDNSZone,
} from "@/lib/api/client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useState } from "react";

interface DNSZoneFormDrawerProps {
  open: boolean;
  zone?: InventoryDNSZone | null;
  tags: InventoryTag[];
  onClose: () => void;
}

export function DNSZoneFormDrawer({ open, zone, tags, onClose }: DNSZoneFormDrawerProps) {
  const queryClient = useQueryClient();
  const isEdit = Boolean(zone);

  const nameId = useId();
  const ttlId = useId();
  const targetIdField = useId();
  const notesId = useId();

  const [name, setName] = useState("");
  const [defaultTTL, setDefaultTTL] = useState("300");
  const [targetId, setTargetId] = useState("");
  const [selectedTagIds, setSelectedTagIds] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [validationError, setValidationError] = useState<string | null>(null);

  const dnsTargetsQuery = useQuery({
    queryKey: ["automation", "targets", "dns-select"],
    queryFn: () => listAutomationTargets({ page_size: 100 }),
    enabled: open,
    retry: false,
  });
  const dnsTargets = (dnsTargetsQuery.data?.items ?? []).filter((t) => t.category === "dns");

  const invalidateDNS = async () => {
    await queryClient.invalidateQueries({ queryKey: ["inventory", "dns"] });
    await queryClient.invalidateQueries({ queryKey: ["inventory", "search"] });
  };

  const createMutation = useMutation({
    mutationFn: createDNSZone,
    onSuccess: async () => {
      await invalidateDNS();
      onClose();
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({
      id,
      payload,
    }: {
      id: string;
      payload: Parameters<typeof updateDNSZone>[1];
    }) => updateDNSZone(id, payload),
    onSuccess: async () => {
      await invalidateDNS();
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

    if (zone) {
      setName(zone.name);
      setDefaultTTL(String(zone.default_ttl));
      setTargetId(zone.target_id ?? "");
      setSelectedTagIds((zone.tags ?? []).map((t) => t.id));
      setNotes(zone.notes ?? "");
    } else {
      setName("");
      setDefaultTTL("300");
      setTargetId("");
      setSelectedTagIds([]);
      setNotes("");
    }
  }, [open, resetCreate, resetUpdate, zone]);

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
      setValidationError("Zone name is required.");
      return;
    }

    const parsedTTL = Number(defaultTTL.trim());
    if (!Number.isInteger(parsedTTL) || parsedTTL < 1 || parsedTTL > 2147483647) {
      setValidationError("Default TTL must be a positive integer in seconds.");
      return;
    }

    const trimmedTarget = targetId.trim();

    if (isEdit && zone) {
      updateMutation.mutate({
        id: zone.id,
        payload: {
          name: trimmedName,
          default_ttl: parsedTTL,
          target_id: trimmedTarget,
          tag_ids: selectedTagIds,
          notes,
        },
      });
      return;
    }

    createMutation.mutate({
      name: trimmedName,
      default_ttl: parsedTTL,
      ...(trimmedTarget ? { target_id: trimmedTarget } : {}),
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
      title={isEdit ? `Edit ${zone?.name ?? "DNS Zone"}` : "New DNS Zone"}
      description={
        isEdit
          ? "Update zone name, default TTL, automation target assignment, tags, or notes."
          : "Define an authoritative DNS zone for desired-state record management."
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
            Zone name
          </label>
          <Input
            id={nameId}
            type="text"
            placeholder="homelab.local"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="font-mono"
            required
          />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <label htmlFor={ttlId} className="block text-[12px] font-medium text-ink-muted">
              Default TTL (seconds)
            </label>
            <Input
              id={ttlId}
              type="number"
              min={1}
              max={2147483647}
              placeholder="300"
              value={defaultTTL}
              onChange={(e) => setDefaultTTL(e.target.value)}
              className="font-mono tabular-nums"
              required
            />
          </div>

          <div className="space-y-1.5">
            <label htmlFor={targetIdField} className="block text-[12px] font-medium text-ink-muted">
              Automation target (optional)
            </label>
            {dnsTargets.length > 0 ? (
              <Select
                id={targetIdField}
                value={targetId}
                onChange={(e) => setTargetId(e.target.value)}
                className="w-full"
              >
                <option value="">Unassigned</option>
                {dnsTargets.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name} ({t.provider_display_name})
                  </option>
                ))}
                {targetId && !dnsTargets.some((t) => t.id === targetId) && (
                  <option value={targetId}>{targetId}</option>
                )}
              </Select>
            ) : (
              <Input
                id={targetIdField}
                type="text"
                placeholder="technitium-primary"
                value={targetId}
                onChange={(e) => setTargetId(e.target.value)}
                className="font-mono"
              />
            )}
          </div>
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
                const checkboxId = `dns-zone-tag-${tag.id}`;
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
            rows={5}
            placeholder="Split-horizon notes, upstream forwarders, or delegation details..."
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
            {pending ? "Saving..." : isEdit ? "Save Zone" : "Create Zone"}
          </Button>
        </div>
      </form>
    </Drawer>
  );
}
