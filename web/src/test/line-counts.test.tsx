import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { lineSummaryQueryKey } from "@/lib/api/line";
import type { Station, StationConfig } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
}

function config(enabled: boolean): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: enabled ? 1 : 0,
    updatedAt: enabled ? createdAt : null,
  };
}

function item(id: string, stationId: string | null, status?: string): MockItem {
  return {
    id,
    title: id,
    description: null,
    source: null,
    createdAt,
    stationId,
    statusChangedAt: createdAt,
    ...(status === undefined ? {} : { status }),
  };
}

function many(
  prefix: string,
  stationId: string,
  status: string,
  count: number,
) {
  return Array.from({ length: count }, (_, index) =>
    item(`${prefix}-${index}`, stationId, status),
  );
}

function lineWithWork() {
  db.authenticated = true;
  db.stations = [station("spec", "Spec", 1), station("input", "Input", 2)];
  db.configs = { spec: config(true) };
  db.items = [
    ...many("build", "spec", "in_progress", 2),
    item("change", "spec", "changes_requested"),
    ...many("review", "spec", "awaiting_review", 3),
    ...many("done", "spec", "done", 7),
    item("input-build", "input", "in_progress"),
  ];
}

function summaryUrl(search = "") {
  return new URL(
    `/api/line/summary${search}`,
    window.location.origin,
  ).toString();
}

function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

describe("line counts", () => {
  it("shows builder counts and gates, and never shows done", async () => {
    lineWithWork();
    const user = userEvent.setup();
    renderApp("/line");

    const building = await screen.findByRole("link", {
      name: "Building at Spec: 2",
    });
    expect(building).toHaveAttribute("href", "/board?stationId=spec");
    expect(building).toHaveClass("focus-visible:outline-2");
    expect(within(building).getByText("B")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(screen.getByText("building 2")).toBeInTheDocument();
    expect(screen.getByText("+1 changes req.")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Changes requested at Input: 0" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/\+0 changes req/)).not.toBeInTheDocument();

    const inspecting = await screen.findByRole("link", {
      name: "Inspecting after Spec: 0",
    });
    expect(within(inspecting).getByText("I")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(inspecting).toHaveTextContent("0");
    expect(
      screen.queryByRole("link", { name: /Inspecting after Input/ }),
    ).not.toBeInTheDocument();
    const review = screen.getByRole("link", {
      name: "Awaiting review after Input: 0",
    });
    expect(within(review).getByText("H")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(review).toHaveTextContent("0");
    expect(
      screen.getByRole("link", { name: "Awaiting review after Spec: 3" }),
    ).toBeInTheDocument();

    const region = screen.getByRole("region", { name: "Assembly line" });
    expect(region).toHaveTextContent("building 2");
    expect(region.textContent).not.toMatch(/done/i);
    expect(region.textContent).not.toMatch(/\b7\b/);
    const specGate = screen.getByRole("link", {
      name: "Awaiting review after Spec: 3",
    });
    const inputCard = screen.getByRole("article", { name: "Input" });
    const addEnd = screen.getByRole("button", {
      name: "Add station at position 3",
    });
    expect(
      specGate.compareDocumentPosition(screen.getByText("→")) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      inputCard.compareDocumentPosition(review) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      review.compareDocumentPosition(addEnd) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    const list = screen.getByRole("list", { name: "Work on the line" });
    expect(list).toHaveClass("sr-only");
    expect(
      within(list)
        .getAllByRole("listitem")
        .map((entry) => entry.textContent),
    ).toEqual([
      "Spec: 2 building, 1 changes requested, 0 inspecting, 3 awaiting review",
      "Input: 1 building, 0 changes requested, 0 awaiting review",
    ]);

    for (const name of [
      "Building at Spec: 2",
      "Changes requested at Spec: 1",
      "Inspecting after Spec: 0",
      "Awaiting review after Input: 0",
    ]) {
      await user.click(screen.getByRole("link", { name }));
      expect(
        await screen.findByText(/Showing (Spec|Input)/),
      ).toBeInTheDocument();
      await user.click(screen.getByRole("link", { name: "Line" }));
      await screen.findByRole("link", { name: "Building at Spec: 2" });
    }
  });

  it.each([
    {
      name: "hides the inspector when it is off and idle",
      enabled: false,
      inspecting: 0,
      shown: false,
    },
    {
      name: "shows a zero inspector when it is on",
      enabled: true,
      inspecting: 0,
      shown: true,
    },
    {
      name: "shows the inspector when work is inspecting",
      enabled: false,
      inspecting: 2,
      shown: true,
    },
  ])("$name", async ({ enabled, inspecting, shown }) => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.configs = { spec: config(enabled) };
    db.items = many("look", "spec", "inspecting", inspecting);
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Spec: 0" }),
    ).toBeInTheDocument();
    const name = `Inspecting after Spec: ${inspecting}`;
    if (shown) {
      expect(await screen.findByRole("link", { name })).toBeInTheDocument();
    } else {
      await expect(
        screen.findByRole(
          "link",
          { name: /Inspecting after Spec/ },
          { timeout: 400 },
        ),
      ).rejects.toThrow();
    }
  });

  it("shows the inspector during config load only when something is inspecting", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.items = many("look", "beta", "inspecting", 2);
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config", async ({ params }) => {
        await pending;
        return HttpResponse.json(config(String(params.stationId) === "alpha"));
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Alpha: 0" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Inspecting after Alpha/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Inspecting after Beta: 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("list", { name: "Work on the line" }),
    ).toHaveTextContent(
      "Alpha: 0 building, 0 changes requested, 0 awaiting review",
    );

    release();
    expect(
      await screen.findByRole("link", { name: "Inspecting after Alpha: 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("list", { name: "Work on the line" }),
    ).toHaveTextContent(
      "Alpha: 0 building, 0 changes requested, 0 inspecting, 0 awaiting review",
    );
  });

  it("keeps a failed config quiet and shows the inspector only for inspecting work", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.configs = { alpha: config(true) };
    db.items = many("look", "beta", "inspecting", 2);
    server.use(
      http.get("/api/stations/:stationId/config", () =>
        failure(500, "internal", "nope"),
      ),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Inspecting after Beta: 2" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Inspecting after Alpha/ }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByText("nope")).not.toBeInTheDocument();
  });

  it("treats a station missing from the summary as zeros", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.configs = { beta: config(true) };
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json({
          stations: [
            {
              stationId: "alpha",
              counts: {
                in_progress: 1,
                changes_requested: 2,
                inspecting: 3,
                awaiting_review: 4,
                done: 9,
              },
            },
          ],
          sendBacks: [
            { fromStationId: "alpha", toStationId: "beta", count: 9 },
          ],
        }),
      ),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Alpha: 1" }),
    ).toBeInTheDocument();
    expect(screen.getByText("+2 changes req.")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Inspecting after Alpha: 3" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Awaiting review after Alpha: 4" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Building at Beta: 0" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: "Inspecting after Beta: 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Awaiting review after Beta: 0" }),
    ).toBeInTheDocument();
    const region = screen.getByRole("region", { name: "Assembly line" });
    expect(
      screen.getByRole("article", { name: "Alpha" }).textContent,
    ).not.toMatch(/\b9\b/);
    expect(
      screen.getByRole("article", { name: "Beta" }).textContent,
    ).not.toMatch(/\b9\b/);
    expect(region.textContent).not.toMatch(/done/i);
  });

  it("renders cards without counts while the summary loads", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json({ stations: [], sendBacks: [] });
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Spec" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("list", { name: "Work on the line" }),
    ).not.toBeInTheDocument();
    release();
    expect(
      await screen.findByRole("link", { name: "Building at Spec: 0" }),
    ).toBeInTheDocument();
  });

  it("shows an alert and retry restores the counts", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.items = [item("one", "spec", "in_progress")];
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(screen.getByRole("article", { name: "Spec" })).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("link", { name: "Building at Spec: 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("refetches the summary when the window regains focus", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.items = [item("one", "spec", "in_progress")];
    const { queryClient } = renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Spec: 1" }),
    ).toBeInTheDocument();
    queryClient.setQueryData(
      lineSummaryQueryKey(7),
      queryClient.getQueryData(lineSummaryQueryKey(7)),
      { updatedAt: Date.now() - 31_000 },
    );
    db.items = [
      item("one", "spec", "in_progress"),
      item("two", "spec", "in_progress"),
    ];
    window.dispatchEvent(new Event("visibilitychange"));
    expect(
      await screen.findByRole("link", { name: "Building at Spec: 2" }),
    ).toBeInTheDocument();
  });

  it("follows a 401 on the summary to sign-in", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/line/summary", () =>
        failure(401, "unauthenticated", "Sign in required"),
      ),
    );
    renderApp("/line");

    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/line",
    );
    expect(
      screen.queryByText("Could not load the counts."),
    ).not.toBeInTheDocument();
  });

  it("leaves the empty line unchanged when the summary fails", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    renderApp("/line");

    expect(
      await screen.findByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Retry" }),
    ).not.toBeInTheDocument();
  });

  it("leaves home and navigation unchanged", async () => {
    db.authenticated = true;
    renderApp("/");

    expect(
      await screen.findByRole("heading", { name: "The line is quiet" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Line" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Board" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Settings" })).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("list", { name: "Work on the line" }),
    ).not.toBeInTheDocument();
  });
});

describe("line summary mock", () => {
  it("requires a session and a days value from 1 to 30", async () => {
    let response = await fetch(summaryUrl("?days=0"));
    expect(response.status).toBe(401);

    db.authenticated = true;
    for (const days of ["0", "31", "1.5", "01", "abc", ""]) {
      response = await fetch(summaryUrl(`?days=${days}`));
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({
        error: {
          code: "invalid_request",
          message: "days must be an integer from 1 to 30",
        },
      });
    }
    for (const days of ["1", "30"]) {
      response = await fetch(summaryUrl(`?days=${days}`));
      expect(response.status).toBe(200);
    }
    response = await fetch(summaryUrl());
    expect(response.status).toBe(200);
  });

  it("counts items on current stations and ignores the rest", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 2), station("input", "Input", 1)];
    db.items = [
      ...many("build", "input", "in_progress", 2),
      item("change", "input", "changes_requested"),
      item("open", "input"),
      item("look", "spec", "inspecting"),
      item("wait", "spec", "awaiting_review"),
      ...many("done", "spec", "done", 2),
      item("odd", "spec", "nope"),
      item("blank", "spec", ""),
      item("inbox", null, "in_progress"),
      item("lost", "missing", "in_progress"),
    ];

    const response = await fetch(summaryUrl());
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({
      stations: [
        {
          stationId: "input",
          counts: {
            in_progress: 3,
            changes_requested: 1,
            inspecting: 0,
            awaiting_review: 0,
            done: 0,
          },
        },
        {
          stationId: "spec",
          counts: {
            in_progress: 2,
            changes_requested: 0,
            inspecting: 1,
            awaiting_review: 1,
            done: 2,
          },
        },
      ],
      sendBacks: [],
    });
  });
});
