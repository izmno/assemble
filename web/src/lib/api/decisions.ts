import { useInfiniteQuery } from "@tanstack/react-query";
import { itemQueryKey } from "./artifacts";
import { api } from "./client";
import { toApiError } from "./errors";
import type { ItemDecisionList } from "./types";

// Under the item key, so a live item.changed event refreshes it too.
export function itemDecisionsQueryKey(itemId: string) {
  return [...itemQueryKey(itemId), "decisions"] as const;
}

export async function getItemDecisions(
  itemId: string,
  cursor?: string,
): Promise<ItemDecisionList> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/decisions",
    {
      params: {
        path: { itemId },
        query: cursor ? { cursor } : {},
      },
    },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useItemDecisions(itemId: string) {
  return useInfiniteQuery({
    queryKey: itemDecisionsQueryKey(itemId),
    queryFn: ({ pageParam }) => getItemDecisions(itemId, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor ?? undefined,
    retry: false,
  });
}
