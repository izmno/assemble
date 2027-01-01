import { describe, expect, it } from "vitest";
import type { Line, Station } from "@/lib/api/types";
import { displayedProjectLine, stationCountOnLine } from "./project-line";

const createdAt = "2026-12-01T00:00:00.000Z";
const mainLine: Line = { id: "line-main", name: "Main line", createdAt };
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

describe("project line helpers", () => {
  it("WEB-PRJ-01 uses the first line when the project line is unset", () => {
    expect(displayedProjectLine({ lineId: null }, [mainLine, groundLine])).toBe(
      mainLine,
    );
    expect(
      displayedProjectLine({ lineId: groundLine.id }, [mainLine, groundLine]),
    ).toBe(groundLine);
  });

  it("WEB-PRJ-02 counts stations on the chosen line", () => {
    const stations: Station[] = [
      {
        id: "spec",
        name: "Spec",
        artifact: "Spec",
        position: 1,
        lineId: mainLine.id,
        createdAt,
      },
    ];
    expect(stationCountOnLine(stations, mainLine.id, mainLine.id)).toBe(1);
    expect(stationCountOnLine(stations, groundLine.id, mainLine.id)).toBe(0);
  });
});
