import { afterEach, describe, expect, it } from "vitest";
import { parseBoardSearch, parseItemSearch } from "@/lib/item-search";
import {
  addItemProjectDefault,
  apiProjectId,
  forgetRememberedProject,
  isKnownProjectFilter,
  parseProjectParam,
  readRememberedProject,
  rememberedIfKnown,
  rememberedProjectKey,
  rememberProjectFilter,
  sortProjectsByName,
} from "@/lib/project-filter";

const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const goblineryId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";

afterEach(() => {
  forgetRememberedProject();
});

describe("project filter helpers", () => {
  it("parses project from the item search params", () => {
    expect(parseItemSearch({ project: "none" })).toMatchObject({
      project: "none",
    });
    expect(parseBoardSearch({ line: "inbox" })).toMatchObject({
      line: "inbox",
    });
    expect(parseItemSearch({ project: "  " })).not.toHaveProperty("project");
    expect(parseProjectParam("all")).toBe("all");
  });

  it("maps all to an omitted API projectId", () => {
    expect(apiProjectId("all")).toBeUndefined();
    expect(apiProjectId("none")).toBe("none");
    expect(apiProjectId(goblineryId)).toBe(goblineryId);
  });

  it("orders projects by name and defaults Add item from the filter", () => {
    expect(
      sortProjectsByName([
        {
          id: goblineryId,
          name: "Goblinery",
          description: null,
          lineId: null,
          createdAt: "2026-12-01T00:00:00.000Z",
        },
        {
          id: assembleId,
          name: "Assemble",
          description: null,
          lineId: null,
          createdAt: "2026-12-01T00:00:00.000Z",
        },
      ]).map((project) => project.name),
    ).toEqual(["Assemble", "Goblinery"]);
    expect(addItemProjectDefault(goblineryId)).toBe(goblineryId);
    expect(addItemProjectDefault("all")).toBe("");
    expect(addItemProjectDefault("none")).toBe("");
  });

  it("remembers a menu choice and ignores storage failures", () => {
    rememberProjectFilter(goblineryId);
    expect(readRememberedProject()).toBe(goblineryId);
    expect(localStorage.getItem(rememberedProjectKey)).toBe(goblineryId);
    const original = localStorage.setItem.bind(localStorage);
    localStorage.setItem = () => {
      throw new Error("quota");
    };
    expect(() => rememberProjectFilter("all")).not.toThrow();
    localStorage.setItem = original;
  });

  it("falls back to all when the remembered project is gone", () => {
    rememberProjectFilter(goblineryId);
    expect(
      rememberedIfKnown([
        {
          id: assembleId,
          name: "Assemble",
          description: null,
          lineId: null,
          createdAt: "2026-12-01T00:00:00.000Z",
        },
      ]),
    ).toBe("all");
    expect(
      isKnownProjectFilter(goblineryId, [
        {
          id: assembleId,
          name: "Assemble",
          description: null,
          lineId: null,
          createdAt: "2026-12-01T00:00:00.000Z",
        },
      ]),
    ).toBe(false);
  });
});
