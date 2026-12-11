import { describe, expect, it } from "vitest";
import { formatRelativeTime } from "./relative-time";

describe("formatRelativeTime", () => {
  const now = new Date(2026, 11, 11, 15, 0, 0);

  it("says 2 min ago", () => {
    const then = new Date(2026, 11, 11, 14, 58, 0);
    expect(formatRelativeTime(then.toISOString(), now)).toBe("2 min ago");
  });

  it("says 1 min ago and just now", () => {
    expect(
      formatRelativeTime(new Date(2026, 11, 11, 14, 59, 0).toISOString(), now),
    ).toBe("1 min ago");
    expect(
      formatRelativeTime(new Date(2026, 11, 11, 14, 59, 30).toISOString(), now),
    ).toBe("just now");
  });

  it("says hours, yesterday, and days", () => {
    expect(
      formatRelativeTime(new Date(2026, 11, 11, 12, 0, 0).toISOString(), now),
    ).toBe("3 hr ago");
    expect(
      formatRelativeTime(new Date(2026, 11, 10, 18, 0, 0).toISOString(), now),
    ).toBe("yesterday");
    expect(
      formatRelativeTime(new Date(2026, 11, 8, 15, 0, 0).toISOString(), now),
    ).toBe("3 days ago");
  });

  it("returns an unparseable value unchanged", () => {
    expect(formatRelativeTime("not-a-date", now)).toBe("not-a-date");
  });
});
