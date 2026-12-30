import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { agentsQueryKey } from "./agents";
import { api, csrfHeader } from "./client";
import { toApiError } from "./errors";
import { linesQueryKey } from "./lines";
import type {
  ConfigRevisionList,
  LineList,
  Station,
  StationConfig,
  StationConfigUpdate,
  StationList,
} from "./types";

export const stationsQueryKey = ["stations"] as const;
export const allStationsQueryKey = ["stations", "all"] as const;

export function lineStationsQueryKey(lineId: string) {
  return ["stations", "of-line", lineId] as const;
}

function isStationListKey(queryKey: readonly unknown[]) {
  if (queryKey[0] !== "stations") return false;
  if (queryKey.length === 1) return true;
  if (queryKey.length === 2 && queryKey[1] === "all") return true;
  return queryKey.length === 3 && queryKey[1] === "of-line";
}

function mapStationLists(
  queryClient: ReturnType<typeof useQueryClient>,
  update: (
    current: StationList | undefined,
    key: readonly unknown[],
  ) => StationList | undefined,
) {
  const entries = queryClient.getQueriesData<StationList>({
    predicate: (query) => isStationListKey(query.queryKey),
  });
  for (const [key, current] of entries) {
    queryClient.setQueryData<StationList>(key, update(current, key));
  }
}

function firstLineId(queryClient: ReturnType<typeof useQueryClient>) {
  return queryClient.getQueryData<LineList>(linesQueryKey)?.lines[0]?.id;
}

function listBelongsToLine(
  current: StationList | undefined,
  key: readonly unknown[],
  lineId: string | undefined,
  firstId: string | undefined,
) {
  if (key.length === 3 && key[1] === "of-line") return key[2] === lineId;
  if (key.length === 2 && key[1] === "all") return true;
  if (!lineId || !firstId) {
    const cached = current?.stations[0]?.lineId;
    return !cached || cached === lineId;
  }
  return lineId === firstId;
}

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

export function useStations(enabled = true) {
  return useQuery({ ...stationsQueryOptions(), enabled });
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

export function lineStationsQueryOptions(lineId: string) {
  return queryOptions({
    queryKey: lineStationsQueryKey(lineId),
    queryFn: () => listStations(lineId),
    retry: false,
  });
}

export function useStationsForLine(lineId: string | null, enabled = true) {
  return useQuery({
    ...lineStationsQueryOptions(lineId ?? ""),
    enabled: enabled && Boolean(lineId),
  });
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
  mapStationLists(queryClient, (current) => replace(current));
}

export type CreateStationInput = {
  name: string;
  artifact: string;
  position: number;
  wipLimit?: number | null;
  lineId?: string;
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
      const firstId = firstLineId(queryClient);
      const lineId = created.lineId ?? firstId;
      mapStationLists(queryClient, (current, key) => {
        if (!listBelongsToLine(current, key, lineId, firstId)) return current;
        return placeStation(current, created);
      });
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
  void queryClient.invalidateQueries({
    predicate: (query) => isStationListKey(query.queryKey),
  });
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
      await queryClient.cancelQueries({
        predicate: (query) => isStationListKey(query.queryKey),
      });
      const previous = queryClient.getQueriesData<StationList>({
        predicate: (query) => isStationListKey(query.queryKey),
      });
      mapStationLists(queryClient, (current) => {
        if (!current?.stations.some((station) => station.id === id)) {
          return current;
        }
        return moveStation(current, id, position);
      });
      return { previous };
    },
    onError: (_error, _variables, context) => {
      if (!context?.previous) return;
      for (const [key, data] of context.previous) {
        queryClient.setQueryData(key, data);
      }
    },
    onSettled: (_result, _error, variables) => {
      void queryClient.invalidateQueries({
        predicate: (query) => isStationListKey(query.queryKey),
      });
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
      mapStationLists(queryClient, (current) => {
        if (!current?.stations.some((station) => station.id === id)) {
          return current;
        }
        return removeStation(current, id);
      });
      queryClient.removeQueries({ queryKey: stationConfigKey(id) });
      void queryClient.invalidateQueries({
        predicate: (query) => isStationListKey(query.queryKey),
      });
    },
  });
}
