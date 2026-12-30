import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Line, Project, Station } from "@/lib/api/types";
import { rememberedLinePageKey } from "@/lib/line-page";
import { db, type MockItem } from "@/mocks/db";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";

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

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return {
    id,
    name,
    artifact: name,
    position,
    lineId,
    createdAt,
  };
}

function project(id: string, name: string, lineId: string | null): Project {
  return { id, name, description: null, lineId, createdAt };
}

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt,
    status: extra.status ?? "in_progress",
    statusChangedAt: createdAt,
    stationId: extra.stationId ?? null,
    ...extra,
  };
}

function seedTwoLines() {
  db.authenticated = true;
  db.lines = [mainLine, groundLine];
  db.projects = [
    project("proj-main", "Main project", mainLine.id),
    project("proj-ground", "Ground project", groundLine.id),
  ];
  db.stations = [
    station("input", "Input", 1, mainLine.id),
    station("spec", "Spec", 2, mainLine.id),
    station("build", "Build", 1, groundLine.id),
    station("release", "Release", 2, groundLine.id),
  ];
  db.items = [
    item("g-wait-1", "Ground wait 1", {
      stationId: null,
      project: { id: "proj-ground", name: "Ground project" },
    }),
    item("g-wait-2", "Ground wait 2", {
      stationId: null,
      project: { id: "proj-ground", name: "Ground project" },
    }),
    item("m-wait-1", "Main wait 1", {
      stationId: null,
      project: { id: "proj-main", name: "Main project" },
    }),
    item("build-1", "Build work", { stationId: "build" }),
  ];
}

function stationNames() {
  return screen
    .getAllByRole("article")
    .map((card) => within(card).getByRole("heading", { level: 2 }).textContent);
}

async function openLineMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Lines" }));
  return screen.findByRole("menu");
}

describe("line page switching", () => {
  it("WEB-LNS-01 lists every line with the first line at the top and marks the chosen line", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    renderApp("/line");

    const menu = await openLineMenu(user);
    const items = within(menu).getAllByRole("menuitemradio");
    expect(items.map((item) => item.textContent)).toEqual([
      "Main line",
      "Groundwork line",
    ]);
    expect(items[0]).toHaveAttribute("aria-checked", "true");
    expect(items[1]).toHaveAttribute("aria-checked", "false");
  });

  it("WEB-LNS-02 hides the line menu when only one line exists", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    renderApp("/line");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Lines" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("article", { name: "Input" })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /^Add station$/ }),
    ).toBeInTheDocument();
  });

  it("WEB-LNS-03 shows the stations, inbox, counts, and send-backs of the chosen line", async () => {
    seedTwoLines();
    db.sendBacks = [
      {
        itemId: "build-1",
        title: "Build work",
        status: "in_progress",
        fromStationId: "release",
        toStationId: "build",
        at: new Date().toISOString(),
      },
    ];
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const menu = await openLineMenu(user);
    await user.click(
      within(menu).getByRole("menuitemradio", { name: "Groundwork line" }),
    );

    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    expect(stationNames()).toEqual(["Build", "Release"]);
    expect(screen.queryByRole("article", { name: "Input" })).toBeNull();
    expect(screen.getByText("2 waiting")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "1 building at Build" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", {
        name: "Release sent back to Build: 1 in the last 7 days",
      }),
    ).toBeInTheDocument();
  });

  it("WEB-LNS-04 adds a station to the chosen line and keeps moves on that line", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    renderApp(`/line?line=${groundLine.id}`);

    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^Add station$/ }));
    await user.type(await screen.findByLabelText("Name"), "Ship");
    await user.type(screen.getByLabelText("Artifact"), "Shipped");
    await user.click(screen.getByRole("button", { name: /^Add$/ }));

    expect(
      await screen.findByRole("article", { name: "Ship" }),
    ).toBeInTheDocument();
    expect(stationNames()).toEqual(["Build", "Release", "Ship"]);
    expect(db.stations.find((row) => row.name === "Ship")?.lineId).toBe(
      groundLine.id,
    );
    expect(
      db.stations
        .filter((row) => row.lineId === mainLine.id)
        .map((row) => row.name),
    ).toEqual(["Input", "Spec"]);

    await user.click(
      screen.getByRole("button", { name: "Actions for Release" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Move up" }));
    await waitFor(() =>
      expect(stationNames()).toEqual(["Release", "Build", "Ship"]),
    );
    expect(
      db.stations
        .filter((row) => row.lineId === mainLine.id)
        .sort((a, b) => a.position - b.position)
        .map((row) => row.name),
    ).toEqual(["Input", "Spec"]);
  });

  it("WEB-LNS-05 names the chosen line in the address", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        line: mainLine.id,
      }),
    );

    const menu = await openLineMenu(user);
    await user.click(
      within(menu).getByRole("menuitemradio", { name: "Groundwork line" }),
    );
    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({
      line: groundLine.id,
    });
  });

  it("WEB-LNS-05 shows the line named in the address", async () => {
    seedTwoLines();
    renderApp(`/line?line=${groundLine.id}`);
    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "Input" })).toBeNull();
  });

  it("WEB-LNS-06 opens the last line looked at, else the first line", async () => {
    seedTwoLines();
    localStorage.setItem(rememberedLinePageKey, groundLine.id);
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "Input" })).toBeNull();
  });

  it("WEB-LNS-06 falls back to the first line when the last line is gone", async () => {
    seedTwoLines();
    localStorage.setItem(rememberedLinePageKey, "missing-line");
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
  });

  it("WEB-LNS-07 says an unknown line does not exist and offers the first line", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    const { router } = renderApp(
      "/line?line=9f9f9f9f-9f9f-4f9f-8f9f-9f9f9f9f9f9f",
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This line does not exist",
    );
    await user.click(screen.getByRole("button", { name: "Open Main line" }));
    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ line: mainLine.id });
  });

  it("WEB-LNS-08 shows no stations yet on a chosen line without stations", async () => {
    db.authenticated = true;
    db.lines = [mainLine, groundLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    renderApp(`/line?line=${groundLine.id}`);

    expect(await screen.findByText(/No stations yet/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add your first station" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("WEB-LNS-09 opens the station's line from the link back", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    const { router } = renderApp("/line/build");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Build" }),
    ).toBeInTheDocument();
    const main = document.getElementById("main");
    expect(main).toBeInstanceOf(HTMLElement);
    await user.click(
      within(main as HTMLElement).getByRole("link", { name: "Line" }),
    );
    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "Input" })).toBeNull();
    expect(router.state.location.search).toMatchObject({
      line: groundLine.id,
    });
  });

  it("WEB-LNS-10 opens the one Inbox with items of every line", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    renderApp(`/line?line=${groundLine.id}`);

    expect(
      await screen.findByRole("article", { name: "Build" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: "Open Inbox" }));
    expect(await screen.findByText("Ground wait 1")).toBeInTheDocument();
    expect(screen.getByText("Ground wait 2")).toBeInTheDocument();
    expect(screen.getByText("Main wait 1")).toBeInTheDocument();
  });
});
