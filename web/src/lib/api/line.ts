import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { toApiError } from "./errors";
import type { LineSummary, SendBackList } from "./types";

export function lineSummaryQueryKey(days: number, lineId?: string) {
  return ["line", "summary", lineId ?? "", days] as const;
}

export async function getLineSummary(
  days: number,
  lineId?: string,
): Promise<LineSummary> {
  const { data, error, response } = await api.GET("/api/line/summary", {
    params: {
      query: {
        days: String(days),
        ...(lineId ? { lineId } : {}),
      },
    },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useLineSummary(days: number, lineId?: string, enabled = true) {
  return useQuery({
    queryKey: lineSummaryQueryKey(days, lineId),
    queryFn: () => getLineSummary(days, lineId),
    retry: false,
    enabled,
    placeholderData: (previousData, previousQuery) => {
      if (!previousQuery) return undefined;
      const previousLine = previousQuery.queryKey[2];
      if (previousLine !== (lineId ?? "")) return undefined;
      return keepPreviousData(previousData);
    },
  });
}

export function lineSendBacksQueryKey(
  fromStationId: string,
  toStationId: string,
  days: number,
) {
  return ["line", "send-backs", fromStationId, toStationId, days] as const;
}

export async function getLineSendBacks({
  fromStationId,
  toStationId,
  days,
}: {
  fromStationId: string;
  toStationId: string;
  days: number;
}): Promise<SendBackList> {
  const { data, error, response } = await api.GET("/api/line/send-backs", {
    params: {
      query: {
        fromStationId,
        toStationId,
        days: String(days),
      },
    },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useLineSendBacks(
  input: { fromStationId: string; toStationId: string; days: number },
  enabled: boolean,
) {
  return useQuery({
    queryKey: lineSendBacksQueryKey(
      input.fromStationId,
      input.toStationId,
      input.days,
    ),
    queryFn: () => getLineSendBacks(input),
    retry: false,
    enabled,
  });
}
