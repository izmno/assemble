import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Line, Project, Station } from "@/lib/api/types";
import { rememberedBoardLineKey } from "@/lib/board-line";
import { db, type MockItem } from "@/mocks/db";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const groundworkId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";

const mainLine: Line = {
  id: "line-main",
  name: "Main line",
  createdAt,
};
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-01-15T12:00:00.000Z"));
  setViewportWidth(1280);
});

afterEach(() => {
  vi.useRealTimers();
});

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
  wipLimit?: number,
): Station {
  return {
    id,
    name,
    artifact: name,
    position,
    lineId,
    createdAt,
    ...(wipLimit === undefined ? {} : { wipLimit }),
  };
}

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: extra.description ?? null,
    source: null,
    createdAt,
    status: extra.status ?? "in_progress",
    statusChangedAt: createdAt,
    ...extra,
  };
}

function project(id: string, name: string): Project {
  return { id, name, description: null, lineId: null, createdAt };
}

function seedTwoLines(items: MockItem[], stations?: Station[]) {
  db.authenticated = true;
  db.lines = [mainLine, groundLine];
  db.stations = stations ?? [
    station("input", "Input", 1, mainLine.id),
    station("spec", "Spec", 2, mainLine.id),
    station("build", "Build", 1, groundLine.id, 2),
    station("release", "Release", 2, groundLine.id),
  ];
  db.items = items;
}

function switcher() {
  return screen.getByRole("navigation", { name: "Lines" });
}

async function findSwitcher() {
  return screen.findByRole("navigation", { name: "Lines" }, { timeout: 3000 });
}

function headings() {
  return screen
    .getAllByRole("heading", { level: 2 })
    .map((heading) => heading.textContent);
}

const scenarioItems = [
  item("in-1", "Inbox one", { stationId: null }),
  item("in-2", "Inbox two", { stationId: null }),
  item("m-1", "Main one", { stationId: "input" }),
  item("m-2", "Main two", { stationId: "input" }),
  item("m-3", "Main review", {
    stationId: "spec",
    status: "awaiting_review",
  }),
  item("g-1", "Ground review", {
    stationId: "build",
    status: "awaiting_review",
  }),
];

describe("board lines", () => {
  it("WEB-BRD-01 shows the switcher with card and review counts", async () => {
    seedTwoLines(scenarioItems);
    const user = userEvent.setup();
    renderApp("/board");

    expect(await findSwitcher()).toBeVisible();
    expect(
      within(switcher()).getByRole("button", { name: "Inbox 2" }),
    ).toBeInTheDocument();
    expect(
      within(switcher()).getByRole("button", {
        name: "Main line 3 (1 to review)",
      }),
    ).toBeInTheDocument();
    expect(
      within(switcher()).getByRole("button", {
        name: "Groundwork line 1 (1 to review)",
      }),
    ).toBeInTheDocument();
    expect(headings()).toEqual(["Input - 2", "Spec - 1"]);
    expect(
      screen.queryByRole("heading", { name: /Inbox/ }),
    ).not.toBeInTheDocument();

    await user.click(
      within(switcher()).getByRole("button", {
        name: "Groundwork line 1 (1 to review)",
      }),
    );
    expect(
      await screen.findByRole("heading", { name: "Build 1 / 2" }),
    ).toBeInTheDocument();
    expect(headings()).toEqual(["Build 1 / 2", "Release - 0"]);
    expect(
      screen.queryByRole("heading", { name: /Input/ }),
    ).not.toBeInTheDocument();
  });

  it("WEB-BRD-01 hides the switcher when only one line exists", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    db.items = [
      item("in-1", "Inbox one", { stationId: null }),
      item("m-1", "Main one", { stationId: "input" }),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(headings()).toEqual(["Inbox - 1", "Input - 1"]);
    expect(
      screen.queryByRole("navigation", { name: "Lines" }),
    ).not.toBeInTheDocument();
  });

  it("WEB-BRD-01 keeps the switcher scrolling on a narrow viewport", async () => {
    setViewportWidth(375);
    seedTwoLines(scenarioItems);
    renderApp("/board");

    const nav = await findSwitcher();
    expect(nav).toHaveClass("overflow-x-auto", "min-w-0", "max-w-full");
  });

  it("WEB-BRD-02 updates switcher counts for search, status, project, and rejected", async () => {
    db.projects = [project(assembleId, "Assemble")];
    seedTwoLines([
      item("g-logs", "Collect logs", {
        stationId: "build",
        project: { id: assembleId, name: "Assemble" },
      }),
      item("m-other", "Ship it", { stationId: "input" }),
      item("m-wait", "Needs review", {
        stationId: "spec",
        status: "awaiting_review",
      }),
      item("m-rej", "Turned down", {
        stationId: "input",
        status: "rejected",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/board");
    await findSwitcher();

    await user.type(
      screen.getByRole("searchbox", { name: "Search items" }),
      "logs",
    );
    await waitFor(() => {
      expect(
        within(switcher()).getByRole("button", { name: "Groundwork line 1" }),
      ).toBeInTheDocument();
      expect(
        within(switcher()).getByRole("button", { name: "Main line 0" }),
      ).toBeInTheDocument();
    });

    await user.clear(screen.getByRole("searchbox", { name: "Search items" }));
    await waitFor(() => {
      expect(
        within(switcher()).getByRole("button", {
          name: "Main line 2 (1 to review)",
        }),
      ).toBeInTheDocument();
    });

    const chips = screen.getByRole("group", { name: "Status" });
    await user.click(
      within(chips).getByRole("button", { name: "Awaiting review" }),
    );
    await waitFor(() => {
      expect(
        within(switcher()).getByRole("button", {
          name: "Main line 1 (1 to review)",
        }),
      ).toBeInTheDocument();
    });
    expect(
      within(switcher()).getByRole("button", { name: "Groundwork line 0" }),
    ).toBeInTheDocument();

    await user.click(
      within(chips).getByRole("button", { name: "Awaiting review" }),
    );
    await user.selectOptions(screen.getByLabelText("Project"), assembleId);
    await waitFor(() => {
      expect(
        within(switcher()).getByRole("button", { name: "Groundwork line 1" }),
      ).toBeInTheDocument();
      expect(
        within(switcher()).getByRole("button", { name: "Main line 0" }),
      ).toBeInTheDocument();
    });

    await user.selectOptions(screen.getByLabelText("Project"), "all");
    await user.click(screen.getByRole("checkbox", { name: "Show rejected" }));
    await waitFor(() => {
      expect(
        within(switcher()).getByRole("button", {
          name: "Main line 3 (1 to review)",
        }),
      ).toBeInTheDocument();
    });
  });

  it("WEB-BRD-02 counts only the newest 200 matching items", async () => {
    const items = Array.from({ length: 201 }, (_, index) =>
      item(`n-${index}`, `Card ${index}`, {
        stationId: "input",
        createdAt: new Date(Date.UTC(2026, 0, 1, 0, index)).toISOString(),
      }),
    );
    seedTwoLines(items);
    renderApp("/board");

    expect(
      await screen.findByRole("button", { name: "Main line 200" }),
    ).toBeInTheDocument();
  });

  it("WEB-BRD-03 stores the choice in the URL and this browser", async () => {
    seedTwoLines(scenarioItems);
    const user = userEvent.setup();
    const first = renderApp("/board");
    await findSwitcher();
    await waitFor(() => {
      expect(first.router.state.location.search).toMatchObject({
        line: mainLine.id,
      });
    });

    await user.click(
      within(switcher()).getByRole("button", {
        name: "Groundwork line 1 (1 to review)",
      }),
    );
    await waitFor(() => {
      expect(first.router.state.location.search).toMatchObject({
        line: groundLine.id,
      });
    });
    expect(localStorage.getItem(rememberedBoardLineKey)).toBe(groundLine.id);
    first.unmount();

    const again = renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Build 1 / 2" }),
    ).toBeInTheDocument();
    expect(again.router.state.location.search).toMatchObject({
      line: groundLine.id,
    });
  });

  it("WEB-BRD-03 opens the first line when nothing is stored", async () => {
    seedTwoLines(scenarioItems);
    renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Input - 2" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Build/ }),
    ).not.toBeInTheDocument();
  });

  it("WEB-BRD-03 reports an unknown line and opens the first line", async () => {
    seedTwoLines(scenarioItems);
    const user = userEvent.setup();
    const { router } = renderApp("/board?line=nonexistent");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This line does not exist",
    );
    await user.click(
      screen.getByRole("button", { name: "Open the first line" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Input - 2" }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ line: mainLine.id });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("WEB-BRD-04 switches to the first line that has the chosen project's cards", async () => {
    db.projects = [project(groundworkId, "Groundwork")];
    seedTwoLines([
      item("m-1", "Main work", {
        stationId: "input",
        project: { id: assembleId, name: "Assemble" },
      }),
      item("g-1", "Ground one", {
        stationId: "build",
        project: { id: groundworkId, name: "Groundwork" },
      }),
      item("g-2", "Ground two", {
        stationId: "release",
        project: { id: groundworkId, name: "Groundwork" },
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp(`/board?line=${mainLine.id}`);
    await screen.findByRole("heading", { name: "Input - 1" });

    await user.selectOptions(screen.getByLabelText("Project"), groundworkId);
    expect(
      await screen.findByRole("heading", { name: "Build 1 / 2" }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({
      line: groundLine.id,
      project: groundworkId,
    });
  });

  it("WEB-BRD-04 switches to Inbox when only Inbox has the project's cards", async () => {
    db.projects = [project(groundworkId, "Groundwork")];
    seedTwoLines([
      item("in-1", "Inbox ground", {
        stationId: null,
        project: { id: groundworkId, name: "Groundwork" },
      }),
      item("m-1", "Main work", { stationId: "input" }),
    ]);
    const user = userEvent.setup();
    renderApp(`/board?line=${mainLine.id}`);
    await screen.findByRole("heading", { name: "Input - 1" });

    await user.selectOptions(screen.getByLabelText("Project"), groundworkId);
    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
  });

  it("WEB-BRD-04 stays on the current line when the project has no cards", async () => {
    db.projects = [project(groundworkId, "Groundwork")];
    seedTwoLines([item("m-1", "Main work", { stationId: "input" })]);
    const user = userEvent.setup();
    const { router } = renderApp(`/board?line=${mainLine.id}`);
    await screen.findByRole("heading", { name: "Input - 1" });

    await user.selectOptions(screen.getByLabelText("Project"), groundworkId);
    await waitFor(() => {
      expect(router.state.location.search).toMatchObject({
        project: groundworkId,
      });
    });
    expect(router.state.location.search).toMatchObject({ line: mainLine.id });
    expect(
      screen.getByRole("heading", { name: "Input - 0" }),
    ).toBeInTheDocument();
  });

  it("WEB-BRD-05 opens a station link on that line and shows every station after a switch", async () => {
    seedTwoLines(scenarioItems);
    const user = userEvent.setup();
    renderApp("/board?stationId=build");

    expect(
      await screen.findByRole("heading", { name: "Build 1 / 2" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Showing Build")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Release/ }),
    ).not.toBeInTheDocument();
    expect(
      within(switcher()).getByRole("button", {
        name: "Groundwork line 1 (1 to review)",
      }),
    ).toHaveAttribute("aria-pressed", "true");

    await user.click(
      within(switcher()).getByRole("button", {
        name: "Main line 3 (1 to review)",
      }),
    );
    expect(
      await screen.findByRole("heading", { name: "Input - 2" }),
    ).toBeInTheDocument();
    expect(headings()).toEqual(["Input - 2", "Spec - 1"]);
    expect(screen.queryByText("Showing Build")).not.toBeInTheDocument();
  });

  it("WEB-BRD-05 shows the empty-line notice", async () => {
    seedTwoLines(
      [item("in-1", "Inbox one", { stationId: null })],
      [station("input", "Input", 1, mainLine.id)],
    );
    const user = userEvent.setup();
    renderApp("/board");
    await findSwitcher();

    await user.click(
      within(switcher()).getByRole("button", { name: "Groundwork line 0" }),
    );
    expect(
      await screen.findByText(
        "Add a station on the Line to start moving items.",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-BRD-05 returns to the same line after column Review", async () => {
    seedTwoLines([
      item("g-1", "Ground review", {
        stationId: "build",
        status: "awaiting_review",
        number: 1,
      }),
    ]);
    db.artifacts = {
      "g-1": [
        {
          version: 1,
          stationId: "build",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    const user = userEvent.setup();
    const { router } = renderApp(`/board?line=${groundLine.id}`);
    await user.click(
      await screen.findByRole("button", { name: "Review 1 at Build" }),
    );
    await user.click(await screen.findByRole("button", { name: "Approve" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to the Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ line: groundLine.id });
    expect(
      screen.getByRole("heading", { name: "Build 0 / 2" }),
    ).toBeInTheDocument();
  });

  it("WEB-BRD-05 names a send-back station from another line", async () => {
    seedTwoLines([
      item("g-1", "Returned draft", {
        stationId: "build",
        status: "changes_requested",
      }),
    ]);
    db.sendBacks = [
      {
        itemId: "g-1",
        title: "Returned draft",
        status: "changes_requested",
        fromStationId: "release",
        toStationId: "build",
        at: createdAt,
      },
    ];
    renderApp(`/board?line=${groundLine.id}`);
    const card = await screen.findByRole("link", { name: /Returned draft/ });
    expect(await within(card).findByText("Sent back to")).toHaveClass(
      "sr-only",
    );
    expect(card).toHaveTextContent("Build");
  });

  it("WEB-BRD-06 keeps card order, WIP, and Add item on a later line", async () => {
    seedTwoLines([
      item("g-new", "Newer build", {
        stationId: "build",
        createdAt: "2026-01-15T11:00:00.000Z",
      }),
      item("g-old", "Older build", {
        stationId: "build",
        createdAt: "2026-01-14T12:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp(`/board?line=${groundLine.id}`);

    expect(
      await screen.findByRole("heading", { name: "Build 2 / 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "2 of 2 items, at the WIP limit" }),
    ).toBeInTheDocument();
    const cards = within(screen.getByRole("region", { name: "Build 2 / 2" }))
      .getAllByRole("link")
      .map((card) => card.textContent);
    expect(cards[0]).toContain("Newer build");
    expect(cards[1]).toContain("Older build");
    expect(
      screen.getByRole("button", { name: "Add item" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add item" }));
    expect(
      await screen.findByRole("dialog", { name: "Add item" }),
    ).toBeInTheDocument();
  });
});
