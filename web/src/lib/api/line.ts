import { useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { toApiError } from "./errors";
import type { LineSummary } from "./types";

export const lineSummaryQueryKey = ["line", "summary"] as const;

export async function getLineSummary(): Promise<LineSummary> {
  const { data, error, response } = await api.GET("/api/line/summary");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useLineSummary() {
  return useQuery({
    queryKey: lineSummaryQueryKey,
    queryFn: getLineSummary,
    retry: false,
  });
}
