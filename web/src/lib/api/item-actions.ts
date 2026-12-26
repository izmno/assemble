import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { notifyReviewDecision } from "@/lib/review-session";
import { itemQueryKey } from "./artifacts";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import { invalidateItemLists, itemsQueryKey } from "./items";
import type { Item, ItemRevision } from "./types";

export type ItemTextUpdate = {
  revision: number;
  title: string;
  description: string | null;
  projectId?: string | null;
};

export function itemRevisionsQueryKey(itemId: string) {
  return ["items", itemId, "revisions"] as const;
}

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
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: itemsQueryKey, exact: true }),
        invalidateItemLists(queryClient),
      ]);
    },
  };
}

export function useRejectItem(itemId: string) {
  const { refresh, publish, queryClient } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: (reason: string) => rejectItem(itemId, reason),
    onSuccess: async (item) => {
      await publish(item);
      notifyReviewDecision(item, { kind: "rejected" });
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

export async function updateItem(
  itemId: string,
  input: ItemTextUpdate,
): Promise<Item> {
  try {
    const { data, error, response } = await api.PATCH("/api/items/{itemId}", {
      params: { path: { itemId }, header: csrfHeader },
      body: {
        revision: input.revision,
        title: input.title,
        description: input.description,
        ...(input.projectId !== undefined
          ? { projectId: input.projectId }
          : {}),
      },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    network(
      err,
      "Could not save the item. Check your connection and try again.",
    );
  }
}

export function useUpdateItem(itemId: string) {
  const { publish, queryClient } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: (input: ItemTextUpdate) => updateItem(itemId, input),
    onSuccess: async (item) => {
      await publish(item);
      await queryClient.invalidateQueries({
        queryKey: itemRevisionsQueryKey(itemId),
      });
    },
  });
}

export async function listItemRevisions(
  itemId: string,
): Promise<ItemRevision[]> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/revisions",
    { params: { path: { itemId } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.revisions;
}

export function useItemRevisions(itemId: string) {
  return useQuery({
    queryKey: itemRevisionsQueryKey(itemId),
    queryFn: () => listItemRevisions(itemId),
    retry: false,
  });
}

export async function putItemProperties(
  itemId: string,
  properties: Record<string, unknown>,
): Promise<Item> {
  try {
    const { data, error, response } = await api.PUT(
      "/api/items/{itemId}/properties",
      {
        params: { path: { itemId }, header: csrfHeader },
        body: { properties },
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    network(
      err,
      "Could not save properties. Check your connection and try again.",
    );
  }
}

export function usePutItemProperties(itemId: string) {
  const { publish } = useRefreshItem(itemId);
  return useMutation({
    mutationFn: (properties: Record<string, unknown>) =>
      putItemProperties(itemId, properties),
    onSuccess: (item) => publish(item),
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
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: itemsQueryKey, exact: true }),
        invalidateItemLists(queryClient),
      ]);
    },
    onError: refresh,
  });
}
