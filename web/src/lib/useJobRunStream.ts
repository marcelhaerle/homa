import { type JobLogEntry, type JobRun, getJobDetail } from "@/lib/api/client";
import { isActiveJobStatus } from "@/lib/jobs";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

export function mergeJobLogs(existing: JobLogEntry[], incoming: JobLogEntry[]): JobLogEntry[] {
  if (incoming.length === 0) {
    return existing;
  }
  const byId = new Map<number, JobLogEntry>();
  for (const entry of existing) {
    byId.set(entry.id, entry);
  }
  for (const entry of incoming) {
    byId.set(entry.id, entry);
  }
  return Array.from(byId.values()).sort((a, b) => a.id - b.id);
}

interface UseJobRunStreamOptions {
  runId: string | null;
  enabled: boolean;
  initialRun?: JobRun | null;
  onTerminal?: (run: JobRun) => void;
}

export function useJobRunStream({
  runId,
  enabled,
  initialRun,
  onTerminal,
}: UseJobRunStreamOptions) {
  const queryClient = useQueryClient();
  const [liveRun, setLiveRun] = useState<JobRun | null>(null);
  const [logs, setLogs] = useState<JobLogEntry[]>([]);
  const [sseConnected, setSseConnected] = useState(false);

  const onTerminalRef = useRef(onTerminal);
  onTerminalRef.current = onTerminal;
  const notifiedTerminalRef = useRef<string | null>(null);

  const detailQuery = useQuery({
    queryKey: ["jobs", "detail", runId],
    queryFn: () => getJobDetail(runId ?? ""),
    enabled: Boolean(enabled && runId),
    retry: false,
  });

  // Reset local streaming state when switching selected run.
  useEffect(() => {
    setLiveRun(runId && initialRun?.id === runId ? initialRun : null);
    setLogs([]);
    setSseConnected(false);
    notifiedTerminalRef.current = null;
  }, [initialRun, runId]);

  // Seed run + replayed stored logs from initial GET /api/v1/jobs/{id}.
  useEffect(() => {
    if (!detailQuery.data) {
      return;
    }
    setLiveRun((prev) => {
      if (!prev || prev.id !== detailQuery.data.run.id) {
        return detailQuery.data.run;
      }
      return Date.parse(detailQuery.data.run.updated_at) >= Date.parse(prev.updated_at)
        ? detailQuery.data.run
        : prev;
    });
    setLogs((prev) => mergeJobLogs(prev, detailQuery.data.logs ?? []));
  }, [detailQuery.data]);

  const activeRun =
    liveRun ?? detailQuery.data?.run ?? (runId && initialRun?.id === runId ? initialRun : null);
  const shouldStream = Boolean(
    enabled && runId && activeRun && isActiveJobStatus(activeRun.status),
  );

  // Notify caller once when a run reaches a terminal status.
  useEffect(() => {
    if (!activeRun || isActiveJobStatus(activeRun.status)) {
      return;
    }
    if (notifiedTerminalRef.current === activeRun.id) {
      return;
    }
    notifiedTerminalRef.current = activeRun.id;
    onTerminalRef.current?.(activeRun);
  }, [activeRun]);

  // Subscribe to live SSE events while the selected run is queued or running.
  useEffect(() => {
    if (!shouldStream || !runId || typeof EventSource === "undefined") {
      setSseConnected(false);
      return;
    }

    const source = new EventSource(`/api/v1/jobs/${encodeURIComponent(runId)}/events`);
    setSseConnected(true);

    // Note: Do NOT close immediately on a terminal `snapshot` event because the server
    // emits replayed `log` frames immediately after `snapshot`. Instead, refetch detail
    // or close on a live `status` transition.
    const handleSnapshot = (ev: MessageEvent) => {
      try {
        const updated = JSON.parse(String(ev.data)) as JobRun;
        setLiveRun(updated);
        if (!isActiveJobStatus(updated.status)) {
          void queryClient.invalidateQueries({ queryKey: ["jobs", "detail", runId] });
          void queryClient.invalidateQueries({ queryKey: ["jobs"] });
        }
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleStatus = (ev: MessageEvent) => {
      try {
        const updated = JSON.parse(String(ev.data)) as JobRun;
        setLiveRun(updated);
        if (!isActiveJobStatus(updated.status)) {
          setSseConnected(false);
          source.close();
          void queryClient.invalidateQueries({ queryKey: ["jobs"] });
        }
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleProgress = (ev: MessageEvent) => {
      try {
        const updated = JSON.parse(String(ev.data)) as JobRun;
        setLiveRun(updated);
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleLog = (ev: MessageEvent) => {
      try {
        const entry = JSON.parse(String(ev.data)) as JobLogEntry;
        setLogs((prev) => mergeJobLogs(prev, [entry]));
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    source.addEventListener("snapshot", handleSnapshot);
    source.addEventListener("status", handleStatus);
    source.addEventListener("progress", handleProgress);
    source.addEventListener("log", handleLog);
    source.onopen = () => setSseConnected(true);
    source.onerror = () => setSseConnected(false);

    return () => {
      setSseConnected(false);
      source.close();
    };
  }, [queryClient, runId, shouldStream]);

  return {
    activeRun,
    logs,
    sseConnected,
    detailQuery,
  };
}
