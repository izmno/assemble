import { describe, expect, it } from "vitest";
import { wipCount, wipFromLineCounts, wipState } from "@/lib/wip";

describe("wip helpers", () => {
  it("counts every item that is not done", () => {
    expect(
      wipCount([
        {},
        { status: undefined },
        { status: null },
        { status: "in_progress" },
        { status: "inspecting" },
        { status: "done" },
      ]),
    ).toBe(5);
    expect(wipCount([])).toBe(0);
  });

  it("sums open line counts and ignores done", () => {
    expect(
      wipFromLineCounts({
        in_progress: 1,
        changes_requested: 2,
        inspecting: 3,
        awaiting_review: 4,
        done: 9,
      }),
    ).toBe(10);
  });

  it("classifies a count against a limit", () => {
    expect(wipState(3, null)).toBe("none");
    expect(wipState(3, undefined)).toBe("none");
    expect(wipState(0, 1)).toBe("below");
    expect(wipState(2, 3)).toBe("below");
    expect(wipState(3, 3)).toBe("at");
    expect(wipState(4, 3)).toBe("over");
  });
});
