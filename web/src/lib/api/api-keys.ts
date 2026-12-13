import {
  type QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { ApiError, toApiError } from "./errors";
import type { ApiKey, CreatedApiKey } from "./types";

export const apiKeysQueryKey = ["me", "api-keys"] as const;

export async function listApiKeys(): Promise<ApiKey[]> {
  const { data, error, response } = await api.GET("/api/me/api-keys");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.apiKeys;
}

export function useApiKeys() {
  return useQuery({
    queryKey: apiKeysQueryKey,
    queryFn: listApiKeys,
    retry: false,
  });
}

export async function createApiKey(name: string): Promise<CreatedApiKey> {
  const { data, error, response } = await api.POST("/api/me/api-keys", {
    body: { name },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export async function deleteApiKey(id: string): Promise<void> {
  const { error, response } = await api.DELETE("/api/me/api-keys/{keyId}", {
    params: { path: { keyId: id } },
  });
  if (!response.ok) throw toApiError(response.status, error);
}

function dropKey(
  current: ApiKey[] | undefined,
  id: string,
): ApiKey[] | undefined {
  return current?.filter((key) => key.id !== id);
}

function dropCreatedSecrets(queryClient: QueryClient) {
  const cache = queryClient.getMutationCache();
  for (const mutation of [...cache.getAll()]) {
    const data = mutation.state.data;
    if (data && typeof data === "object" && "secret" in data) {
      cache.remove(mutation);
    }
  }
}

export function useCreateApiKey() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createApiKey,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey });
      // Success data is written after this callback returns, so wait a tick
      // before dropping the secret from the mutation cache.
      setTimeout(() => dropCreatedSecrets(queryClient), 0);
    },
  });
}

export function useDeleteApiKey() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: deleteApiKey,
    onSuccess: (_result, id) => {
      queryClient.setQueryData<ApiKey[]>(apiKeysQueryKey, (current) =>
        dropKey(current, id),
      );
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey });
    },
    onError: (error, id) => {
      if (!(error instanceof ApiError) || error.status !== 404) return;
      queryClient.setQueryData<ApiKey[]>(apiKeysQueryKey, (current) =>
        dropKey(current, id),
      );
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey });
    },
  });
}
