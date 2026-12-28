import { describe, expect, it } from "vitest";
import type { Line, Station } from "@/lib/api/types";
import {
  crossLineStationLabel,
  previousStationTakes,
  stationsOnLine,
} from "./station-label";

const createdAt = "2026-12-11T21:00:00.000Z";

const main: Line = {
  id: "line-main",
  name: "Main line",
  createdAt,
};
const ground: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

function station(
  id: string,
  name: string,
  artifact: string,
  position: number,
  lineId: string,
): Station {
  return {
    id,
    name,
    artifact,
    position,
    lineId,
    createdAt,
    wipLimit: null,
    worker: null,
  };
}

describe("station labels across lines", () => {
  it("computes Takes from the previous station on the same line", () => {
    const implementation = station(
      "impl",
      "Implementation",
      "implementation",
      1,
      main.id,
    );
    const spec = station("spec", "Spec", "spec", 2, main.id);
    const build = station("build", "Build", "build", 1, ground.id);
    const ship = station("ship", "Ship", "release", 2, ground.id);
    const rows = [implementation, spec, build, ship];
    expect(previousStationTakes(build, rows, [main, ground])).toBe(
      "Inbox item",
    );
    expect(previousStationTakes(ship, rows, [main, ground])).toBe("build");
    expect(previousStationTakes(spec, rows, [main, ground])).toBe(
      "implementation",
    );
  });

  it("keeps stations of one line in position order", () => {
    const rows = [
      station("ship", "Ship", "release", 2, ground.id),
      station("build", "Build", "build", 1, ground.id),
      station("spec", "Spec", "spec", 1, main.id),
    ];
    expect(stationsOnLine(rows, ground.id).map((row) => row.name)).toEqual([
      "Build",
      "Ship",
    ]);
  });

  it("qualifies a station on another line and leaves the current line bare", () => {
    const build = station("build", "Build", "build", 1, ground.id);
    const implementation = station(
      "impl",
      "Implementation",
      "implementation",
      1,
      main.id,
    );
    expect(crossLineStationLabel(build, ground.id, [main, ground])).toBe(
      "Build",
    );
    expect(
      crossLineStationLabel(implementation, ground.id, [main, ground]),
    ).toBe("Implementation (Main line)");
    expect(crossLineStationLabel(implementation, main.id, [main])).toBe(
      "Implementation",
    );
  });
});
