import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Line, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";

const mainLine: Line = {
  id: "line-main",
  name: "Main line",
  createdAt,
};
const emptyLine: Line = {
  id: "line-empty",
  name: "Empty line",
  createdAt,
};
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

beforeEach(() => {
  setViewportWidth(1280);
});

afterEach(() => {
  cleanup();
  server.events.removeAllListeners();
});

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return { id, name, artifact: name, position, lineId, createdAt };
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
    stationId: extra.stationId,
    status: extra.status ?? "awaiting_review",
    statusChangedAt: extra.statusChangedAt ?? createdAt,
    number: extra.number ?? 1,
    ...extra,
  };
}

function seedArtifacts(items: MockItem[]) {
  db.artifacts = Object.fromEntries(
    items
      .filter((row) => row.stationId)
      .map((row) => [
        row.id,
        [
          {
            version: 1,
            stationId: row.stationId as string,
            type: "text",
            status: "current",
            content: "Draft",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt,
          },
        ],
      ]),
  );
}

function seedThreeLines(items: MockItem[]) {
  db.authenticated = true;
  db.lines = [mainLine, emptyLine, groundLine];
  db.stations = [
    station("proposal", "Change proposal", 1, mainLine.id),
    station("spec", "Spec", 2, mainLine.id),
    station("idle", "Idle", 1, emptyLine.id),
    station("build", "Build", 1, groundLine.id),
  ];
  db.items = items;
  db.messages = {};
  seedArtifacts(items);
}

function seedOneLine(items: MockItem[]) {
  db.authenticated = true;
  db.lines = [mainLine];
  db.stations = [
    station("proposal", "Change proposal", 1, mainLine.id),
    station("spec", "Spec", 2, mainLine.id),
  ];
  db.items = items;
  db.messages = {};
  seedArtifacts(items);
}

function recordApiCalls() {
  const urls: string[] = [];
  server.events.on("request:start", ({ request }) => {
    urls.push(request.url);
  });
  return urls;
}

describe("review page across lines", () => {
  it("WEB-REV-01 fetches every line and station, orders lines, and omits empty lines", async () => {
    const urls = recordApiCalls();
    seedThreeLines([
      item("i110", "Proposal wait", {
        number: 110,
        stationId: "proposal",
      }),
      item("i108", "Spec wait", { number: 108, stationId: "spec" }),
      item("i120", "Build wait", { number: 120, stationId: "build" }),
    ]);
    renderApp("/review");

    expect(
      await screen.findByText("3 items wait for a decision."),
    ).toBeInTheDocument();
    expect(urls.some((url) => url.includes("/api/lines"))).toBe(true);
    expect(
      urls.some(
        (url) =>
          url.includes("/api/stations") &&
          new URL(url).searchParams.get("lineId") === "all",
      ),
    ).toBe(true);

    const lineHeadings = screen
      .getAllByRole("heading", { level: 2 })
      .map((heading) => heading.textContent);
    expect(lineHeadings).toEqual(["Main line", "Groundwork line"]);
    expect(
      screen.queryByRole("heading", { name: "Empty line" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Main line" })).toHaveClass(
      "uppercase",
    );

    const main = screen.getByRole("region", { name: "Main line" });
    const ground = screen.getByRole("region", { name: "Groundwork line" });
    expect(
      within(main)
        .getAllByRole("heading", { level: 3 })
        .map((heading) => heading.textContent),
    ).toEqual(["Change proposal 1 waiting", "Spec 1 waiting"]);
    expect(
      within(ground).getByRole("heading", { name: "Build 1 waiting" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /#110 Proposal wait/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /#108 Spec wait/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /#120 Build wait/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Review (3)" }),
    ).toBeInTheDocument();
  });

  it("WEB-REV-02 puts an unknown station last under Not on a line and matches the menu count", async () => {
    seedThreeLines([
      item("i110", "Proposal wait", {
        number: 110,
        stationId: "proposal",
      }),
      item("i108", "Spec wait", { number: 108, stationId: "spec" }),
      item("orphan", "Orphan wait", {
        number: 99,
        stationId: "missing-station",
      }),
    ]);
    renderApp("/review");

    expect(
      await screen.findByText("3 items wait for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Review (3)" }),
    ).toBeInTheDocument();

    const headings = screen
      .getAllByRole("heading")
      .map((heading) => heading.textContent);
    expect(headings.indexOf("Main line")).toBeGreaterThan(-1);
    expect(headings.indexOf("Not on a line 1 waiting")).toBeGreaterThan(
      headings.indexOf("Main line"),
    );
    expect(
      screen.queryByRole("heading", { name: "Groundwork line" }),
    ).not.toBeInTheDocument();

    const orphan = screen.getByRole("region", {
      name: "Not on a line 1 waiting",
    });
    expect(
      within(orphan).getByRole("link", { name: /#99 Orphan wait/ }),
    ).toHaveAttribute("href", "/items/orphan");
    const main = screen.getByRole("region", { name: "Main line" });
    expect(
      within(main).getByRole("link", { name: /#110 Proposal wait/ }),
    ).toBeInTheDocument();
    expect(
      within(main).getByRole("link", { name: /#108 Spec wait/ }),
    ).toBeInTheDocument();
  });

  it("WEB-REV-03 reviews items in line-then-station order", async () => {
    seedThreeLines([
      item("i120", "Build wait", { number: 120, stationId: "build" }),
      item("i108", "Spec wait", { number: 108, stationId: "spec" }),
      item("i110", "Proposal wait", {
        number: 110,
        stationId: "proposal",
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await user.click(
      await screen.findByRole("button", { name: "Review all 3" }),
    );

    expect(
      await screen.findByRole("heading", { name: /Proposal wait/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/i110");
    expect(screen.getByText("Reviewing 1 of 3")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", { name: /Spec wait/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/i108");
    expect(screen.getByText("Reviewing 2 of 3")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", { name: /Build wait/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/i120");
    expect(screen.getByText("Reviewing 3 of 3")).toBeInTheDocument();
  });

  it("WEB-REV-04 keeps the single-line Review page without a line heading", async () => {
    seedOneLine([
      item("i110", "Proposal wait", {
        number: 110,
        stationId: "proposal",
      }),
      item("i108", "Spec wait", { number: 108, stationId: "spec" }),
      item("busy", "Still building", {
        number: 7,
        stationId: "spec",
        status: "in_progress",
      }),
    ]);
    renderApp("/review");

    expect(
      await screen.findByText("2 items wait for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Main line" }),
    ).not.toBeInTheDocument();
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((heading) => heading.textContent),
    ).toEqual(["Change proposal 1 waiting", "Spec 1 waiting"]);

    const proposal = screen.getByRole("region", {
      name: "Change proposal 1 waiting",
    });
    const spec = screen.getByRole("region", { name: "Spec 1 waiting" });
    expect(
      within(proposal).getByRole("link", { name: /#110 Proposal wait/ }),
    ).toHaveAttribute("href", "/items/i110");
    expect(
      within(spec).getByRole("link", { name: /#108 Spec wait/ }),
    ).toHaveAttribute("href", "/items/i108");
    expect(screen.queryByText("Still building")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Review all 2" }),
    ).toBeInTheDocument();
    expect(
      within(proposal).getByRole("button", { name: "Review 1" }),
    ).toBeInTheDocument();
  });

  it("WEB-REV-01 shows the load failure when lines cannot load", async () => {
    seedThreeLines([
      item("i110", "Proposal wait", {
        number: 110,
        stationId: "proposal",
      }),
    ]);
    server.use(
      http.get("/api/lines", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/review");
    expect(
      await screen.findByText(
        "Could not load the items that wait for a decision.",
      ),
    ).toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Main line" }),
    ).toBeInTheDocument();
  });
});
