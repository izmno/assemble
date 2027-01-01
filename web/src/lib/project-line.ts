import type { Line, Project, Station } from "@/lib/api/types";

export function displayedProjectLine(
  project: Pick<Project, "lineId"> | undefined,
  lines: Line[],
): Line | undefined {
  const first = lines[0];
  if (!first) return undefined;
  if (!project?.lineId) return first;
  return lines.find((line) => line.id === project.lineId) ?? first;
}

export function stationCountOnLine(
  stations: Station[],
  lineId: string,
  firstLineId: string | undefined,
): number {
  return stations.filter(
    (station) => (station.lineId ?? firstLineId) === lineId,
  ).length;
}
