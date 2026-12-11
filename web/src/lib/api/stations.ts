import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { toApiError } from "./errors";
import type {
  Station,
  StationConfig,
  StationConfigUpdate,
  StationList,
} from "./types";

export const stationsQueryKey = ["stations"] as const;

export async function listStations(): Promise<StationList> {
  const { data, error, response } = await api.GET("/api/stations");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function stationsQueryOptions() {
  return queryOptions({
    queryKey: stationsQueryKey,
    queryFn: listStations,
    retry: false,
  });
}

export function useStations() {
  return useQuery(stationsQueryOptions());
}

export type CreateStationInput = {
  name: string;
  artifact: string;
  position: number;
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

export function useStationConfig(id: string) {
  return useQuery({
    queryKey: stationConfigKey(id),
    queryFn: () => getStationConfig(id),
    retry: false,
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
