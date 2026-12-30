import { useLines } from "@/lib/api/lines";
import { useProjects } from "@/lib/api/projects";
import { useAllStations } from "@/lib/api/stations";
import type { Item, Line, Project, Station } from "@/lib/api/types";
import { stationsOnLine } from "@/lib/station-label";

export function firstLineId(lines: Line[]): string | undefined {
  return lines[0]?.id;
}

export function projectLineId(
  projectId: string | null | undefined,
  projects: Project[],
  lines: Line[],
): string | undefined {
  const first = firstLineId(lines);
  if (!projectId) return first;
  const project = projects.find((row) => row.id === projectId);
  return project?.lineId ?? first;
}

// An item at a station stays on that station's line. An Inbox item uses its
// project's line, or the first line when the project has none.
export function displayedLineId(
  item: Pick<Item, "stationId" | "project">,
  stations: Station[],
  projects: Project[],
  lines: Line[],
): string | undefined {
  if (item.stationId) {
    const station = stations.find((row) => row.id === item.stationId);
    return station?.lineId ?? firstLineId(lines);
  }
  return projectLineId(item.project?.id, projects, lines);
}

export function listStationLabel(station: Station, lines: Line[]): string {
  if (lines.length <= 1) return station.name;
  const lineId = station.lineId ?? firstLineId(lines);
  const line = lines.find((row) => row.id === lineId);
  return line ? `${line.name}, ${station.name}` : station.name;
}

export function useItemStations(item: Pick<Item, "stationId" | "project">) {
  const linesQuery = useLines();
  const stationsQuery = useAllStations();
  const projectsQuery = useProjects();
  const lines = linesQuery.data?.lines ?? [];
  const allStations = stationsQuery.data?.stations ?? [];
  const projects = projectsQuery.data ?? [];
  const inboxNeedsProject = item.stationId == null && item.project != null;
  const lineId = displayedLineId(item, allStations, projects, lines);
  const stationsReady =
    stationsQuery.isSuccess &&
    (linesQuery.isSuccess || Boolean(lineId)) &&
    (!inboxNeedsProject || projectsQuery.isSuccess || projectsQuery.isError);
  const lineStations = stationsReady
    ? stationsOnLine(allStations, lineId ?? firstLineId(lines))
    : [];
  return {
    linesQuery,
    stationsQuery,
    projectsQuery,
    lines,
    allStations,
    lineStations,
    lineId,
    stationsReady,
  };
}
