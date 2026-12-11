import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type { CreateItemRequest, Item } from "./types";

export const itemsQueryKey = ["items"] as const;

export async function listItems(): Promise<Item[]> {
  const { data, error, response } = await api.GET("/api/items");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.items;
}

export function useItems() {
  return useQuery({
    queryKey: itemsQueryKey,
    queryFn: listItems,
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
    },
  });
}
