import {
  keepPreviousData,
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type { CreateItemRequest, Item, ItemList } from "./types";

export const itemsQueryKey = ["items"] as const;
// Filtered lists and the paged list live under their own prefix, so a
// change can refresh every list without refetching each item detail.
export const itemListsQueryKey = ["items", "list"] as const;

export function invalidateItemLists(queryClient: QueryClient) {
  return queryClient.invalidateQueries({ queryKey: itemListsQueryKey });
}

export type ItemFilters = {
  q?: string;
  status?: string;
  stationId?: string;
  projectId?: string;
};

export const itemsPageSize = 50;
export const waitingItemsPageSize = 200;

export type WaitingListFilters = {
  q?: string;
  projectId?: string;
};

export function waitingItemsQueryKey(filters: WaitingListFilters = {}) {
  const key: {
    status: "awaiting_review";
    q?: string;
    projectId?: string;
  } = { status: "awaiting_review" };
  if (filters.q) key.q = filters.q;
  if (filters.projectId) key.projectId = filters.projectId;
  return [...itemListsQueryKey, key] as const;
}

function hasFilters(filters: ItemFilters): boolean {
  return Boolean(
    filters.q || filters.status || filters.stationId || filters.projectId,
  );
}

async function fetchItems(
  filters: ItemFilters & { limit?: string; cursor?: string },
): Promise<ItemList> {
  const query = Object.fromEntries(
    Object.entries(filters).filter(([, value]) => value),
  );
  const { data, error, response } = await api.GET("/api/items", {
    params: { query },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export async function listItems(filters: ItemFilters = {}): Promise<Item[]> {
  return (await fetchItems(filters)).items;
}

// The list without limit returns only the newest 200 matching items and a
// null nextCursor, so the waiting list must page with limit=200 until the
// cursor is null. Review, the nav count, and the Board share this query.
// Board passes q and projectId when those filters are set, and still reads
// every matching page in one list rather than once per column.
export async function listWaitingItems(
  filters: WaitingListFilters = {},
): Promise<Item[]> {
  const items: Item[] = [];
  let cursor: string | undefined;
  for (let page = 0; page < 1000; page += 1) {
    const result = await fetchItems({
      status: "awaiting_review",
      limit: String(waitingItemsPageSize),
      ...(filters.q ? { q: filters.q } : {}),
      ...(filters.projectId ? { projectId: filters.projectId } : {}),
      ...(cursor ? { cursor } : {}),
    });
    items.push(...(result.items ?? []));
    const next = result.nextCursor ?? undefined;
    if (!next) return items;
    if (next === cursor) {
      throw new ApiError(0, "request_failed", "The request failed.");
    }
    cursor = next;
  }
  throw new ApiError(0, "request_failed", "The request failed.");
}

export function useWaitingItems(options?: {
  enabled?: boolean;
  q?: string;
  projectId?: string;
}) {
  const filters: WaitingListFilters = {
    ...(options?.q ? { q: options.q } : {}),
    ...(options?.projectId ? { projectId: options.projectId } : {}),
  };
  return useQuery({
    queryKey: waitingItemsQueryKey(filters),
    queryFn: () => listWaitingItems(filters),
    enabled: options?.enabled ?? true,
  });
}

// Without filters the list keeps the plain items key, which the item
// actions update in place.
export function useItems(
  filters: ItemFilters = {},
  options?: { enabled?: boolean },
) {
  const filtered = hasFilters(filters);
  return useQuery({
    queryKey: filtered ? [...itemListsQueryKey, filters] : itemsQueryKey,
    queryFn: () => listItems(filters),
    placeholderData: filtered ? keepPreviousData : undefined,
    enabled: options?.enabled ?? true,
  });
}

export function useItemPages(
  filters: ItemFilters,
  options?: { enabled?: boolean },
) {
  return useInfiniteQuery({
    queryKey: [...itemListsQueryKey, "pages", filters],
    queryFn: ({ pageParam }) =>
      fetchItems({
        ...filters,
        limit: String(itemsPageSize),
        cursor: pageParam,
      }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
    enabled: options?.enabled ?? true,
  });
}

export async function createItem(input: CreateItemRequest): Promise<Item> {
  try {
    const { data, error, response } = await api.POST("/api/items", {
      body: input,
      params: { header: csrfHeader },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not add the item. Check your connection and try again.",
    );
  }
}

export function useCreateItem() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createItem,
    onSuccess: async (item) => {
      await queryClient.cancelQueries({ queryKey: itemsQueryKey });
      queryClient.setQueryData<Item[]>(itemsQueryKey, (current) => {
        const items = current ?? [];
        return [item, ...items.filter((row) => row.id !== item.id)].slice(
          0,
          200,
        );
      });
      await invalidateItemLists(queryClient);
    },
  });
}
