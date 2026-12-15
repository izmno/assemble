import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ExactTime } from "@/components/exact-time";
import { formatExactTime } from "@/lib/format";

const at = "2026-12-11T23:30:00Z";

describe("formatExactTime", () => {
  it.each([
    [
      at,
      "Europe/Brussels",
      "Sat 12 Dec 2026, 00:30 (UTC+01:00) · 2026-12-11 23:30 UTC",
    ],
    [
      at,
      "Pacific/Honolulu",
      "Fri 11 Dec 2026, 13:30 (UTC-10:00) · 2026-12-11 23:30 UTC",
    ],
    [at, "UTC", "Fri 11 Dec 2026, 23:30 (UTC+00:00) · 2026-12-11 23:30 UTC"],
    [
      "2026-07-11T22:30:00Z",
      "Europe/Brussels",
      "Sun 12 Jul 2026, 00:30 (UTC+02:00) · 2026-07-11 22:30 UTC",
    ],
  ])("formats %s in %s", (value, zone, expected) => {
    expect(formatExactTime(value, zone)).toBe(expected);
  });

  it("returns null for an unparsable timestamp", () => {
    expect(formatExactTime("not a date")).toBeNull();
    const { container } = render(<ExactTime value="not a date" />);
    expect(container.querySelector("time")).toBeNull();
    expect(container.querySelector("[role='tooltip']")).toBeNull();
  });
});
