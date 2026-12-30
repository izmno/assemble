import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { agentsQueryKey } from "./agents";
import { api, csrfHeader } from "./client";
import { toApiError } from "./errors";
import type {
  ConfigRevisionList,
  Station,
  StationConfig,
  StationConfigUpdate,
  StationList,
} from "./types";

export const stationsQueryKey = ["stations"] as const;
export const allStationsQueryKey = ["stations", "all"] as const;

export async function listStations(lineId?: string): Promise<StationList> {
  const { data, error, response } = await api.GET("/api/stations", {
    params: lineId ? { query: { lineId } } : undefined,
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function stationsQueryOptions() {
  return queryOptions({
    queryKey: stationsQueryKey,
    queryFn: () => listStations(),
    retry: false,
  });
}

export function useStations() {
  return useQuery(stationsQueryOptions());
}

export function allStationsQueryOptions() {
  return queryOptions({
    queryKey: allStationsQueryKey,
    queryFn: () => listStations("all"),
    retry: false,
  });
}

export function useAllStations(enabled = true) {
  return useQuery({ ...allStationsQueryOptions(), enabled });
}

export function replaceStationInLists(
  queryClient: ReturnType<typeof useQueryClient>,
  saved: Station,
) {
  const replace = (current: StationList | undefined) => {
    if (!current) return current;
    return {
      stations: current.stations.map((row) =>
        row.id === saved.id ? saved : row,
      ),
    };
  };
  queryClient.setQueryData<StationList>(stationsQueryKey, replace);
  queryClient.setQueryData<StationList>(allStationsQueryKey, replace);
}

export type CreateStationInput = {
  name: string;
  artifact: string;
  position: number;
  wipLimit?: number | null;
};

export async function createStation(
  input: CreateStationInput,
): Promise<Station> {
  const { data, error, response } = await api.POST("/api/stations", {
    body: input,
    params: { header: csrfHeader },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

// placeStation inserts a created station and shifts later positions up by one
// so the cache matches the line the server just stored.
export function placeStation(
  current: StationList | undefined,
  created: Station,
): StationList {
  const stations = (current?.stations ?? []).map((station) =>
    station.position >= created.position
      ? { ...station, position: station.position + 1 }
      : station,
  );
  stations.push(created);
  stations.sort((a, b) => a.position - b.position);
  return { stations };
}

export function stationConfigKey(id: string) {
  return ["stations", id, "config"] as const;
}

export async function getStationConfig(id: string): Promise<StationConfig> {
  const { data, error, response } = await api.GET(
    "/api/stations/{stationId}/config",
    { params: { path: { stationId: id } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useStationConfig(id: string | null) {
  return useQuery({
    queryKey: stationConfigKey(id ?? ""),
    queryFn: () => getStationConfig(id ?? ""),
    enabled: Boolean(id),
    retry: false,
  });
}

export function stationConfigHistoryKey(id: string) {
  return ["stations", id, "config", "history"] as const;
}

export function stationConfigRevisionKey(id: string, revision: number) {
  return ["stations", id, "config", "revision", revision] as const;
}

export async function listConfigRevisions(
  id: string,
): Promise<ConfigRevisionList> {
  const { data, error, response } = await api.GET(
    "/api/stations/{stationId}/config/history",
    { params: { path: { stationId: id } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useConfigHistory(id: string) {
  return useQuery({
    queryKey: stationConfigHistoryKey(id),
    queryFn: () => listConfigRevisions(id),
    retry: false,
    staleTime: 0,
  });
}

export async function getConfigRevision(
  id: string,
  revision: number,
): Promise<StationConfig> {
  const { data, error, response } = await api.GET(
    "/api/stations/{stationId}/config/history/{revision}",
    { params: { path: { stationId: id, revision } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useConfigRevision(id: string, revision: number) {
  return useQuery({
    queryKey: stationConfigRevisionKey(id, revision),
    queryFn: () => getConfigRevision(id, revision),
    retry: false,
    staleTime: Infinity,
  });
}

export async function updateStationConfig(
  id: string,
  input: StationConfigUpdate,
): Promise<StationConfig> {
  const { data, error, response } = await api.PUT(
    "/api/stations/{stationId}/config",
    {
      params: { path: { stationId: id }, header: csrfHeader },
      body: input,
    },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useCreateStation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createStation,
    onSuccess: (created) => {
      queryClient.setQueryData<StationList>(stationsQueryKey, (current) =>
        placeStation(current, created),
      );
    },
  });
}

export type UpdateStationInput = {
  name?: string;
  artifact?: string;
  position?: number;
  wipLimit?: number | null;
  workerId?: string | null;
};

export async function patchStation(
  stationId: string,
  input: UpdateStationInput,
): Promise<Station> {
  return updateStation(stationId, input);
}

export function invalidateStationWorkerQueries(
  queryClient: ReturnType<typeof useQueryClient>,
  stationId: string,
) {
  void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
  void queryClient.invalidateQueries({ queryKey: stationConfigKey(stationId) });
  void queryClient.invalidateQueries({ queryKey: agentsQueryKey });
}

export async function updateStation(
  id: string,
  input: UpdateStationInput,
): Promise<Station> {
  const { data, error, response } = await api.PATCH(
    "/api/stations/{stationId}",
    {
      params: { path: { stationId: id }, header: csrfHeader },
      body: input,
    },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export async function deleteStation(id: string): Promise<void> {
  const { error, response } = await api.DELETE("/api/stations/{stationId}", {
    params: { path: { stationId: id }, header: csrfHeader },
  });
  if (!response.ok) throw toApiError(response.status, error);
}

// moveStation places one station at position and renumbers the line 1..N.
export function moveStation(
  current: StationList | undefined,
  id: string,
  position: number,
): StationList {
  const stations = (current?.stations ?? []).map((station) => ({ ...station }));
  const moving = stations.find((station) => station.id === id);
  if (
    !moving ||
    position < 1 ||
    position > stations.length ||
    moving.position === position
  ) {
    stations.sort((a, b) => a.position - b.position);
    return { stations };
  }
  const from = moving.position;
  for (const station of stations) {
    if (station.id === id) continue;
    const place = station.position;
    if (position > from && place > from && place <= position) {
      station.position = place - 1;
    } else if (position < from && place >= position && place < from) {
      station.position = place + 1;
    }
  }
  moving.position = position;
  stations.sort((a, b) => a.position - b.position);
  return { stations };
}

// removeStation drops one station and renumbers the rest 1..N-1.
export function removeStation(
  current: StationList | undefined,
  id: string,
): StationList {
  return {
    stations: (current?.stations ?? [])
      .filter((station) => station.id !== id)
      .sort((a, b) => a.position - b.position)
      .map((station, index) => ({ ...station, position: index + 1 })),
  };
}

export function useUpdateStation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateStationInput }) =>
      updateStation(id, input),
    onMutate: async ({ id, input }) => {
      const position = input.position;
      if (position === undefined) return;
      await queryClient.cancelQueries({ queryKey: stationsQueryKey });
      const previous = queryClient.getQueryData<StationList>(stationsQueryKey);
      queryClient.setQueryData<StationList>(stationsQueryKey, (current) =>
        moveStation(current, id, position),
      );
      return { previous };
    },
    onError: (_error, _variables, context) => {
      if (context?.previous !== undefined) {
        queryClient.setQueryData(stationsQueryKey, context.previous);
      }
    },
    onSettled: (_result, _error, variables) => {
      void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
      if (variables.input.workerId !== undefined) {
        invalidateStationWorkerQueries(queryClient, variables.id);
      }
    },
  });
}

export function usePatchStation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateStationInput }) =>
      patchStation(id, input),
    onSuccess: (_saved, { id }) => {
      invalidateStationWorkerQueries(queryClient, id);
    },
  });
}

export function useDeleteStation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: deleteStation,
    onSuccess: (_result, id) => {
      queryClient.setQueryData<StationList>(stationsQueryKey, (current) =>
        removeStation(current, id),
      );
      queryClient.removeQueries({ queryKey: stationConfigKey(id) });
      void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
    },
  });
}
