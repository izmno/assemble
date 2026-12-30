import { describe, expect, it } from "vitest";
import type { Item, Line, Station } from "@/lib/api/types";
import {
  columnReviewLabel,
  columnReviewName,
  compareWaitingItems,
  flattenReviewLineGroups,
  groupWaitingByLineAndStation,
  groupWaitingByStation,
  notOnALineId,
  notOnALineName,
  otherProjectsLine,
  reviewMenuLabel,
  reviewNavLabel,
  statusesHideWaiting,
  waitingCountLine,
  waitingItemsForProject,
  waitingItemsInOtherProjects,
  waitingNowItems,
  waitingSince,
} from "./review-queue";

const createdAt = "2026-12-01T00:00:00.000Z";

function item(
  id: string,
  extra: Partial<Item> & { number: number; title: string },
): Item {
  return {
    id,
    description: null,
    source: null,
    createdBy: "Ada Lovelace",
    createdAt,
    status: "awaiting_review",
    project: null,
    ...extra,
  };
}

function station(
  id: string,
  name: string,
  position: number,
  lineId?: string,
): Station {
  return { id, name, artifact: name, position, createdAt, lineId };
}

function line(id: string, name: string): Line {
  return { id, name, createdAt };
}

describe("review queue", () => {
  it("uses createdAt when statusChangedAt is missing", () => {
    expect(waitingSince({ createdAt, statusChangedAt: undefined })).toBe(
      createdAt,
    );
    expect(
      waitingSince({
        createdAt,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ).toBe("2026-12-02T00:00:00.000Z");
  });

  it("sorts oldest waiting-since first and ties by lower item number", () => {
    const older = item("a", {
      number: 9,
      title: "Older",
      statusChangedAt: "2026-12-01T00:00:00.000Z",
    });
    const newer = item("b", {
      number: 1,
      title: "Newer",
      statusChangedAt: "2026-12-03T00:00:00.000Z",
    });
    const tieHigh = item("c", {
      number: 8,
      title: "Tie high",
      statusChangedAt: "2026-12-02T00:00:00.000Z",
    });
    const tieLow = item("d", {
      number: 2,
      title: "Tie low",
      statusChangedAt: "2026-12-02T00:00:00.000Z",
    });
    expect(
      [newer, tieHigh, older, tieLow]
        .sort(compareWaitingItems)
        .map((row) => row.id),
    ).toEqual(["a", "d", "c", "b"]);
  });

  it("groups waiting items by station in line order and hides empty stations", () => {
    const spec = station("spec", "Spec", 2);
    const proposal = station("proposal", "Proposal", 1);
    const build = station("build", "Build", 3);
    const groups = groupWaitingByStation(
      [
        item("s2", {
          number: 2,
          title: "Later spec",
          stationId: "spec",
          statusChangedAt: "2026-12-04T00:00:00.000Z",
        }),
        item("s1", {
          number: 1,
          title: "Earlier spec",
          stationId: "spec",
          statusChangedAt: "2026-12-02T00:00:00.000Z",
        }),
        item("p1", {
          number: 3,
          title: "Proposal",
          stationId: "proposal",
        }),
      ],
      [spec, build, proposal],
      "all",
    );
    expect(groups.map((group) => group.station.name)).toEqual([
      "Proposal",
      "Spec",
    ]);
    expect(groups[1]?.items.map((row) => row.title)).toEqual([
      "Earlier spec",
      "Later spec",
    ]);
  });

  it("filters the chosen project in memory", () => {
    const items = [
      item("a", {
        number: 1,
        title: "A",
        project: { id: "proj-a", name: "A" },
      }),
      item("b", {
        number: 2,
        title: "B",
        project: { id: "proj-b", name: "B" },
      }),
      item("n", { number: 3, title: "None", project: null }),
    ];
    expect(
      waitingItemsForProject(items, "proj-a").map((row) => row.id),
    ).toEqual(["a"]);
    expect(waitingItemsForProject(items, "none").map((row) => row.id)).toEqual([
      "n",
    ]);
    expect(waitingItemsInOtherProjects(items, "proj-a")).toHaveLength(2);
    expect(waitingItemsInOtherProjects(items, "all")).toHaveLength(0);
  });

  it("formats nav and count copy", () => {
    expect(reviewNavLabel(undefined)).toBe("Review");
    expect(reviewNavLabel(0)).toBe("Review");
    expect(reviewNavLabel(17)).toBe("Review (17)");
    expect(reviewMenuLabel(undefined)).toBe("Review");
    expect(reviewMenuLabel(0)).toBe("Review");
    expect(reviewMenuLabel(17)).toBe("17 waiting");
    expect(waitingCountLine(1)).toBe("1 item waits for a decision.");
    expect(waitingCountLine(4)).toBe("4 items wait for a decision.");
    expect(otherProjectsLine(1)).toBe("1 item waits in other projects.");
    expect(otherProjectsLine(3)).toBe("3 items wait in other projects.");
  });

  it("keeps waiting-now items in the review station, project, and search", () => {
    const items = [
      item("skip", { number: 1, title: "Skipped spec", stationId: "spec" }),
      item("back", { number: 2, title: "Came back", stationId: "spec" }),
      item("other", {
        number: 3,
        title: "Other station",
        stationId: "build",
      }),
      item("proj", {
        number: 4,
        title: "Came back too",
        stationId: "spec",
        project: { id: "proj-a", name: "A" },
      }),
    ];
    expect(
      waitingNowItems(items, {
        startProject: "all",
        startStationId: "spec",
        skippedItemIds: ["skip"],
      }).map((row) => row.id),
    ).toEqual(["back", "proj"]);
    expect(
      waitingNowItems(items, {
        startProject: "proj-a",
        startQuery: "Came",
        skippedItemIds: ["skip"],
      }).map((row) => row.id),
    ).toEqual(["proj"]);
  });

  it("hides waiting items only when chosen statuses omit awaiting review", () => {
    expect(statusesHideWaiting([])).toBe(false);
    expect(statusesHideWaiting(["in_progress"])).toBe(true);
    expect(statusesHideWaiting(["awaiting_review"])).toBe(false);
    expect(statusesHideWaiting(["awaiting_review", "inspecting"])).toBe(false);
  });

  it("names a column review button with the station", () => {
    expect(columnReviewLabel(5)).toBe("Review 5");
    expect(columnReviewName(5, "Change proposal")).toBe(
      "Review 5 at Change proposal",
    );
  });

  it("WEB-REV-01 groups waiting items by line then station and omits empty lines", () => {
    const main = line("main", "Main line");
    const empty = line("empty", "Empty line");
    const ground = line("ground", "Groundwork line");
    const groups = groupWaitingByLineAndStation(
      [
        item("i110", {
          number: 110,
          title: "Proposal wait",
          stationId: "proposal",
        }),
        item("i108", {
          number: 108,
          title: "Spec wait",
          stationId: "spec",
        }),
        item("i120", {
          number: 120,
          title: "Build wait",
          stationId: "build",
        }),
      ],
      [
        station("spec", "Spec", 2, main.id),
        station("proposal", "Change proposal", 1, main.id),
        station("idle", "Idle", 1, empty.id),
        station("build", "Build", 1, ground.id),
      ],
      [main, empty, ground],
      "all",
    );
    expect(groups.map((group) => group.name)).toEqual([
      "Main line",
      "Groundwork line",
    ]);
    expect(groups[0]?.stations.map((row) => row.station.name)).toEqual([
      "Change proposal",
      "Spec",
    ]);
    expect(
      flattenReviewLineGroups(groups).flatMap((group) =>
        group.items.map((row) => row.number),
      ),
    ).toEqual([110, 108, 120]);
  });

  it("WEB-REV-02 places unknown stations last under Not on a line", () => {
    const main = line("main", "Main line");
    const groups = groupWaitingByLineAndStation(
      [
        item("a", { number: 1, title: "One", stationId: "proposal" }),
        item("b", { number: 2, title: "Two", stationId: "spec" }),
        item("orphan", {
          number: 3,
          title: "Orphan",
          stationId: "missing-station",
        }),
      ],
      [
        station("proposal", "Change proposal", 1, main.id),
        station("spec", "Spec", 2, main.id),
      ],
      [main],
      "all",
    );
    expect(groups.map((group) => group.name)).toEqual([
      "Main line",
      notOnALineName,
    ]);
    expect(groups[1]?.id).toBe(notOnALineId);
    expect(groups[1]?.stations[0]?.items.map((row) => row.id)).toEqual([
      "orphan",
    ]);
    expect(
      flattenReviewLineGroups(groups).reduce(
        (count, group) => count + group.items.length,
        0,
      ),
    ).toBe(3);
  });

  it("WEB-REV-03 flattens sequential review order as line then station", () => {
    const main = line("main", "Main line");
    const ground = line("ground", "Groundwork line");
    const groups = flattenReviewLineGroups(
      groupWaitingByLineAndStation(
        [
          item("i120", {
            number: 120,
            title: "Build wait",
            stationId: "build",
          }),
          item("i108", {
            number: 108,
            title: "Spec wait",
            stationId: "spec",
          }),
          item("i110", {
            number: 110,
            title: "Proposal wait",
            stationId: "proposal",
          }),
        ],
        [
          station("build", "Build", 1, ground.id),
          station("spec", "Spec", 2, main.id),
          station("proposal", "Change proposal", 1, main.id),
        ],
        [main, ground],
        "all",
      ),
    );
    expect(
      groups.flatMap((group) => group.items.map((row) => row.number)),
    ).toEqual([110, 108, 120]);
  });
});
