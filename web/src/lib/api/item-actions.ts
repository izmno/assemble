import { useMutation, useQueryClient } from "@tanstack/react-query";
import { itemQueryKey } from "./artifacts";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import { itemsQueryKey } from "./items";
import type { Item } from "./types";

function network(err: unknown, message: string): never {
  if (err instanceof ApiError) throw err;
  throw new ApiError(0, "network", message);
}

export async function rejectItem(
  itemId: string,
  reason: string,
): Promise<Item> {
  try {
    const { data, error, response } = await api.POST(
      "/api/items/{itemId}/reject",
      {
        params: { path: { itemId }, header: csrfHeader },
        body: { reason },
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    network(
      err,
      "Could not reject the item. Check your connection and try again.",
    );
  }
}

export async function reopenItem(itemId: string): Promise<Item> {
  try {
    const { data, error, response } = await api.POST(
      "/api/items/{itemId}/reopen",
      { params: { path: { itemId }, header: csrfHeader } },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    network(
      err,
      "Could not reopen the item. Check your connection and try again.",
    );
  }
}

export async function deleteItem(itemId: string): Promise<void> {
  try {
    const { error, response } = await api.DELETE("/api/items/{itemId}", {
      params: { path: { itemId }, header: csrfHeader },
    });
    if (!response.ok) throw toApiError(response.status, error);
  } catch (err) {
    network(
      err,
      "Could not delete the item. Check your connection and try again.",
    );
  }
}

function useRefreshItem(itemId: string) {
  const queryClient = useQueryClient();
  return {
    queryClient,
    refresh() {
      void queryClient.invalidateQueries({ queryKey: itemQueryKey(itemId) });
    },
    publish(item: Item) {
      queryClient.setQueryData(itemQueryKey(itemId), item);
      queryClient.setQueryData<Item[]>(itemsQueryKey, (current) =>
        current?.map((row) => (row.id === item.id ? item : row)),
      );
      return queryClient.invalidateQueries({
        queryKey: itemsQueryKey,
        exact: true,
      });
    },
  };
}

export function useRejectItem(itemId: string) {
  const { refresh, publish, queryClient } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: (reason: string) => rejectItem(itemId, reason),
    onSuccess: async (item) => {
      await publish(item);
      await queryClient.invalidateQueries({
        queryKey: ["items", itemId, "messages"],
      });
    },
    onError: refresh,
  });
}

export function useReopenItem(itemId: string) {
  const { refresh, publish } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: () => reopenItem(itemId),
    onSuccess: (item) => publish(item),
    onError: refresh,
  });
}

export function useDeleteItem(itemId: string) {
  const { refresh, queryClient } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: () => deleteItem(itemId),
    onSuccess: async () => {
      queryClient.setQueryData<Item[]>(itemsQueryKey, (current) =>
        current?.filter((row) => row.id !== itemId),
      );
      await queryClient.invalidateQueries({
        queryKey: itemsQueryKey,
        exact: true,
      });
    },
    onError: refresh,
  });
}
