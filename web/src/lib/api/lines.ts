import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type {
  CreateLineRequest,
  Line,
  LineList,
  UpdateLineRequest,
} from "./types";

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

export async function createLine(input: CreateLineRequest): Promise<Line> {
  try {
    const { data, error, response } = await api.POST("/api/lines", {
      body: input,
      params: { header: csrfHeader },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not add the line.");
  }
}

export async function updateLine(
  lineId: string,
  input: UpdateLineRequest,
): Promise<Line> {
  try {
    const { data, error, response } = await api.PATCH("/api/lines/{lineId}", {
      body: input,
      params: { header: csrfHeader, path: { lineId } },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not save the line.");
  }
}

function rememberLine(current: LineList | undefined, line: Line): LineList {
  const lines = current?.lines ?? [];
  const index = lines.findIndex((row) => row.id === line.id);
  if (index === -1) return { lines: [...lines, line] };
  return {
    lines: lines.map((row) => (row.id === line.id ? line : row)),
  };
}

export function useCreateLine() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createLine,
    onSuccess: (line) => {
      queryClient.setQueryData<LineList>(linesQueryKey, (current) =>
        rememberLine(current, line),
      );
      void queryClient.invalidateQueries({
        predicate: (query) => query.queryKey[0] === "stations",
      });
    },
  });
}

export function useUpdateLine() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      lineId,
      input,
    }: {
      lineId: string;
      input: UpdateLineRequest;
    }) => updateLine(lineId, input),
    onSuccess: (line) => {
      queryClient.setQueryData<LineList>(linesQueryKey, (current) =>
        rememberLine(current, line),
      );
    },
  });
}
