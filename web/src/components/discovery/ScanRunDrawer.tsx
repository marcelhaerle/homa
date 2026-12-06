import { JobLogConsole } from "@/components/jobs/JobLogConsole";
import { JobProgressBar } from "@/components/jobs/JobProgressBar";
import { Drawer } from "@/components/ui/drawer";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { type JobRun, type ScanFinding, type ScanRun, getScanRunDetail } from "@/lib/api/client";
import { discoveryModeTone, formatDiscoveryMode, isDiscoveryModeFallback } from "@/lib/discovery";
import {
  formatJobDuration,
  formatJobStatus,
  formatTimestamp,
  formatTriggerSource,
  isActiveJobStatus,
  jobStatusTone,
} from "@/lib/jobs";
import { useJobRunStream } from "@/lib/useJobRunStream";
import { cn } from "@/lib/utils";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";

interface ScanRunDrawerProps {
  scanRunId: string | null;
  initialScanRun?: ScanRun | null;
  initialJobRun?: JobRun | null;
  onClose: () => void;
}

function readNumField(
  fields: Record<string, unknown> | undefined,
  key: string,
): number | undefined {
  const val = fields?.[key];
  return typeof val === "number" && Number.isFinite(val) ? val : undefined;
}

function readStrField(
  fields: Record<string, unknown> | undefined,
  key: string,
): string | undefined {
  const val = fields?.[key];
  return typeof val === "string" && val.trim() !== "" ? val : undefined;
}

export function ScanRunDrawer({
  scanRunId,
  initialScanRun,
  initialJobRun,
  onClose,
}: ScanRunDrawerProps) {
  const queryClient = useQueryClient();

  const runDetailQuery = useQuery({
    queryKey: ["discovery", "run", scanRunId],
    queryFn: () => getScanRunDetail(scanRunId ?? ""),
    enabled: Boolean(scanRunId),
    retry: false,
  });

  const persistedRun =
    runDetailQuery.data?.run ?? (initialScanRun?.id === scanRunId ? initialScanRun : null);
  const jobRunId = persistedRun?.job_run_id ?? initialJobRun?.id ?? null;

  const { activeRun, logs, sseConnected } = useJobRunStream({
    runId: jobRunId,
    enabled: Boolean(scanRunId && jobRunId),
    initialRun: initialJobRun,
    onTerminal: () => {
      if (scanRunId) {
        void queryClient.invalidateQueries({ queryKey: ["discovery", "run", scanRunId] });
      }
      void queryClient.invalidateQueries({ queryKey: ["discovery", "runs"] });
      void queryClient.invalidateQueries({ queryKey: ["discovery", "profiles"] });
    },
  });

  // Refresh persisted findings when a live fingerprint finding log arrives over SSE.
  const lastFindingRef = useRef<{ runId: string | null; logId: number }>({
    runId: null,
    logId: 0,
  });
  useEffect(() => {
    if (lastFindingRef.current.runId !== scanRunId) {
      lastFindingRef.current = { runId: scanRunId, logId: 0 };
    }
    if (!scanRunId || logs.length === 0) {
      return;
    }
    const latestFindingLog = [...logs]
      .reverse()
      .find((entry) => entry.fields && typeof entry.fields.ip === "string");
    if (latestFindingLog && latestFindingLog.id > lastFindingRef.current.logId) {
      lastFindingRef.current = { runId: scanRunId, logId: latestFindingLog.id };
      void queryClient.invalidateQueries({ queryKey: ["discovery", "run", scanRunId] });
    }
  }, [logs, queryClient, scanRunId]);

  // Overlay live SSE counters on top of persisted run metrics so progress stays real-time.
  const liveCounters = useMemo(() => {
    let discoveryMode = persistedRun?.discovery_mode ?? "";
    let discoveryModeReason = persistedRun?.discovery_mode_reason ?? "";
    let hostsTotal = persistedRun?.hosts_total ?? 0;
    let hostsChecked = persistedRun?.hosts_checked ?? 0;
    let liveHosts = persistedRun?.live_hosts ?? 0;
    let portsTotal = persistedRun?.ports_total ?? 0;
    let portsChecked = persistedRun?.ports_checked ?? 0;
    let openPorts = persistedRun?.open_ports ?? 0;

    for (const entry of logs) {
      const f = entry.fields;
      if (!f) {
        continue;
      }
      const mode = readStrField(f, "discovery_mode");
      if (mode) {
        discoveryMode = mode;
      }
      const reason = readStrField(f, "discovery_mode_reason");
      if (reason) {
        discoveryModeReason = reason;
      }
      const ht = readNumField(f, "hosts_total");
      if (ht !== undefined && ht > hostsTotal) {
        hostsTotal = ht;
      }
      const hc = readNumField(f, "hosts_checked");
      if (hc !== undefined && hc > hostsChecked) {
        hostsChecked = hc;
      }
      const lh = readNumField(f, "live_hosts");
      if (lh !== undefined && lh > liveHosts) {
        liveHosts = lh;
      }
      const pt = readNumField(f, "ports_total");
      if (pt !== undefined && pt > portsTotal) {
        portsTotal = pt;
      }
      const pc = readNumField(f, "ports_checked");
      if (pc !== undefined && pc > portsChecked) {
        portsChecked = pc;
      }
      const op = readNumField(f, "open_ports");
      if (op !== undefined && op > openPorts) {
        openPorts = op;
      }
    }

    return {
      discoveryMode,
      discoveryModeReason,
      hostsTotal,
      hostsChecked,
      liveHosts,
      portsTotal,
      portsChecked,
      openPorts,
    };
  }, [logs, persistedRun]);

  const effectiveStatus = activeRun?.status ?? persistedRun?.status ?? "queued";
  const progressCompleted = activeRun?.progress_completed ?? liveCounters.hostsChecked;
  const progressTotal = activeRun?.progress_total ?? liveCounters.hostsTotal;
  const findings: ScanFinding[] = runDetailQuery.data?.findings ?? [];

  const title = persistedRun
    ? `Scan · ${persistedRun.profile_name}`
    : activeRun?.target_name
      ? `Scan · ${activeRun.target_name}`
      : "Scan Run";

  return (
    <Drawer
      open={Boolean(scanRunId)}
      size="lg"
      title={title}
      description={persistedRun ? `Scan Run ${persistedRun.id}` : undefined}
      onClose={onClose}
    >
      {runDetailQuery.isError && !persistedRun ? (
        <div
          role="alert"
          className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
        >
          {runDetailQuery.error instanceof Error
            ? runDetailQuery.error.message
            : "Failed to load scan run details."}
        </div>
      ) : (
        <div className="space-y-6">
          <div className="grid grid-cols-2 gap-4 bg-surface p-4 sm:grid-cols-4">
            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Status
              </div>
              <StatusIndicator
                tone={jobStatusTone(effectiveStatus)}
                label={formatJobStatus(effectiveStatus)}
              />
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Discovery Mode
              </div>
              <StatusIndicator
                tone={discoveryModeTone(
                  liveCounters.discoveryMode,
                  liveCounters.discoveryModeReason,
                )}
                label={formatDiscoveryMode(liveCounters.discoveryMode)}
              />
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Trigger
              </div>
              <div className="text-[13px] font-medium text-ink">
                {persistedRun?.triggered_by_name ||
                  formatTriggerSource(persistedRun?.trigger_source ?? "manual")}
              </div>
              <div className="font-mono text-[11px] text-ink-subtle">
                {formatTriggerSource(persistedRun?.trigger_source ?? "manual")}
              </div>
            </div>

            <div className="space-y-1">
              <div className="text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                Duration
              </div>
              <div className="font-mono text-[12px] tabular-nums text-ink">
                {formatJobDuration(
                  activeRun?.started_at ?? persistedRun?.started_at,
                  activeRun?.finished_at ?? persistedRun?.finished_at,
                )}
              </div>
              <div className="font-mono text-[11px] tabular-nums text-ink-subtle">
                {formatTimestamp(persistedRun?.started_at ?? persistedRun?.created_at)}
              </div>
            </div>
          </div>

          {liveCounters.discoveryModeReason && (
            <div
              className={cn(
                "border-l-2 bg-surface px-4 py-2.5 text-[12px] text-ink-muted",
                isDiscoveryModeFallback(
                  liveCounters.discoveryMode,
                  liveCounters.discoveryModeReason,
                )
                  ? "border-status-warn"
                  : "border-hairline",
              )}
            >
              {liveCounters.discoveryModeReason}
            </div>
          )}

          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div className="bg-surface px-3.5 py-2.5">
              <div className="text-[11px] uppercase tracking-wider text-ink-subtle">
                Hosts Probed
              </div>
              <div className="mt-1 font-mono text-[16px] font-semibold tabular-nums text-ink">
                {liveCounters.hostsChecked}
                <span className="text-[12px] font-normal text-ink-subtle">
                  {" "}
                  / {liveCounters.hostsTotal}
                </span>
              </div>
            </div>
            <div className="bg-surface px-3.5 py-2.5">
              <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Live Hosts</div>
              <div className="mt-1 font-mono text-[16px] font-semibold tabular-nums text-ink">
                {liveCounters.liveHosts}
              </div>
            </div>
            <div className="bg-surface px-3.5 py-2.5">
              <div className="text-[11px] uppercase tracking-wider text-ink-subtle">
                Ports Probed
              </div>
              <div className="mt-1 font-mono text-[16px] font-semibold tabular-nums text-ink">
                {liveCounters.portsChecked}
                {liveCounters.portsTotal > 0 && (
                  <span className="text-[12px] font-normal text-ink-subtle">
                    {" "}
                    / {liveCounters.portsTotal}
                  </span>
                )}
              </div>
            </div>
            <div className="bg-surface px-3.5 py-2.5">
              <div className="text-[11px] uppercase tracking-wider text-ink-subtle">Open Ports</div>
              <div className="mt-1 font-mono text-[16px] font-semibold tabular-nums text-ink">
                {liveCounters.openPorts}
              </div>
            </div>
          </div>

          {progressTotal > 0 && (
            <div className="space-y-2 bg-surface px-4 py-3">
              <div className="flex items-center justify-between text-[12px]">
                <span className="font-medium text-ink-muted">
                  {isActiveJobStatus(effectiveStatus) ? "Live Scan Progress" : "Scan Progress"}
                </span>
                <span className="font-mono tabular-nums text-ink">
                  {progressCompleted} / {progressTotal}
                </span>
              </div>
              <JobProgressBar
                completed={progressCompleted}
                total={progressTotal}
                status={effectiveStatus}
                trackClassName="bg-canvas"
              />
            </div>
          )}

          {(activeRun?.error_message || persistedRun?.error_message) && (
            <div
              role="alert"
              className="border-l-2 border-status-err bg-surface px-4 py-3 text-[13px] text-ink"
            >
              {activeRun?.error_message || persistedRun?.error_message}
            </div>
          )}

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <h3 className="text-[12px] font-semibold uppercase tracking-wider text-ink-subtle">
                Discovered Hosts &amp; Applications ({findings.length})
              </h3>
              {persistedRun?.targets && persistedRun.targets.length > 0 && (
                <span className="font-mono text-[11px] text-ink-subtle">
                  {persistedRun.targets.join(", ")}
                </span>
              )}
            </div>

            {findings.length === 0 ? (
              <div className="bg-surface px-4 py-5 text-[13px] text-ink-muted">
                {isActiveJobStatus(effectiveStatus)
                  ? "Scanning targets... discovered hosts and application fingerprints will appear here."
                  : "No live hosts were discovered in this scan run."}
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-[13px]">
                  <thead>
                    <tr className="sticky top-0 border-b border-hairline bg-surface text-[11px] font-medium uppercase tracking-wider text-ink-subtle">
                      <th className="px-3 py-2">Host / MAC</th>
                      <th className="px-3 py-2">Hostnames &amp; TLS SANs</th>
                      <th className="px-3 py-2">Open Ports &amp; Fingerprints</th>
                    </tr>
                  </thead>
                  <tbody>
                    {findings.map((finding) => (
                      <tr
                        key={finding.id}
                        className="border-b border-hairline align-top hover:bg-surface/60"
                      >
                        <td className="px-3 py-2.5">
                          <div className="font-mono text-[13px] font-medium tabular-nums text-ink">
                            {finding.ip_address}
                          </div>
                          {finding.mac_address && (
                            <div className="mt-0.5 font-mono text-[11px] text-ink-subtle">
                              {finding.mac_address}
                            </div>
                          )}
                          <div className="mt-0.5 text-[11px] text-ink-subtle">
                            {formatDiscoveryMode(finding.discovery_method)}
                            {finding.rtt_ms !== undefined ? ` · ${finding.rtt_ms}ms` : ""}
                          </div>
                        </td>
                        <td className="px-3 py-2.5">
                          {finding.hostnames && finding.hostnames.length > 0 ? (
                            <div className="space-y-0.5 font-mono text-[12px] text-ink">
                              {finding.hostnames.map((h) => (
                                <div key={h}>{h}</div>
                              ))}
                            </div>
                          ) : (
                            <span className="text-[12px] text-ink-subtle">—</span>
                          )}
                          {finding.tls_sans && finding.tls_sans.length > 0 && (
                            <div className="mt-1 font-mono text-[11px] text-ink-subtle">
                              SANs: {finding.tls_sans.join(", ")}
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-2.5">
                          {finding.open_ports && finding.open_ports.length > 0 ? (
                            <div className="space-y-1.5">
                              {finding.open_ports.map((p) => (
                                <div key={`${finding.id}-${p.port}`} className="text-[12px]">
                                  <div className="flex flex-wrap items-center gap-2">
                                    <span className="bg-surface px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-ink">
                                      {p.port}/{p.protocol}
                                    </span>
                                    {p.app_fingerprint ? (
                                      <span className="font-medium text-ink">
                                        {p.app_fingerprint.app_name}
                                      </span>
                                    ) : p.service_name ? (
                                      <span className="text-ink-muted">{p.service_name}</span>
                                    ) : null}
                                    {p.http?.title && (
                                      <span className="text-ink-subtle">“{p.http.title}”</span>
                                    )}
                                  </div>
                                  {(p.http?.favicon_hash || p.banner) && (
                                    <div className="mt-0.5 font-mono text-[11px] text-ink-subtle">
                                      {p.http?.favicon_hash
                                        ? `favicon ${p.http.favicon_hash}`
                                        : p.banner}
                                    </div>
                                  )}
                                </div>
                              ))}
                            </div>
                          ) : (
                            <span className="text-[12px] text-ink-subtle">No open ports</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <JobLogConsole
            logs={logs}
            status={effectiveStatus}
            sseConnected={sseConnected}
            ariaLabel="Live scan execution logs"
            heightClassName="h-[260px]"
            showFields
          />
        </div>
      )}
    </Drawer>
  );
}
