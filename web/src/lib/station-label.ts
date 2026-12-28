import type { Line, Station } from "@/lib/api/types";

export function stationLineId(
  station: Station,
  lines: Line[],
): string | undefined {
  return station.lineId ?? lines[0]?.id;
}

export function stationsOnLine(
  stations: Station[],
  lineId: string | undefined,
): Station[] {
  return stations
    .filter((station) => {
      if (!lineId) return !station.lineId;
      return !station.lineId || station.lineId === lineId;
    })
    .sort((a, b) => a.position - b.position);
}

export function previousStationTakes(
  station: Station,
  stations: Station[],
  lines: Line[],
): string {
  const ordered = stationsOnLine(stations, stationLineId(station, lines));
  const index = ordered.findIndex((row) => row.id === station.id);
  const previous = index > 0 ? ordered[index - 1] : undefined;
  return previous ? previous.artifact : "Inbox item";
}

export function crossLineStationLabel(
  station: Station,
  currentLineId: string | undefined,
  lines: Line[],
): string {
  if (lines.length <= 1) return station.name;
  const lineId = stationLineId(station, lines);
  if (!lineId || !currentLineId || lineId === currentLineId) {
    return station.name;
  }
  const line = lines.find((row) => row.id === lineId);
  return line ? `${station.name} (${line.name})` : station.name;
}

export function compareStationsAcrossLines(
  a: Station,
  b: Station,
  lines: Line[],
): number {
  const order = new Map(lines.map((line, index) => [line.id, index]));
  const lineDiff =
    (order.get(stationLineId(a, lines) ?? "") ?? 0) -
    (order.get(stationLineId(b, lines) ?? "") ?? 0);
  if (lineDiff !== 0) return lineDiff;
  return a.position - b.position;
}
