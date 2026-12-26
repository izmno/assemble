import { useMutation, useQueryClient } from "@tanstack/react-query";
import { notifyReviewDecision } from "@/lib/review-session";
import { itemQueryKey } from "./artifacts";
import { api, csrfHeader } from "./client";
import { itemDecisionsQueryKey } from "./decisions";
import { ApiError, toApiError } from "./errors";
import { itemsQueryKey } from "./items";
import { itemSendBacksQueryKey } from "./send-backs";
import { stationsQueryKey } from "./stations";
import type { Item } from "./types";

export type ReviewInput =
  | { decision: "approve"; comment?: string }
  | { decision: "request_changes"; comment: string }
  | { decision: "send_back"; targetStationId: string; comment: string };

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
    onSuccess: async (item, input) => {
      queryClient.setQueryData(itemQueryKey(itemId), item);
      const stations = queryClient.getQueryData<{
        stations: { id: string; name: string }[];
      }>(stationsQueryKey);
      const stationName = (id: string | null | undefined) =>
        stations?.stations.find((station) => station.id === id)?.name;
      if (input.decision === "approve") {
        notifyReviewDecision(item, {
          kind: "approved",
          nextStation:
            item.status === "done" ? undefined : stationName(item.stationId),
        });
      } else if (input.decision === "request_changes") {
        notifyReviewDecision(item, { kind: "changes_requested" });
      } else {
        notifyReviewDecision(item, {
          kind: "sent_back",
          station: stationName(item.stationId) ?? "an earlier station",
        });
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: itemsQueryKey }),
        queryClient.invalidateQueries({ queryKey: ["line"] }),
        queryClient.invalidateQueries({
          queryKey: itemSendBacksQueryKey(itemId),
        }),
        queryClient.invalidateQueries({
          queryKey: itemDecisionsQueryKey(itemId),
        }),
      ]);
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        void queryClient.invalidateQueries({ queryKey: itemsQueryKey });
      }
    },
  });
}
