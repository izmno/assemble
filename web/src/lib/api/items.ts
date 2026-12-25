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
