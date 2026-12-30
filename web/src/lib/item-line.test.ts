import { describe, expect, it } from "vitest";
import type { Line, Project, Station } from "@/lib/api/types";
import { displayedLineId, listStationLabel, projectLineId } from "./item-line";

const createdAt = "2026-12-01T00:00:00.000Z";

const mainLine: Line = { id: "line-main", name: "Main line", createdAt };
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return { id, name, artifact: name, position, lineId, createdAt };
}

function project(id: string, name: string, lineId: string | null): Project {
  return { id, name, description: null, lineId, createdAt };
}

const stations = [
  station("spec", "Spec", 1, mainLine.id),
  station("build", "Build", 1, groundLine.id),
  station("release", "Release", 2, groundLine.id),
];
const projects = [
  project("groundwork", "Groundwork", groundLine.id),
  project("assemble", "Assemble", mainLine.id),
  project("plain", "Plain", null),
];
const lines = [mainLine, groundLine];

describe("item line helpers", () => {
  it("WEB-ITM-01 uses the station line, then the project line, then the first line", () => {
    expect(
      displayedLineId(
        { stationId: "build", project: { id: "assemble", name: "Assemble" } },
        stations,
        projects,
        lines,
      ),
    ).toBe(groundLine.id);
    expect(
      displayedLineId(
        {
          stationId: null,
          project: { id: "groundwork", name: "Groundwork" },
        },
        stations,
        projects,
        lines,
      ),
    ).toBe(groundLine.id);
    expect(
      displayedLineId(
        { stationId: null, project: { id: "plain", name: "Plain" } },
        stations,
        projects,
        lines,
      ),
    ).toBe(mainLine.id);
    expect(
      displayedLineId(
        { stationId: null, project: null },
        stations,
        projects,
        lines,
      ),
    ).toBe(mainLine.id);
  });

  it("WEB-ITM-02 keeps a stationed item on its station line after the project moves", () => {
    expect(
      displayedLineId(
        { stationId: "build", project: { id: "assemble", name: "Assemble" } },
        stations,
        projects,
        lines,
      ),
    ).toBe(groundLine.id);
  });

  it("WEB-ITM-05 prefixes station names only when more than one line exists", () => {
    const build = stations[1] as Station;
    expect(listStationLabel(build, [mainLine])).toBe("Build");
    expect(listStationLabel(build, lines)).toBe("Groundwork line, Build");
  });

  it("WEB-ITM-06 falls back to the first line when a project has no line", () => {
    expect(projectLineId("plain", projects, lines)).toBe(mainLine.id);
    expect(projectLineId(null, projects, lines)).toBe(mainLine.id);
    expect(projectLineId("groundwork", projects, lines)).toBe(groundLine.id);
  });
});
