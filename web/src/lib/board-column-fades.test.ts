import { describe, expect, it } from "vitest";
import { columnFades } from "./board-column-fades";

describe("columnFades", () => {
  it("hides both fades when every card fits", () => {
    expect(columnFades(0, 400, 400)).toEqual({ top: false, bottom: false });
  });

  it("shows only the bottom fade at the top of an overflowing list", () => {
    expect(columnFades(0, 400, 900)).toEqual({ top: false, bottom: true });
  });

  it("shows both fades in the middle of an overflowing list", () => {
    expect(columnFades(120, 400, 900)).toEqual({ top: true, bottom: true });
  });

  it("shows only the top fade at the bottom of an overflowing list", () => {
    expect(columnFades(500, 400, 900)).toEqual({ top: true, bottom: false });
  });
});
