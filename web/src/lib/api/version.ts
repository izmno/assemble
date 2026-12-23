import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "./client";

export const versionQueryKey = ["version"] as const;

export async function getVersion(): Promise<string | null> {
  try {
    const { data, response } = await api.GET("/api/version");
    if (!response.ok || typeof data?.version !== "string") return null;
    return data.version;
  } catch {
    return null;
  }
}

export function versionQueryOptions() {
  return queryOptions({
    queryKey: versionQueryKey,
    queryFn: getVersion,
    retry: false,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
}

export function useVersion() {
  return useQuery(versionQueryOptions());
}
