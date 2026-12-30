import { type ItemStatus, statusOptions } from "@/components/status-chip";

export type ItemSearchParams = {
  q?: string;
  status?: string;
  stationId?: string;
  project?: string;
};

export type BoardSearchParams = ItemSearchParams & {
  line?: string;
};

function text(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

// parseStatuses keeps the known statuses of a comma-separated value, in
// the order the app lists them.
export function parseStatuses(value: unknown): ItemStatus[] {
  const wanted = new Set(
    typeof value === "string" ? value.split(",").map((s) => s.trim()) : [],
  );
  return statusOptions
    .map((option) => option.value)
    .filter((status) => wanted.has(status));
}

export function joinStatuses(statuses: string[]): string | undefined {
  return statuses.length > 0 ? statuses.join(",") : undefined;
}

export function parseItemSearch(
  search: Record<string, unknown>,
): ItemSearchParams {
  const project = text(search.project);
  return {
    q: text(search.q),
    status: joinStatuses(parseStatuses(search.status)),
    stationId: text(search.stationId),
    ...(project ? { project } : {}),
  };
}

export function parseBoardSearch(
  search: Record<string, unknown>,
): BoardSearchParams {
  const line = text(search.line);
  return {
    ...parseItemSearch(search),
    ...(line ? { line } : {}),
  };
}
