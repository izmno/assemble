import type { Item, Line, Station } from "@/lib/api/types";

export type ReviewStationGroup = {
  station: Station;
  items: Item[];
};

export type ReviewLineGroup = {
  id: string;
  name: string;
  stations: ReviewStationGroup[];
};

export const notOnALineId = "not-on-a-line";
export const notOnALineName = "Not on a line";

const notOnALineStation: Station = {
  id: notOnALineId,
  name: notOnALineName,
  artifact: notOnALineName,
  position: Number.MAX_SAFE_INTEGER,
  createdAt: "",
};

export function waitingSince(
  item: Pick<Item, "statusChangedAt" | "createdAt">,
) {
  return item.statusChangedAt ?? item.createdAt;
}

export function itemInChosenProject(
  item: Pick<Item, "project">,
  chosen: string,
): boolean {
  if (chosen === "all") return true;
  if (chosen === "none") return item.project == null;
  return item.project?.id === chosen;
}

export function compareWaitingItems(a: Item, b: Item): number {
  const since = waitingSince(a).localeCompare(waitingSince(b));
  if (since !== 0) return since;
  return (a.number ?? 0) - (b.number ?? 0);
}

export function waitingItemsForProject(items: Item[], chosen: string): Item[] {
  return items.filter(
    (item) =>
      (item.status ?? "in_progress") === "awaiting_review" &&
      itemInChosenProject(item, chosen),
  );
}

export function itemMatchesWaitingQuery(
  item: Pick<Item, "title" | "description" | "number">,
  query: string,
): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const text = `${item.title}\n${item.description ?? ""}`.toLowerCase();
  return text.includes(q) || (/^\d+$/.test(q) && String(item.number) === q);
}

export function waitingNowItems(
  waiting: Item[],
  options: {
    startProject?: string;
    startStationId?: string;
    startQuery?: string;
    skippedItemIds: Iterable<string>;
  },
): Item[] {
  const skipped = new Set(options.skippedItemIds);
  const chosen = options.startProject ?? "all";
  return waiting.filter((item) => {
    if (skipped.has(item.id)) return false;
    if ((item.status ?? "in_progress") !== "awaiting_review") return false;
    if (
      options.startStationId &&
      options.startStationId !== notOnALineId &&
      item.stationId !== options.startStationId
    ) {
      return false;
    }
    if (!itemInChosenProject(item, chosen)) return false;
    if (
      options.startQuery &&
      !itemMatchesWaitingQuery(item, options.startQuery)
    ) {
      return false;
    }
    return true;
  });
}

export function waitingItemsInOtherProjects(
  items: Item[],
  chosen: string,
): Item[] {
  if (chosen === "all") return [];
  return items.filter(
    (item) =>
      (item.status ?? "in_progress") === "awaiting_review" &&
      !itemInChosenProject(item, chosen),
  );
}

export function groupWaitingByStation(
  items: Item[],
  stations: Station[],
  chosen: string,
): ReviewStationGroup[] {
  const waiting = waitingItemsForProject(items, chosen);
  return [...stations]
    .sort((a, b) => a.position - b.position)
    .map((station) => ({
      station,
      items: waiting
        .filter((item) => item.stationId === station.id)
        .sort(compareWaitingItems),
    }))
    .filter((group) => group.items.length > 0);
}

function stationBelongsToLine(
  station: Station,
  line: Line,
  lines: Line[],
): boolean {
  return (station.lineId ?? lines[0]?.id) === line.id;
}

function stationIsOnKnownLine(station: Station, lines: Line[]): boolean {
  const lineId = station.lineId ?? lines[0]?.id;
  return Boolean(lineId && lines.some((line) => line.id === lineId));
}

// Lines follow GET /api/lines (Line-page order). Stations inside a line
// follow ascending position. Waiting items whose station is missing, or
// whose station is not on a known line, collect at the end.
export function groupWaitingByLineAndStation(
  items: Item[],
  stations: Station[],
  lines: Line[],
  chosen: string,
): ReviewLineGroup[] {
  const waiting = waitingItemsForProject(items, chosen);
  const knownStations = new Map(
    stations.map((station) => [station.id, station]),
  );
  const groups: ReviewLineGroup[] = [];

  for (const line of lines) {
    const stationGroups = stations
      .filter((station) => stationBelongsToLine(station, line, lines))
      .sort((a, b) => a.position - b.position)
      .map((station) => ({
        station,
        items: waiting
          .filter((item) => item.stationId === station.id)
          .sort(compareWaitingItems),
      }))
      .filter((group) => group.items.length > 0);
    if (stationGroups.length > 0) {
      groups.push({
        id: line.id,
        name: line.name,
        stations: stationGroups,
      });
    }
  }

  const orphanItems = waiting
    .filter((item) => {
      if (item.stationId == null || item.stationId === "") return true;
      const station = knownStations.get(item.stationId);
      return !station || !stationIsOnKnownLine(station, lines);
    })
    .sort(compareWaitingItems);
  if (orphanItems.length > 0) {
    groups.push({
      id: notOnALineId,
      name: notOnALineName,
      stations: [{ station: notOnALineStation, items: orphanItems }],
    });
  }

  return groups;
}

export function flattenReviewLineGroups(
  groups: ReviewLineGroup[],
): ReviewStationGroup[] {
  return groups.flatMap((group) => group.stations);
}

export function reviewItemStationId(
  item: Pick<Item, "stationId">,
  groupStationId: string,
): string {
  if (typeof item.stationId === "string" && item.stationId !== "") {
    return item.stationId;
  }
  if (groupStationId === notOnALineId) return "";
  return groupStationId;
}

export function reviewNavLabel(count: number | undefined): string {
  if (count === undefined || count < 1) return "Review";
  return `Review (${count})`;
}

export function reviewMenuCount(count: number | undefined): string | null {
  if (count === undefined || count < 1) return null;
  return `${count} waiting`;
}

export function statusesHideWaiting(statuses: readonly string[]): boolean {
  return statuses.length > 0 && !statuses.includes("awaiting_review");
}

export function columnReviewLabel(count: number): string {
  return `Review ${count}`;
}

export function columnReviewName(count: number, columnName: string): string {
  return `Review ${count} at ${columnName}`;
}

export function waitingCountLine(count: number): string {
  if (count === 1) return "1 item waits for a decision.";
  return `${count} items wait for a decision.`;
}

export function otherProjectsLine(count: number): string {
  if (count === 1) return "1 item waits in other projects.";
  return `${count} items wait in other projects.`;
}
