import { useMutation, useQueryClient } from "@tanstack/react-query";
import { itemQueryKey } from "./artifacts";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import { itemsQueryKey } from "./items";
import type { Item } from "./types";

export type ReviewInput = {
  decision: "approve" | "request_changes";
  comment?: string;
};

export async function reviewItem(
  itemId: string,
  input: ReviewInput,
): Promise<Item> {
  try {
    const { data, error, response } = await api.POST(
      "/api/items/{itemId}/review",
      {
        params: { path: { itemId }, header: csrfHeader },
        body: input,
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not record your decision. Check your connection and try again.",
    );
  }
}

export function useReviewItem(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: ReviewInput) => reviewItem(itemId, input),
    onSuccess: async (item) => {
      queryClient.setQueryData(itemQueryKey(itemId), item);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: itemsQueryKey }),
        queryClient.invalidateQueries({ queryKey: ["line"] }),
      ]);
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        void queryClient.invalidateQueries({ queryKey: itemsQueryKey });
      }
    },
  });
}
