import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { toApiError } from "./errors";
import type { LineList } from "./types";

export const linesQueryKey = ["lines"] as const;

export async function listLines(): Promise<LineList> {
  const { data, error, response } = await api.GET("/api/lines");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function linesQueryOptions() {
  return queryOptions({
    queryKey: linesQueryKey,
    queryFn: listLines,
    retry: false,
  });
}

export function useLines() {
  return useQuery(linesQueryOptions());
}
