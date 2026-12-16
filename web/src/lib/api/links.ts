import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { getItem, itemQueryKey } from "./artifacts";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import { invalidateItemLists, itemsQueryKey, useItems } from "./items";
import type { Item, ItemLinkType } from "./types";

type Sent = Promise<{ error?: unknown; response: Response }>;

// send turns a failed answer into an ApiError. A status in allowed counts as
// done.
async function send(call: () => Sent, what: string, allowed?: number) {
  try {
    const { error, response } = await call();
    if (!response.ok && response.status !== allowed) {
      throw toApiError(response.status, error);
    }
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      `Could not ${what}. Check your connection and try again.`,
    );
  }
}

export type LinkChange = { type: ItemLinkType; targetId: string };

export function createItemLink(itemId: string, body: LinkChange) {
  return send(
    () =>
      api.POST("/api/items/{itemId}/links", {
        params: { path: { itemId }, header: csrfHeader },
        body,
      }),
    "add the link",
  );
}

// For both deletes a 404 means it is already gone, which is what the caller
// wants.
export function deleteItemLink(itemId: string, link: LinkChange) {
  return send(
    () =>
      api.DELETE("/api/items/{itemId}/links/{type}/{targetId}", {
        params: { path: { itemId, ...link }, header: csrfHeader },
      }),
    "remove the link",
    404,
  );
}

export function clearItemFlag(itemId: string, flagId: string) {
  return send(
    () =>
      api.DELETE("/api/items/{itemId}/flags/{flagId}", {
        params: { path: { itemId, flagId }, header: csrfHeader },
      }),
    "clear the flag",
    404,
  );
}

// Refreshes the given items (a link changes the reverse lists of the other
// item too), the Board list and the filtered lists.
function useRefresh() {
  const queryClient = useQueryClient();
  return (...ids: string[]) =>
    Promise.all([
      ...ids.map((id) =>
        queryClient.invalidateQueries({
          queryKey: itemQueryKey(id),
          exact: true,
        }),
      ),
      queryClient.invalidateQueries({ queryKey: itemsQueryKey, exact: true }),
      invalidateItemLists(queryClient),
    ]);
}

export function useAddItemLink(itemId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (link: LinkChange) => createItemLink(itemId, link),
    onSuccess: (_, link) => refresh(itemId, link.targetId),
  });
}

export function useRemoveItemLink(itemId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (link: LinkChange) => deleteItemLink(itemId, link),
    onSettled: (_, __, link) => refresh(itemId, link.targetId),
  });
}

export function useClearItemFlag(itemId: string) {
  const refresh = useRefresh();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (flagId: string) => clearItemFlag(itemId, flagId),
    onSettled: () =>
      Promise.all([
        refresh(itemId),
        queryClient.invalidateQueries({
          queryKey: [...itemQueryKey(itemId), "messages"],
        }),
      ]),
  });
}

const noLinks = {
  dependsOn: [],
  dependedOnBy: [],
  derivedFrom: [],
  derivedInto: [],
};

// Only GET /api/items/{itemId} sends links. When an action stores another
// item response in the cache, the item is read again and the last links stay
// shown meanwhile.
export function useItemLinks(item: Item) {
  const queryClient = useQueryClient();
  const [last, setLast] = useState({ id: item.id, links: item.links });
  if (item.links && item.links !== last.links) {
    setLast({ id: item.id, links: item.links });
  }
  const missing = item.links == null;
  useEffect(() => {
    if (!missing) return;
    void queryClient.invalidateQueries({
      queryKey: itemQueryKey(item.id),
      exact: true,
    });
  }, [missing, item.id, queryClient]);
  return item.links ?? (last.id === item.id ? last.links : null) ?? noLinks;
}

// Linked items come from the Board list when present, otherwise each is read
// by id and cached under its item key. failed holds the ids whose read failed.
export function useLinkedItems(ids: string[]) {
  const board = useItems();
  const found = new Map((board.data ?? []).map((row) => [row.id, row]));
  const missing = board.isPending ? [] : ids.filter((id) => !found.has(id));
  const reads = useQueries({
    queries: missing.map((id) => ({
      queryKey: itemQueryKey(id),
      queryFn: () => getItem(id),
      retry: false,
    })),
  });
  const failed = new Set<string>();
  missing.forEach((id, index) => {
    const read = reads[index];
    if (read?.data) found.set(id, read.data);
    else if (read?.isError) failed.add(id);
  });
  return { board: board.data ?? [], found, failed };
}
