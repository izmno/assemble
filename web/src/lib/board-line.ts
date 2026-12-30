import type { Item, Line, Station } from "@/lib/api/types";

export const rememberedBoardLineKey = "assemble.board.line";
export const inboxBoardChoice = "inbox";

export type BoardLineChoice = typeof inboxBoardChoice | string;

export function readRememberedBoardLine(): string | null {
  try {
    const stored = localStorage.getItem(rememberedBoardLineKey);
    return stored && stored.trim() !== "" ? stored : null;
  } catch {
    return null;
  }
}

export function rememberBoardLine(value: string) {
  try {
    localStorage.setItem(rememberedBoardLineKey, value);
  } catch {
    // Storage can be blocked. The choice still follows the URL.
  }
}

export function isKnownBoardChoice(
  value: string | null | undefined,
  lines: Line[],
): value is BoardLineChoice {
  if (!value) return false;
  if (value === inboxBoardChoice) return true;
  return lines.some((line) => line.id === value);
}

export function lineIdForStation(
  stationId: string | undefined,
  stations: Station[],
  lines: Line[],
): BoardLineChoice | undefined {
  if (!stationId) return undefined;
  if (stationId === inboxBoardChoice) return inboxBoardChoice;
  const station = stations.find((row) => row.id === stationId);
  if (!station) return undefined;
  return station.lineId ?? lines[0]?.id;
}

export function resolveBoardLineChoice(options: {
  urlLine?: string;
  storedLine?: string | null;
  stationId?: string;
  stations: Station[];
  lines: Line[];
}): { choice: BoardLineChoice; unknown: boolean } {
  const { urlLine, storedLine, stationId, stations, lines } = options;
  const first = lines[0]?.id ?? inboxBoardChoice;
  if (urlLine && !isKnownBoardChoice(urlLine, lines)) {
    return { choice: first, unknown: true };
  }
  if (urlLine && isKnownBoardChoice(urlLine, lines)) {
    return { choice: urlLine, unknown: false };
  }
  const fromStation = lineIdForStation(stationId, stations, lines);
  if (fromStation && isKnownBoardChoice(fromStation, lines)) {
    return { choice: fromStation, unknown: false };
  }
  if (isKnownBoardChoice(storedLine, lines)) {
    return { choice: storedLine, unknown: false };
  }
  return { choice: first, unknown: false };
}

export function itemsForBoardChoice(
  items: Item[],
  stations: Station[],
  lines: Line[],
  choice: BoardLineChoice,
): Item[] {
  if (choice === inboxBoardChoice) {
    return items.filter((item) => item.stationId == null);
  }
  const ids = new Set(
    stations
      .filter((station) => (station.lineId ?? lines[0]?.id) === choice)
      .map((station) => station.id),
  );
  return items.filter(
    (item) => item.stationId != null && ids.has(item.stationId),
  );
}

// Only "done" is finished. Rejected cards count when the Board is showing them.
export function activeCardCount(items: readonly Item[]): number {
  return items.filter((item) => item.status !== "done").length;
}

export function awaitingReviewCount(items: readonly Item[]): number {
  return items.filter(
    (item) => (item.status ?? "in_progress") === "awaiting_review",
  ).length;
}

export function switcherTabLabel(
  name: string,
  cards: number,
  review = 0,
): string {
  if (review > 0) return `${name} ${cards} (${review} to review)`;
  return `${name} ${cards}`;
}

export function lineAfterEmptyProject(options: {
  current: BoardLineChoice;
  inboxCount: number;
  lines: { id: string; count: number }[];
}): BoardLineChoice {
  const currentCount =
    options.current === inboxBoardChoice
      ? options.inboxCount
      : (options.lines.find((line) => line.id === options.current)?.count ?? 0);
  if (currentCount > 0) return options.current;
  const firstWithCards = options.lines.find((line) => line.count > 0);
  if (firstWithCards) return firstWithCards.id;
  if (options.inboxCount > 0) return inboxBoardChoice;
  return options.current;
}
