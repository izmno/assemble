import { describe, expect, it } from "vitest";
import type { Line } from "@/lib/api/types";
import {
  linePageSearchFor,
  parseLinePageSearch,
  resolveLinePageChoice,
} from "./line-page";

const createdAt = "2026-12-01T00:00:00.000Z";
const mainLine: Line = { id: "line-main", name: "Main line", createdAt };
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};
const lines = [mainLine, groundLine];

describe("line page choice", () => {
  it("WEB-LNS-05 reads the line named in the address", () => {
    expect(parseLinePageSearch({ line: " line-ground " })).toEqual({
      line: "line-ground",
    });
    expect(parseLinePageSearch({})).toEqual({});
  });

  it("WEB-LNS-05 keeps the line from the address", () => {
    expect(
      resolveLinePageChoice({
        urlLine: groundLine.id,
        storedLine: mainLine.id,
        lines,
      }),
    ).toEqual({ lineId: groundLine.id, unknown: false });
  });

  it("WEB-LNS-06 uses the last line looked at, else the first line", () => {
    expect(
      resolveLinePageChoice({
        storedLine: groundLine.id,
        lines,
      }),
    ).toEqual({ lineId: groundLine.id, unknown: false });
    expect(
      resolveLinePageChoice({
        storedLine: "missing",
        lines,
      }),
    ).toEqual({ lineId: mainLine.id, unknown: false });
    expect(resolveLinePageChoice({ lines })).toEqual({
      lineId: mainLine.id,
      unknown: false,
    });
  });

  it("WEB-LNS-07 reports an unknown line in the address", () => {
    expect(
      resolveLinePageChoice({
        urlLine: "9f9f",
        storedLine: groundLine.id,
        lines,
      }),
    ).toEqual({ lineId: mainLine.id, unknown: true });
  });

  it("WEB-LNS-02 omits the line from the address when only one line exists", () => {
    expect(linePageSearchFor(mainLine.id, 1)).toEqual({});
    expect(linePageSearchFor(groundLine.id, 2)).toEqual({
      line: groundLine.id,
    });
  });
});
