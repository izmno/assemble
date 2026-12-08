import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type { User } from "./types";

export const meQueryKey = ["me"] as const;

export async function getMe(): Promise<User | null> {
  const { data, error, response } = await api.GET("/api/me");
  if (response.status === 401) return null;
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function meQueryOptions() {
  return queryOptions({
    queryKey: meQueryKey,
    queryFn: getMe,
    retry: false,
    staleTime: 30_000,
  });
}

export function useMe() {
  return useQuery(meQueryOptions());
}

export async function updateMe(displayName: string): Promise<User> {
  const { data, error, response } = await api.PATCH("/api/me", {
    body: { displayName },
    params: { header: csrfHeader },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useUpdateDisplayName() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: updateMe,
    onMutate: async (displayName) => {
      await queryClient.cancelQueries({ queryKey: meQueryKey });
      const previous = queryClient.getQueryData<User | null>(meQueryKey);
      if (previous) {
        queryClient.setQueryData<User>(meQueryKey, {
          ...previous,
          displayName,
        });
      }
      return { previous };
    },
    onError: (error, _displayName, context) => {
      if (error instanceof ApiError && error.status === 401) return;
      if (context?.previous !== undefined) {
        queryClient.setQueryData(meQueryKey, context.previous);
      }
    },
    onSuccess: (user) => {
      queryClient.setQueryData(meQueryKey, user);
    },
  });
}

export async function logout(): Promise<void> {
  const { error, response } = await api.POST("/auth/logout", {
    params: { header: csrfHeader },
  });
  if (!response.ok) throw toApiError(response.status, error);
}

export function useLogout() {
  return useMutation({
    mutationFn: logout,
    onSuccess: () => {
      window.location.assign("/");
    },
  });
}
