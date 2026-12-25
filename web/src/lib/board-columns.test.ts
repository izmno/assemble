import { describe, expect, it } from "vitest";
import type { Item, Station } from "@/lib/api/types";
import { buildColumns } from "./board-columns";

function station(id: string, name: string, position: number): Station {
  return {
    id,
    name,
    artifact: name,
    position,
    createdAt: "2026-01-01T00:00:00.000Z",
  };
}

function item(id: string, stationId?: string | null): Item {
  return {
    id,
    title: id,
    description: null,
    source: null,
    createdBy: "Ada Lovelace",
    createdAt: "2026-01-02T00:00:00.000Z",
    project: null,
    ...(stationId === undefined ? {} : { stationId }),
  };
}

describe("buildColumns", () => {
  it("returns no columns when the line has no stations", () => {
    expect(buildColumns([], [item("a", null)])).toEqual([]);
  });

  it("orders stations by position and keeps each column's item order", () => {
    const stations = [
      station("spec", "Spec", 3),
      station("input", "Input", 1),
      station("change", "Proposed change", 2),
    ];
    const items = [
      item("owned", "input"),
      item("loose", null),
      item("missing"),
      item("unknown", "not-on-the-line"),
      item("change-new", "change"),
      item("owned-older", "input"),
    ];
    const snapshot = {
      stations: stations.map((row) => ({ ...row })),
      items: items.map((row) => ({ ...row })),
    };

    const columns = buildColumns(stations, items);

    expect(columns.map((column) => column.station.name)).toEqual([
      "Input",
      "Proposed change",
      "Spec",
    ]);
    expect(columns.map((column) => column.items.map((row) => row.id))).toEqual([
      ["owned", "loose", "missing", "unknown", "owned-older"],
      ["change-new"],
      [],
    ]);
    expect(stations).toEqual(snapshot.stations);
    expect(items).toEqual(snapshot.items);
    expect(columns[0]?.items).not.toBe(items);
  });
});
