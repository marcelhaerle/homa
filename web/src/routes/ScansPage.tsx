import { ScanProfileFormDrawer } from "@/components/discovery/ScanProfileFormDrawer";
import { ScanRunDrawer } from "@/components/discovery/ScanRunDrawer";
import { Button } from "@/components/ui/button";
import { Modal } from "@/components/ui/modal";
import { Select } from "@/components/ui/select";
import { StatusIndicator } from "@/components/ui/status-indicator";
import {
  type JobRun,
  type ScanProfile,
  type ScanRun,
  deleteScanProfile,
  listDiscoveryProviders,
  listScanProfiles,
  listScanRuns,
  listSubnets,
  triggerScanProfile,
} from "@/lib/api/client";
import {
  discoveryModeTone,
  formatDiscoveryMode,
  formatLastRunStatus,
  lastRunStatusTone,
} from "@/lib/discovery";
import {
  formatJobDuration,
  formatJobStatus,
  formatTimestamp,
  formatTriggerSource,
  jobStatusTone,
} from "@/lib/jobs";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, Pencil, Play, Plus, Radar, Trash2 } from "lucide-react";
import { useState } from "react";

export function ScansPage() {
  const queryClient = useQueryClient();

  const [formOpen, setFormOpen] = useState(false);
  const [editingProfile, setEditingProfile] = useState<ScanProfile | null>(null);
  const [profileToDelete, setProfileToDelete] = useState<ScanProfile | null>(null);
  const [triggerError, setTriggerError] = useState<string | null>(null);

  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [selectedInitialScanRun, setSelectedInitialScanRun] = useState<ScanRun | null>(null);
  const [selectedInitialJobRun, setSelectedInitialJobRun] = useState<JobRun | null>(null);

  const [runProfileFilter, setRunProfileFilter] = useState("");
  const [runStatusFilter, setRunStatusFilter] = useState<
    "" | "queued" | "running" | "succeeded" | "failed" | "interrupted"
  >("");

  const providersQuery = useQuery({
    queryKey: ["discovery", "providers"],
    queryFn: listDiscoveryProviders,
    retry: false,
  });

  const subnetsQuery = useQuery({
    queryKey: ["ipam", "subnets", "all-for-scans"],
    queryFn: () => listSubnets({ page: 1, page_size: 100 }),
    retry: false,
  });

  const profilesQuery = useQuery({
    queryKey: ["discovery", "profiles"],
    queryFn: listScanProfiles,
    retry: false,
  });

  const runsQuery = useQuery({
    queryKey: ["discovery", "runs", { runProfileFilter, runStatusFilter }],
    queryFn: () =>
      listScanRuns({
        profile_id: runProfileFilter || undefined,
        status: runStatusFilter || undefined,
        page: 1,
        page_size: 25,
      }),
    retry: false,
  });

  const triggerMutation = useMutation({
    mutationFn: (profileId: string) => triggerScanProfile(profileId),
    onSuccess: async (res) => {
      setTriggerError(null);
      setSelectedInitialScanRun(res.scan_run);
      setSelectedInitialJobRun(res.job_run);
      setSelectedRunId(res.scan_run.id);
      await queryClient.invalidateQueries({ queryKey: ["discovery", "runs"] });
      await queryClient.invalidateQueries({ queryKey: ["discovery", "profiles"] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (err) => {
      setTriggerError(err instanceof Error ? err.message : "Failed to trigger scan.");
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (profileId: string) => deleteScanProfile(profileId),
    onSuccess: async () => {
      setProfileToDelete(null);
      await queryClient.invalidateQueries({ queryKey: ["discovery", "profiles"] });
      await queryClient.invalidateQueries({ queryKey: ["discovery", "runs"] });
      await queryClient.invalidateQueries({ queryKey: ["jobs", "schedules"] });
    },
  });

  const profiles = profilesQuery.data ?? [];
  const runs = runsQuery.data?.items ?? [];
  const providers = providersQuery.data ?? [];
  const subnets = subnetsQuery.data?.items ?? [];

  const openCreateProfile = () => {
    setEditingProfile(null);
    setFormOpen(true);
  };

  const openEditProfile = (profile: ScanProfile) => {
    setEditingProfile(profile);
    setFormOpen(true);
  };

  const openInspectRun = (run: ScanRun) => {
    setSelectedInitialScanRun(run);
    setSelectedInitialJobRun(null);
    setSelectedRunId(run.id);
  };

  return (
    <div className="space-y-8">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-xl font-semibold tracking-tight text-ink">Network Scans</h1>
          <p className="text-[13px] text-ink-muted">
            Configure pure-Go active network and application scan profiles with live SSE progress
            streaming.
          </p>
        </div>
        {profiles.length > 0 && (
          <Button variant="primary" size="md" onClick={openCreateProfile}>
            <Plus size={16} strokeWidth={1.5} aria-hidden="true" />
            New Scan Profile
          </Button>
        )}
      </header>

      {triggerError && (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {triggerError}
        </div>
      )}

      <section aria-labelledby="scan-profiles-heading" className="space-y-3">
        <div className="flex items-center justify-between">
          <h2
            id="scan-profiles-heading"
            className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle"
          >
            Scan Profiles ({profiles.length})
          </h2>
        </div>

        {profilesQuery.isLoading ? (
          <div aria-label="Loading scan profiles" className="space-y-2">
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        ) : profilesQuery.isError ? (
          <div
            role="alert"
            className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
          >
            {profilesQuery.error instanceof Error
              ? profilesQuery.error.message
              : "Failed to load scan profiles."}
          </div>
        ) : profiles.length === 0 ? (
          <div className="bg-surface px-6 py-8">
            <div className="max-w-md space-y-3">
              <div className="text-[14px] font-medium text-ink">No scan profiles configured</div>
              <p className="text-[13px] leading-relaxed text-ink-muted">
                Create a scan profile targeting one or more inventory subnets or CIDR ranges to
                discover live hosts, open ports, TLS SANs, and homelab applications.
              </p>
              <div>
                <Button variant="primary" size="sm" onClick={openCreateProfile}>
                  <Radar size={16} strokeWidth={1.5} aria-hidden="true" />
                  New Scan Profile
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead>
                <tr className="sticky top-0 border-b border-hairline bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  <th className="px-3 py-2.5">Profile</th>
                  <th className="px-3 py-2.5">Targets</th>
                  <th className="px-3 py-2.5">Ports &amp; Limits</th>
                  <th className="px-3 py-2.5">Schedule</th>
                  <th className="px-3 py-2.5">Last Run</th>
                  <th className="px-3 py-2.5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {profiles.map((profile) => {
                  const targetLabels = [
                    ...(profile.subnets ?? []).map((s) => `${s.name} (${s.cidr})`),
                    ...(profile.cidrs ?? []),
                  ];
                  return (
                    <tr
                      key={profile.id}
                      className="border-b border-hairline transition-colors hover:bg-surface/60"
                    >
                      <td className="px-3 py-2.5">
                        <div className="flex items-center gap-2 font-medium text-ink">
                          <span>{profile.name}</span>
                          {!profile.enabled && (
                            <span className="bg-surface px-1.5 py-0.5 text-[11px] font-normal text-ink-subtle">
                              Disabled
                            </span>
                          )}
                        </div>
                        {profile.description && (
                          <div className="mt-0.5 text-[12px] text-ink-subtle">
                            {profile.description}
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="flex flex-wrap gap-1.5">
                          {targetLabels.map((label) => (
                            <span
                              key={label}
                              className="bg-surface px-1.5 py-0.5 font-mono text-[11px] text-ink"
                            >
                              {label}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 font-mono text-[12px] tabular-nums text-ink-muted">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span
                            className={
                              profile.icmp_ping
                                ? "bg-surface px-1.5 py-0.5 text-[11px] text-ink"
                                : "bg-surface px-1.5 py-0.5 text-[11px] text-ink-subtle"
                            }
                          >
                            {profile.icmp_ping ? "ICMP Ping" : "ICMP Off"}
                          </span>
                          {(profile.ports?.length ?? 0) === 0 ? (
                            <span className="bg-surface px-1.5 py-0.5 text-[11px] text-ink">
                              Ping Only
                            </span>
                          ) : (
                            <span>
                              {profile.ports?.length} TCP{" "}
                              {profile.ports?.length === 1 ? "port" : "ports"}
                            </span>
                          )}
                        </div>
                        <div className="mt-0.5 text-[11px] text-ink-subtle">
                          {profile.concurrency} workers · {profile.timeout_ms}ms
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        {profile.cron_expr ? (
                          <div>
                            <div className="font-mono text-[12px] text-ink">
                              {profile.cron_expr}
                            </div>
                            {profile.next_run_at && (
                              <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                                Next: {formatTimestamp(profile.next_run_at)}
                              </div>
                            )}
                          </div>
                        ) : (
                          <span className="text-[12px] text-ink-subtle">Manual only</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        <StatusIndicator
                          tone={lastRunStatusTone(profile.last_run_status)}
                          label={formatLastRunStatus(profile.last_run_status)}
                        />
                        {profile.last_run_at && (
                          <div className="mt-0.5 font-mono text-[11px] tabular-nums text-ink-subtle">
                            {formatTimestamp(profile.last_run_at)}
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-right">
                        <div className="inline-flex items-center justify-end gap-1">
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={!profile.enabled || triggerMutation.isPending}
                            onClick={() => triggerMutation.mutate(profile.id)}
                          >
                            <Play size={16} strokeWidth={1.5} aria-hidden="true" />
                            Run Scan
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Edit ${profile.name}`}
                            onClick={() => openEditProfile(profile)}
                          >
                            <Pencil size={16} strokeWidth={1.5} aria-hidden="true" />
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Delete ${profile.name}`}
                            className="hover:text-status-err"
                            onClick={() => setProfileToDelete(profile)}
                          >
                            <Trash2 size={16} strokeWidth={1.5} aria-hidden="true" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-labelledby="scan-runs-heading" className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2
            id="scan-runs-heading"
            className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle"
          >
            Scan Runs ({runsQuery.data?.total ?? runs.length})
          </h2>

          <div className="flex flex-wrap items-center gap-2">
            <Select
              aria-label="Filter runs by profile"
              value={runProfileFilter}
              onChange={(e) => setRunProfileFilter(e.target.value)}
              className="w-48"
            >
              <option value="">All profiles</option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>

            <Select
              aria-label="Filter runs by status"
              value={runStatusFilter}
              onChange={(e) =>
                setRunStatusFilter(
                  e.target.value as
                    | ""
                    | "queued"
                    | "running"
                    | "succeeded"
                    | "failed"
                    | "interrupted",
                )
              }
              className="w-36"
            >
              <option value="">All statuses</option>
              <option value="queued">Queued</option>
              <option value="running">Running</option>
              <option value="succeeded">Succeeded</option>
              <option value="failed">Failed</option>
              <option value="interrupted">Interrupted</option>
            </Select>
          </div>
        </div>

        {runsQuery.isLoading ? (
          <div aria-label="Loading scan runs" className="space-y-2">
            <div className="h-10 w-full animate-pulse bg-surface" />
            <div className="h-10 w-full animate-pulse bg-surface" />
          </div>
        ) : runs.length === 0 ? (
          <div className="bg-surface px-5 py-6 text-[13px] text-ink-muted">
            No scan runs recorded yet. Trigger a profile above to start discovering devices and
            homelab applications.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px]">
              <thead>
                <tr className="sticky top-0 border-b border-hairline bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                  <th className="px-3 py-2.5">Profile</th>
                  <th className="px-3 py-2.5">Status</th>
                  <th className="px-3 py-2.5">Discovery Mode</th>
                  <th className="px-3 py-2.5">Hosts &amp; Ports</th>
                  <th className="px-3 py-2.5">Trigger</th>
                  <th className="px-3 py-2.5">Started / Duration</th>
                  <th className="px-3 py-2.5 text-right">Details</th>
                </tr>
              </thead>
              <tbody>
                {runs.map((run) => (
                  <tr
                    key={run.id}
                    className="border-b border-hairline transition-colors hover:bg-surface/60"
                  >
                    <td className="px-3 py-2.5 font-medium text-ink">{run.profile_name}</td>
                    <td className="px-3 py-2.5">
                      <StatusIndicator
                        tone={jobStatusTone(run.status)}
                        label={formatJobStatus(run.status)}
                      />
                    </td>
                    <td className="px-3 py-2.5">
                      <StatusIndicator
                        tone={discoveryModeTone(run.discovery_mode, run.discovery_mode_reason)}
                        label={formatDiscoveryMode(run.discovery_mode)}
                      />
                    </td>
                    <td className="px-3 py-2.5 font-mono text-[12px] tabular-nums text-ink">
                      {run.live_hosts} / {run.hosts_total} live · {run.open_ports} open ports
                    </td>
                    <td className="px-3 py-2.5 text-[12px] text-ink-muted">
                      {formatTriggerSource(run.trigger_source)}
                    </td>
                    <td className="px-3 py-2.5 font-mono text-[12px] tabular-nums text-ink-muted">
                      <div>{formatTimestamp(run.started_at ?? run.created_at)}</div>
                      <div className="text-[11px] text-ink-subtle">
                        {formatJobDuration(run.started_at, run.finished_at)}
                      </div>
                    </td>
                    <td className="px-3 py-2.5 text-right">
                      <Button size="sm" variant="secondary" onClick={() => openInspectRun(run)}>
                        <Eye size={16} strokeWidth={1.5} aria-hidden="true" />
                        Inspect
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <ScanProfileFormDrawer
        open={formOpen}
        profile={editingProfile}
        providers={providers}
        subnets={subnets}
        onClose={() => {
          setFormOpen(false);
          setEditingProfile(null);
        }}
      />

      <ScanRunDrawer
        scanRunId={selectedRunId}
        initialScanRun={selectedInitialScanRun}
        initialJobRun={selectedInitialJobRun}
        onClose={() => {
          setSelectedRunId(null);
          setSelectedInitialScanRun(null);
          setSelectedInitialJobRun(null);
        }}
      />

      <Modal
        open={Boolean(profileToDelete)}
        title="Delete Scan Profile"
        description={
          profileToDelete
            ? `Permanently delete "${profileToDelete.name}", its linked cron schedule, and its scan history?`
            : undefined
        }
        onClose={() => setProfileToDelete(null)}
      >
        <div className="space-y-5">
          <p className="text-[13px] text-ink-muted">
            Existing inventory Nodes, IP Allocations, and Services are not affected.
          </p>
          <div className="flex items-center justify-end gap-2 border-t border-hairline pt-4">
            <Button variant="secondary" onClick={() => setProfileToDelete(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              disabled={deleteMutation.isPending}
              onClick={() => profileToDelete && deleteMutation.mutate(profileToDelete.id)}
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete Profile"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
