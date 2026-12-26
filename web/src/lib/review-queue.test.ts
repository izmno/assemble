import { describe, expect, it } from "vitest";
import type { Item, Station } from "@/lib/api/types";
import {
  columnReviewLabel,
  columnReviewName,
  compareWaitingItems,
  groupWaitingByStation,
  otherProjectsLine,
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

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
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
});
