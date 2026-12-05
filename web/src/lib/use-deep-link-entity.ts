import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useRef } from "react";

interface UseDeepLinkEntityOptions<T> {
  paramName: string;
  basePath: string;
  queryKeyPrefix: readonly unknown[];
  fetcher: (id: string) => Promise<T>;
  onOpen: (entity: T) => void;
}

/**
 * Opens an edit drawer once when a list page is visited with `?<paramName>=<id>`,
 * and returns a helper to strip the query parameter when the drawer closes.
 */
export function useDeepLinkEntity<T>({
  paramName,
  basePath,
  queryKeyPrefix,
  fetcher,
  onOpen,
}: UseDeepLinkEntityOptions<T>) {
  const navigate = useNavigate();
  const searchStr = useRouterState({ select: (state) => state.location.searchStr });
  const entityId = useMemo(
    () => new URLSearchParams(searchStr).get(paramName)?.trim() ?? "",
    [paramName, searchStr],
  );
  const openedIdRef = useRef<string | null>(null);
  const onOpenRef = useRef(onOpen);
  onOpenRef.current = onOpen;

  const query = useQuery({
    queryKey: [...queryKeyPrefix, entityId],
    queryFn: () => fetcher(entityId),
    enabled: Boolean(entityId),
    retry: false,
  });

  useEffect(() => {
    if (!entityId) {
      openedIdRef.current = null;
      return;
    }
    if (query.data && openedIdRef.current !== entityId) {
      openedIdRef.current = entityId;
      onOpenRef.current(query.data);
    }
  }, [entityId, query.data]);

  const clearParam = useCallback(() => {
    if (!entityId) {
      return;
    }
    const next = new URLSearchParams(searchStr);
    next.delete(paramName);
    const qs = next.toString();
    void navigate({ to: qs ? `${basePath}?${qs}` : basePath, replace: true });
  }, [basePath, entityId, navigate, paramName, searchStr]);

  return { entityId, clearParam };
}
