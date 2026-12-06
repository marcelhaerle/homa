import type { ActiveJobsSummary, JobRun } from "@/lib/api/client";
import { isActiveJobStatus } from "@/lib/jobs";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

export function useGlobalJobsSSE(enabled = true) {
  const queryClient = useQueryClient();
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!enabled || typeof EventSource === "undefined") {
      setConnected(false);
      return;
    }

    const source = new EventSource("/api/v1/jobs/events");

    const handleActive = (ev: MessageEvent) => {
      try {
        const summary = JSON.parse(String(ev.data)) as ActiveJobsSummary;
        queryClient.setQueryData(["jobs", "active"], summary);
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleStatus = (ev: MessageEvent) => {
      try {
        const run = JSON.parse(String(ev.data)) as JobRun;
        void queryClient.invalidateQueries({ queryKey: ["jobs", "active"] });
        void queryClient.invalidateQueries({ queryKey: ["dashboard", "summary"] });
        if (!isActiveJobStatus(run.status)) {
          void queryClient.invalidateQueries({ queryKey: ["discovery", "inbox", "summary"] });
          void queryClient.invalidateQueries({ queryKey: ["jobs"] });
          void queryClient.invalidateQueries({ queryKey: ["automation", "targets"] });
        }
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleProgress = (ev: MessageEvent) => {
      try {
        const run = JSON.parse(String(ev.data)) as JobRun;
        queryClient.setQueryData<ActiveJobsSummary | undefined>(["jobs", "active"], (prev) => {
          if (!prev) {
            return prev;
          }
          const runs = (prev.active_runs ?? []).map((item) => (item.id === run.id ? run : item));
          return { ...prev, active_runs: runs };
        });
      } catch {
        // Ignore malformed SSE frames.
      }
    };

    const handleCheckHealth = () => {
      void queryClient.invalidateQueries({ queryKey: ["dashboard", "summary"] });
      void queryClient.invalidateQueries({ queryKey: ["checks"] });
      void queryClient.invalidateQueries({ queryKey: ["nodes"] });
      void queryClient.invalidateQueries({ queryKey: ["services"] });
    };

    source.addEventListener("active", handleActive);
    source.addEventListener("status", handleStatus);
    source.addEventListener("progress", handleProgress);
    source.addEventListener("check_health", handleCheckHealth);
    source.onopen = () => setConnected(true);
    source.onerror = () => setConnected(false);

    return () => {
      setConnected(false);
      source.close();
    };
  }, [enabled, queryClient]);

  return { connected };
}
