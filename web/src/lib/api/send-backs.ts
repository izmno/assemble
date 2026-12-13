import { useQuery } from "@tanstack/react-query";
import { formatDayMonth } from "@/lib/format";
import { api } from "./client";
import { toApiError } from "./errors";
import type { ItemSendBack, ItemSendBackList, Station } from "./types";

export function itemSendBacksQueryKey(itemId: string) {
  return ["items", itemId, "send-backs"] as const;
}

export async function getItemSendBacks(
  itemId: string,
): Promise<ItemSendBackList> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/send-backs",
    { params: { path: { itemId } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useItemSendBacks(itemId: string, enabled = true) {
  return useQuery({
    queryKey: itemSendBacksQueryKey(itemId),
    queryFn: () => getItemSendBacks(itemId),
    enabled,
    retry: false,
  });
}

// The earliest send-back whose target is before this version's station and
// whose time is not before the version was written.
export function outdatedSendBackLabel(
  sendBacks: ItemSendBack[],
  stations: Station[],
  version: { stationId: string; createdAt: string },
): string | null {
  const position = new Map(
    stations.map((station) => [station.id, station.position]),
  );
  const here = position.get(version.stationId);
  const created = Date.parse(version.createdAt);
  if (here === undefined || Number.isNaN(created)) return null;
  let best: ItemSendBack | null = null;
  for (const row of sendBacks) {
    const target = position.get(row.targetStationId);
    const at = Date.parse(row.at);
    if (
      target === undefined ||
      target >= here ||
      Number.isNaN(at) ||
      at < created
    ) {
      continue;
    }
    if (!best || at < Date.parse(best.at)) best = row;
  }
  if (!best) return null;
  const day = formatDayMonth(best.at);
  if (!day) return null;
  const source = stations.find(
    (station) => station.id === best.fromStationId,
  )?.name;
  return source ? `sent back from ${source} on ${day}` : `sent back on ${day}`;
}
