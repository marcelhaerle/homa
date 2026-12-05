import { listWikiBacklinks } from "@/lib/api/client";
import type { MentionEntityType } from "@/lib/wiki-mentions";
import { useQuery } from "@tanstack/react-query";

export function useEntityBacklinks(
  entityType: MentionEntityType,
  entityId: string | null | undefined,
  enabled = true,
) {
  return useQuery({
    queryKey: ["wiki", "backlinks", entityType, entityId ?? ""],
    queryFn: () => listWikiBacklinks(entityType, entityId ?? ""),
    enabled: enabled && Boolean(entityType && entityId),
  });
}
