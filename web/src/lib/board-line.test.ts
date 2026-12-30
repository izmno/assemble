import { describe, expect, it } from "vitest";
import type { Item, Line, Station } from "@/lib/api/types";
import {
  activeCardCount,
  awaitingReviewCount,
  inboxBoardChoice,
  itemsForBoardChoice,
  lineAfterEmptyProject,
  resolveBoardLineChoice,
  switcherTabLabel,
} from "./board-line";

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

function item(
  id: string,
  extra: Partial<Item> & { stationId?: string | null } = {},
): Item {
  return {
    id,
    title: id,
    description: null,
    source: null,
    createdBy: "Ada Lovelace",
    createdAt,
    project: null,
    status: "in_progress",
    ...extra,
  };
}

const stations = [
  station("input", "Input", 1, mainLine.id),
  station("build", "Build", 1, groundLine.id),
  station("release", "Release", 2, groundLine.id),
];

describe("board line helpers", () => {
  it("counts unfinished cards and items awaiting review", () => {
    const rows = [
      item("a"),
      item("b", { status: "awaiting_review" }),
      item("c", { status: "done" }),
      item("d", { status: "rejected" }),
    ];
    expect(activeCardCount(rows)).toBe(3);
    expect(awaitingReviewCount(rows)).toBe(1);
    expect(switcherTabLabel("Inbox", 2)).toBe("Inbox 2");
    expect(switcherTabLabel("Main line", 3, 1)).toBe(
      "Main line 3 (1 to review)",
    );
  });

  it("places items on Inbox or the line of their station", () => {
    const rows = [
      item("inbox", { stationId: null }),
      item("main", { stationId: "input" }),
      item("ground", { stationId: "build" }),
    ];
    expect(
      itemsForBoardChoice(rows, stations, [mainLine, groundLine], "inbox").map(
        (row) => row.id,
      ),
    ).toEqual(["inbox"]);
    expect(
      itemsForBoardChoice(
        rows,
        stations,
        [mainLine, groundLine],
        groundLine.id,
      ).map((row) => row.id),
    ).toEqual(["ground"]);
  });

  it("opens a station deep link on that station's line", () => {
    expect(
      resolveBoardLineChoice({
        stationId: "build",
        stations,
        lines: [mainLine, groundLine],
      }),
    ).toEqual({ choice: groundLine.id, unknown: false });
  });

  it("uses the stored choice, then the first line, and flags an unknown URL", () => {
    expect(
      resolveBoardLineChoice({
        storedLine: groundLine.id,
        stations,
        lines: [mainLine, groundLine],
      }).choice,
    ).toBe(groundLine.id);
    expect(
      resolveBoardLineChoice({
        stations,
        lines: [mainLine, groundLine],
      }).choice,
    ).toBe(mainLine.id);
    expect(
      resolveBoardLineChoice({
        urlLine: "missing",
        stations,
        lines: [mainLine, groundLine],
      }),
    ).toEqual({ choice: mainLine.id, unknown: true });
  });

  it("moves to the first line with cards, then Inbox, or stays put", () => {
    expect(
      lineAfterEmptyProject({
        current: mainLine.id,
        inboxCount: 0,
        lines: [
          { id: mainLine.id, count: 0 },
          { id: groundLine.id, count: 2 },
        ],
      }),
    ).toBe(groundLine.id);
    expect(
      lineAfterEmptyProject({
        current: mainLine.id,
        inboxCount: 1,
        lines: [
          { id: mainLine.id, count: 0 },
          { id: groundLine.id, count: 0 },
        ],
      }),
    ).toBe(inboxBoardChoice);
    expect(
      lineAfterEmptyProject({
        current: mainLine.id,
        inboxCount: 0,
        lines: [
          { id: mainLine.id, count: 0 },
          { id: groundLine.id, count: 0 },
        ],
      }),
    ).toBe(mainLine.id);
  });
});
