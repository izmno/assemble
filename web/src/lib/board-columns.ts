import type { Item, Station } from "@/lib/api/types";

export type BoardColumn = { station: Station; items: Item[] };

// buildColumns returns one column per station in line order. Items with no
// station, or a station that is not on the line, go in the first column.
export function buildColumns(
  stations: Station[],
  items: Item[],
): BoardColumn[] {
  if (stations.length === 0) return [];
  const ordered = [...stations].sort((a, b) => a.position - b.position);
  const columns: BoardColumn[] = ordered.map((station) => ({
    station,
    items: [],
  }));
  const first = columns[0];
  if (!first) return [];
  const byStation = new Map(
    columns.map((column) => [column.station.id, column]),
  );
  for (const item of items) {
    const stationId = item.stationId;
    const column = stationId == null ? undefined : byStation.get(stationId);
    (column ?? first).items.push(item);
  }
  return columns;
}
