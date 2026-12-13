import {
  keepPreviousData,
  type QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { ApiError, toApiError } from "./errors";
import type { McpSession } from "./types";

export const mcpSessionsQueryKey = ["me", "mcp-sessions"] as const;

export async function listMcpSessions(): Promise<McpSession[]> {
  const { data, error, response } = await api.GET("/api/me/mcp-sessions");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.sessions;
}

export function useMcpSessions() {
  return useQuery({
    queryKey: mcpSessionsQueryKey,
    queryFn: listMcpSessions,
    retry: false,
    refetchInterval: 30_000,
    placeholderData: keepPreviousData,
  });
}

export async function endMcpSession(id: string): Promise<void> {
  const { error, response } = await api.DELETE(
    "/api/me/mcp-sessions/{sessionId}",
    { params: { path: { sessionId: id } } },
  );
  if (!response.ok) throw toApiError(response.status, error);
}

function dropSession(current: McpSession[] | undefined, id: string) {
  return current?.filter((row) => row.id !== id);
}

function forgetSession(queryClient: QueryClient, id: string) {
  queryClient.setQueryData<McpSession[]>(mcpSessionsQueryKey, (current) =>
    dropSession(current, id),
  );
  void queryClient.invalidateQueries({ queryKey: mcpSessionsQueryKey });
}

export function useEndMcpSession() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: endMcpSession,
    onSuccess: (_result, id) => {
      forgetSession(queryClient, id);
    },
    onError: (error, id) => {
      if (!(error instanceof ApiError) || error.status !== 404) return;
      forgetSession(queryClient, id);
    },
  });
}
