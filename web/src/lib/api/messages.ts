import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type { CreateMessageRequest, Message, MessageList } from "./types";

export function stationKey(item: { stationId?: string | null }): string {
  return item.stationId ?? "inbox";
}

export function messagesQueryKey(itemId: string, station: string) {
  return ["items", itemId, "messages", station] as const;
}

export async function listMessages(
  itemId: string,
  station: string,
): Promise<MessageList> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/messages",
    {
      params: { path: { itemId }, query: { stationId: station } },
    },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useMessages(itemId: string, station: string) {
  return useQuery({
    queryKey: messagesQueryKey(itemId, station),
    queryFn: () => listMessages(itemId, station),
    retry: false,
  });
}

export type OutgoingMessage = {
  kind: CreateMessageRequest["kind"];
  body: string;
  replyTo?: string;
};

export async function createMessage(
  itemId: string,
  input: OutgoingMessage,
): Promise<Message> {
  const body: CreateMessageRequest = {
    kind: input.kind,
    body: input.body,
    ...(input.replyTo ? { replyTo: input.replyTo } : {}),
  };
  try {
    const { data, error, response } = await api.POST(
      "/api/items/{itemId}/messages",
      {
        params: { path: { itemId }, header: csrfHeader },
        body,
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not send the message. Check your connection and try again.",
    );
  }
}

export function useCreateMessage(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: OutgoingMessage) => createMessage(itemId, input),
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: ["items", itemId, "messages"],
      });
    },
  });
}
