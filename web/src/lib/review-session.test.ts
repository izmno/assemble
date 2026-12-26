import { describe, expect, it } from "vitest";
import type { Item, Station } from "@/lib/api/types";
import {
  boardStartSearch,
  decisionMessage,
  firstTodoIndex,
  getReviewSession,
  nextTodoIndex,
  notifyReviewDecision,
  parseReviewPosition,
  patchItemDraft,
  resetReviewSession,
  resultLabel,
  reviewEntriesFromGroups,
  reviewHasUnsentText,
  reviewStartLocation,
  setReviewDecisionHandler,
  setReviewViewItem,
  startReviewSession,
  stillWaiting,
} from "./review-session";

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

describe("review session helpers", () => {
  it("builds a fixed list in station order", () => {
    const spec = station("spec", "Spec", 2);
    const proposal = station("proposal", "Proposal", 1);
    const entries = reviewEntriesFromGroups([
      {
        station: proposal,
        items: [
          item("p1", { number: 1, title: "Proposal", stationId: "proposal" }),
        ],
      },
      {
        station: spec,
        items: [
          item("s1", { number: 2, title: "Earlier spec", stationId: "spec" }),
          item("s2", { number: 3, title: "Later spec", stationId: "spec" }),
        ],
      },
    ]);
    expect(entries.map((entry) => entry.itemId)).toEqual(["p1", "s1", "s2"]);
    expect(
      reviewEntriesFromGroups(
        [
          {
            station: proposal,
            items: [
              item("p1", {
                number: 1,
                title: "Proposal",
                stationId: "proposal",
              }),
            ],
          },
          {
            station: spec,
            items: [
              item("s1", { number: 2, title: "Spec", stationId: "spec" }),
            ],
          },
        ],
        "spec",
      ).map((entry) => entry.itemId),
    ).toEqual(["s1"]);
  });

  it("finds the next to-do entry and wraps to the start", () => {
    const entries = [
      {
        itemId: "a",
        number: 1,
        title: "A",
        stationId: "spec",
        result: "skipped" as const,
      },
      {
        itemId: "b",
        number: 2,
        title: "B",
        stationId: "spec",
        result: "open" as const,
      },
      {
        itemId: "c",
        number: 3,
        title: "C",
        stationId: "spec",
        result: "approved" as const,
      },
    ];
    expect(firstTodoIndex(entries)).toBe(1);
    expect(nextTodoIndex(entries, 1)).toBeNull();
    expect(
      nextTodoIndex(
        [
          {
            itemId: "only",
            number: 1,
            title: "Only",
            stationId: "spec",
            result: "open",
          },
        ],
        0,
      ),
    ).toBeNull();
    expect(nextTodoIndex(entries, 2)).toBe(1);
    expect(nextTodoIndex(entries, 0)).toBe(1);
  });

  it("treats a moved or decided item as no longer waiting", () => {
    expect(
      stillWaiting({ status: "awaiting_review", stationId: "spec" }, "spec"),
    ).toBe(true);
    expect(
      stillWaiting({ status: "awaiting_review", stationId: "build" }, "spec"),
    ).toBe(false);
    expect(
      stillWaiting({ status: "changes_requested", stationId: "spec" }, "spec"),
    ).toBe(false);
  });

  it("formats decision messages, results, and review positions", () => {
    expect(decisionMessage(4, { kind: "approved", nextStation: "Build" })).toBe(
      "#4 approved. Moved to Build.",
    );
    expect(decisionMessage(4, { kind: "approved" })).toBe(
      "#4 approved. Item done.",
    );
    expect(decisionMessage(4, { kind: "changes_requested" })).toBe(
      "#4 changes requested.",
    );
    expect(decisionMessage(4, { kind: "sent_back", station: "Spec" })).toBe(
      "#4 sent back to Spec.",
    );
    expect(decisionMessage(4, { kind: "rejected" })).toBe("#4 rejected.");
    expect(
      resultLabel({
        itemId: "a",
        number: 1,
        title: "A",
        stationId: "spec",
        result: "skipped",
      }),
    ).toBe("Skipped");
    expect(parseReviewPosition(2)).toBe(2);
    expect(parseReviewPosition("3")).toBe(3);
    expect(parseReviewPosition("0")).toBeUndefined();
    expect(parseReviewPosition("1.5")).toBeUndefined();
  });

  it("detects unsent text in the running review", () => {
    resetReviewSession();
    startReviewSession([
      {
        itemId: "a",
        number: 1,
        title: "A",
        stationId: "spec",
        result: "open",
      },
    ]);
    expect(reviewHasUnsentText()).toBe(false);
    patchItemDraft("a", { composer: "Keep this" });
    expect(reviewHasUnsentText()).toBe(true);
    resetReviewSession();
  });

  it("notifies a decision only while that item is shown in the review view", () => {
    resetReviewSession();
    startReviewSession([
      {
        itemId: "a",
        number: 1,
        title: "A",
        stationId: "spec",
        result: "open",
      },
    ]);
    const seen: string[] = [];
    setReviewDecisionHandler((item) => {
      seen.push(item.id);
    });
    const decided = item("a", { number: 1, title: "A", stationId: "spec" });
    expect(notifyReviewDecision(decided, { kind: "approved" })).toBe(false);
    setReviewViewItem("a");
    expect(notifyReviewDecision(decided, { kind: "approved" })).toBe(true);
    expect(seen).toEqual(["a"]);
    setReviewDecisionHandler(null);
    resetReviewSession();
  });

  it("returns to the Review page unless the review started on the Board", () => {
    resetReviewSession();
    startReviewSession(
      [
        {
          itemId: "a",
          number: 1,
          title: "A",
          stationId: "spec",
          result: "open",
        },
      ],
      "proj-a",
    );
    expect(reviewStartLocation(getReviewSession())).toEqual({
      to: "/review",
      search: { project: "proj-a" },
    });
    startReviewSession(
      [
        {
          itemId: "a",
          number: 1,
          title: "A",
          stationId: "spec",
          result: "open",
        },
      ],
      "proj-a",
      {
        kind: "board",
        q: "login",
        project: "proj-a",
        status: "awaiting_review,inspecting",
        stationId: "spec",
      },
    );
    expect(getReviewSession()?.startPage).toEqual({
      kind: "board",
      q: "login",
      project: "proj-a",
      status: "awaiting_review,inspecting",
      stationId: "spec",
    });
    expect(reviewStartLocation(getReviewSession())).toEqual({
      to: "/board",
      search: {
        q: "login",
        project: "proj-a",
        status: "awaiting_review,inspecting",
        stationId: "spec",
      },
    });
    expect(
      boardStartSearch({
        kind: "board",
        q: "login",
        project: "all",
      }),
    ).toEqual({ q: "login", project: "all" });
    resetReviewSession();
  });
});
