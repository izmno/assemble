import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import { stationsQueryKey } from "@/lib/api/stations";
import type { Station, StationList } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";
const wipErrorText = "Use a whole number from 1 to 99, or leave it empty.";
const lostStation = "00000000-0000-4000-8000-000000000099";
const aborts: AbortController[] = [];

afterEach(() => {
  for (const controller of aborts) controller.abort();
  aborts.length = 0;
});

function station(
  id: string,
  name: string,
  position: number,
  wipLimit?: number,
): Station {
  return {
    id,
    name,
    artifact: `${name} artifact`,
    position,
    createdAt,
    ...(wipLimit === undefined ? {} : { wipLimit }),
  };
}

function item(
  id: string,
  title: string,
  stationId: string | null,
  status = "in_progress",
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt,
    stationId,
    status,
    statusChangedAt: createdAt,
  };
}

function many(
  stationId: string,
  status: string,
  count: number,
  prefix: string,
) {
  return Array.from({ length: count }, (_, index) =>
    item(`${prefix}-${index}`, `${prefix} ${index}`, stationId, status),
  );
}

function column(name: string) {
  return within(screen.getByRole("region", { name }));
}

function marker(name: string | RegExp) {
  return screen.queryByRole("img", { name });
}

function watchWrites() {
  const bodies: { method: string; body: unknown }[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  aborts.push(controller);
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      const path = new URL(request.url).pathname;
      if (request.method !== "POST" && request.method !== "PATCH") return;
      if (path !== "/api/stations" && !path.startsWith("/api/stations/")) {
        return;
      }
      pending.push(
        request
          .clone()
          .json()
          .then((body) => {
            bodies.push({ method: request.method, body });
          }),
      );
    },
    { signal: controller.signal },
  );
  return { bodies, flush: () => Promise.all(pending) };
}

function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

async function postStation(body: unknown) {
  return fetch("/api/stations", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Requested-With": "assemble",
    },
    body: JSON.stringify(body),
  });
}

async function patchStation(id: string, body: unknown) {
  return fetch(`/api/stations/${id}`, {
    method: "PATCH",
    headers: {
      "Content-Type": "application/json",
      "X-Requested-With": "assemble",
    },
    body: JSON.stringify(body),
  });
}

describe("board WIP limit", () => {
  it("keeps a plain heading when a station has no limit", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1)];
    db.items = [
      item("open", "Open work", "input"),
      item("done", "Finished work", "input", "done"),
    ];
    renderApp("/board");

    const heading = await screen.findByRole("heading", { name: "Input - 1" });
    expect(heading).toHaveTextContent("Input - 1");
    expect(heading.textContent).not.toContain("/");
    expect(
      column("Input - 1").getByRole("link", { name: /Open work/ }),
    ).toBeInTheDocument();
    expect(
      column("Input - 1").getByRole("link", { name: /Finished work/ }),
    ).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("shows below, at, and over without hiding done cards", async () => {
    db.authenticated = true;
    db.stations = [
      station("below", "Below", 1, 3),
      station("at", "At", 2, 1),
      station("over", "Over", 3, 1),
    ];
    db.items = [
      item("below-open", "Below open", "below"),
      item("at-open", "At open", "at"),
      item("at-done", "At done", "at", "done"),
      item("over-a", "Over one", "over"),
      item("over-b", "Over two", "over"),
      item("over-done", "Over done", "over", "done"),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Below 1 / 3" }),
    ).toBeInTheDocument();
    expect(
      column("Below 1 / 3").queryByRole("img", { name: /WIP limit/ }),
    ).not.toBeInTheDocument();

    const at = screen.getByRole("img", {
      name: "1 of 1 items, at the WIP limit",
    });
    expect(
      screen.getByRole("heading", { name: "At 1 / 1" }),
    ).toBeInTheDocument();
    expect(at).toHaveTextContent("(!)");
    expect(at).toHaveAttribute("title", "1 of 1 items, at the WIP limit");
    expect(at).toHaveClass("text-amber-600");
    expect(at.tabIndex).toBe(0);
    expect(
      column("At 1 / 1").getByRole("link", { name: /At open/ }),
    ).toBeInTheDocument();
    expect(
      column("At 1 / 1").getByRole("link", { name: /At done/ }),
    ).toBeInTheDocument();

    const over = screen.getByRole("img", {
      name: "2 of 1 items, over the WIP limit",
    });
    expect(over).toHaveClass("text-destructive");
    expect(over).not.toHaveClass("text-amber-600");
    expect(
      column("Over 2 / 1").getByRole("link", { name: /Over done/ }),
    ).toBeInTheDocument();
  });

  it("shows an empty column that already has a limit", async () => {
    db.authenticated = true;
    db.stations = [station("queue", "Queue", 1, 4)];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Queue 0 / 4" }),
    ).toBeInTheDocument();
    expect(column("Queue 0 / 4").getByText("No items")).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("leaves the inbox without a limit, including done cards", async () => {
    db.authenticated = true;
    db.items = [
      item("open", "Inbox open", null),
      item("done", "Inbox done", null, "done"),
    ];
    renderApp("/board");

    const heading = await screen.findByRole("heading", { name: "Inbox - 1" });
    expect(heading.textContent).not.toContain("/");
    expect(
      screen.getByRole("link", { name: /Inbox open/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Inbox done/ }),
    ).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("keeps the fallback inbox unlimited when stations fail to load", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1, 1)];
    db.items = [
      item("open", "Still open", "input"),
      item("done", "Already done", "input", "done"),
    ];
    server.use(
      http.get("/api/stations", () =>
        failure(500, "internal", "The stations could not be loaded."),
      ),
    );
    renderApp("/board");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The stations could not be loaded.",
    );
    const heading = screen.getByRole("heading", { name: "Inbox - 1" });
    expect(heading.textContent).not.toContain("/");
    expect(
      screen.getByRole("link", { name: /Still open/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Already done/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Input/ }),
    ).not.toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("leaves inbox items out of a station WIP count", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1, 1), station("beta", "Beta", 2)];
    db.items = [
      item("done", "Alpha done", "alpha", "done"),
      item("open", "Alpha open", "alpha"),
      item("loose", "Loose item", null),
      item("lost", "Lost item", lostStation),
      item("beta", "Beta item", "beta"),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Alpha 1 / 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "1 of 1 items, at the WIP limit" }),
    ).toBeInTheDocument();
    expect(
      column("Alpha 1 / 1").getByRole("link", { name: /Alpha done/ }),
    ).toBeInTheDocument();
    expect(
      column("Alpha 1 / 1").getByRole("link", { name: /Alpha open/ }),
    ).toBeInTheDocument();
    expect(
      column("Inbox - 1").getByRole("link", { name: /Loose item/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Lost item/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Beta - 1" }),
    ).toBeInTheDocument();
  });

  it("still adds an item when the station is already over the limit", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1, 1)];
    db.items = [item("a", "First", "input"), item("b", "Second", "input")];
    const user = userEvent.setup();
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Input 2 / 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "2 of 1 items, over the WIP limit" }),
    ).toHaveClass("text-destructive");
    const add = screen.getByRole("button", { name: "Add item" });
    expect(add).toBeEnabled();
    await user.click(add);
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Third");
    expect(
      within(dialog).getByRole("button", { name: "Add item" }),
    ).toBeEnabled();
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Input 2 / 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      column("Inbox - 1").getByRole("link", { name: /Third/ }),
    ).toHaveTextContent("Inbox");
    expect(
      column("Input 2 / 1").getByRole("link", { name: /First/ }),
    ).toBeInTheDocument();
    expect(
      column("Input 2 / 1").getByRole("link", { name: /Second/ }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});

describe("station WIP limit form", () => {
  it("adds a station with no limit when the field is blank", async () => {
    db.authenticated = true;
    const tracker = watchWrites();
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: "Add your first station" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Add station" });
    const limit = within(dialog).getByLabelText(/WIP limit/);
    expect(limit).toHaveValue("");
    expect(within(dialog).getByText("(optional)")).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText("Name"), "Queue");
    await user.type(within(dialog).getByLabelText("Artifact"), "notes");
    await user.type(limit, "   ");
    await user.click(within(dialog).getByRole("button", { name: "Add" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await tracker.flush();
    expect(tracker.bodies).toEqual([
      {
        method: "POST",
        body: { name: "Queue", artifact: "notes", position: 1 },
      },
    ]);
    expect(db.stations[0]?.wipLimit).toBeNull();

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("heading", { name: "Queue - 0" }),
    ).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("adds a station with a limit and shows it on the board", async () => {
    db.authenticated = true;
    const tracker = watchWrites();
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: "Add your first station" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Add station" });
    await user.type(within(dialog).getByLabelText("Name"), "Queue");
    await user.type(within(dialog).getByLabelText("Artifact"), "notes");
    await user.type(within(dialog).getByLabelText(/WIP limit/), "01");
    await user.click(within(dialog).getByRole("button", { name: "Add" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await tracker.flush();
    expect(tracker.bodies).toEqual([
      {
        method: "POST",
        body: { name: "Queue", artifact: "notes", position: 1, wipLimit: 1 },
      },
    ]);
    expect(db.stations[0]?.wipLimit).toBe(1);

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("heading", { name: "Queue 0 / 1" }),
    ).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });

  it("rejects a WIP limit that is not a whole number from 1 to 99", async () => {
    db.authenticated = true;
    const tracker = watchWrites();
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: "Add your first station" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Add station" });
    await user.type(within(dialog).getByLabelText("Name"), "Queue");
    await user.type(within(dialog).getByLabelText("Artifact"), "notes");
    const limit = within(dialog).getByLabelText(/WIP limit/);
    for (const value of ["0", "00", "100", "1.5", "abc", "-1", "1e2"]) {
      await user.clear(limit);
      await user.type(limit, value);
      await user.click(within(dialog).getByRole("button", { name: "Add" }));
      const alert = await within(dialog).findByRole("alert");
      expect(alert).toHaveTextContent(wipErrorText);
      expect(limit).toHaveAttribute("aria-invalid", "true");
      expect(limit).toHaveAttribute("aria-describedby", alert.id);
      expect(limit).toHaveValue(value);
    }
    await tracker.flush();
    expect(tracker.bodies).toEqual([]);
    expect(db.stations).toHaveLength(0);
    expect(
      screen.getByRole("dialog", { name: "Add station" }),
    ).toBeInTheDocument();
  });

  it("shows a 400 from the server on the form", async () => {
    db.authenticated = true;
    server.use(
      http.post("/api/stations", () =>
        failure(400, "invalid_request", "wipLimit must be 1 to 99"),
      ),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: "Add your first station" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Add station" });
    await user.type(within(dialog).getByLabelText("Name"), "Queue");
    await user.type(within(dialog).getByLabelText("Artifact"), "notes");
    await user.type(within(dialog).getByLabelText(/WIP limit/), "2");
    await user.click(within(dialog).getByRole("button", { name: "Add" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "wipLimit must be 1 to 99",
    );
    expect(
      screen.getByRole("dialog", { name: "Add station" }),
    ).toBeInTheDocument();
    expect(within(dialog).getByLabelText(/WIP limit/)).toHaveValue("2");
    expect(within(dialog).getByLabelText(/WIP limit/)).not.toHaveAttribute(
      "aria-invalid",
    );
    expect(db.stations).toHaveLength(0);
  });

  it("keeps a limit when nothing about it changed, and clears it when emptied", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1), station("spec", "Spec", 2, 4)];
    const tracker = watchWrites();
    const user = userEvent.setup();
    const { queryClient } = renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: "Actions for Spec" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const first = await screen.findByRole("dialog", { name: "Edit station" });
    expect(within(first).getByLabelText(/WIP limit/)).toHaveValue("4");
    await user.click(within(first).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await tracker.flush();
    expect(tracker.bodies).toEqual([]);

    await user.click(screen.getByRole("button", { name: "Actions for Spec" }));
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const rename = await screen.findByRole("dialog", { name: "Edit station" });
    await user.clear(within(rename).getByLabelText("Name"));
    await user.type(within(rename).getByLabelText("Name"), "Specification");
    await user.click(within(rename).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(
        screen.getByRole("article", { name: "Specification" }),
      ).toBeInTheDocument(),
    );
    await tracker.flush();
    expect(tracker.bodies.map((entry) => entry.body)).toEqual([
      { name: "Specification" },
    ]);
    expect(db.stations.find((row) => row.id === "spec")?.wipLimit).toBe(4);

    await user.click(
      screen.getByRole("button", { name: "Actions for Specification" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const change = await screen.findByRole("dialog", { name: "Edit station" });
    expect(within(change).getByLabelText(/WIP limit/)).toHaveValue("4");
    await user.clear(within(change).getByLabelText(/WIP limit/));
    await user.type(within(change).getByLabelText(/WIP limit/), "9");
    await user.click(within(change).getByRole("button", { name: "Save" }));
    await waitFor(() => {
      const listed = queryClient.getQueryData<StationList>(stationsQueryKey);
      expect(listed?.stations.find((row) => row.id === "spec")?.wipLimit).toBe(
        9,
      );
    });
    await tracker.flush();
    expect(tracker.bodies.at(-1)?.body).toEqual({ wipLimit: 9 });

    await user.click(
      screen.getByRole("button", { name: "Actions for Specification" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const clear = await screen.findByRole("dialog", { name: "Edit station" });
    expect(within(clear).getByLabelText(/WIP limit/)).toHaveValue("9");
    await user.clear(within(clear).getByLabelText(/WIP limit/));
    await user.click(within(clear).getByRole("button", { name: "Save" }));
    await waitFor(() => {
      const listed = queryClient.getQueryData<StationList>(stationsQueryKey);
      expect(
        listed?.stations.find((row) => row.id === "spec")?.wipLimit,
      ).toBeNull();
    });
    await tracker.flush();
    expect(tracker.bodies.at(-1)?.body).toEqual({ wipLimit: null });

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("heading", { name: "Specification - 0" }),
    ).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();
  });
});

describe("line WIP marker", () => {
  it("marks a station only when loaded counts are at or over its limit", async () => {
    db.authenticated = true;
    db.stations = [
      station("at", "At", 1, 6),
      station("over", "Over", 2, 1),
      station("below", "Below", 3, 9),
      station("free", "Free", 4),
      station("finished", "Finished", 5, 1),
    ];
    db.items = [
      ...many("at", "in_progress", 1, "at-build"),
      ...many("at", "changes_requested", 2, "at-change"),
      ...many("at", "inspecting", 3, "at-look"),
      ...many("at", "done", 4, "at-done"),
      ...many("over", "in_progress", 1, "over-build"),
      ...many("over", "awaiting_review", 1, "over-review"),
      item("below-one", "Below one", "below"),
      ...many("free", "in_progress", 2, "free"),
      ...many("finished", "done", 3, "finished"),
    ];
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at At: 1" }),
    ).toBeInTheDocument();
    const at = within(screen.getByRole("article", { name: "At" })).getByRole(
      "img",
      { name: "6 of 6 items, at the WIP limit" },
    );
    expect(at).toHaveClass("text-amber-600");
    const over = within(
      screen.getByRole("article", { name: "Over" }),
    ).getByRole("img", { name: "2 of 1 items, over the WIP limit" });
    expect(over).toHaveClass("text-destructive");
    expect(
      within(screen.getByRole("article", { name: "Below" })).queryByRole(
        "img",
        { name: /WIP limit/ },
      ),
    ).not.toBeInTheDocument();
    expect(
      within(screen.getByRole("article", { name: "Free" })).queryByRole("img", {
        name: /WIP limit/,
      }),
    ).not.toBeInTheDocument();
    expect(
      within(screen.getByRole("article", { name: "Finished" })).queryByRole(
        "img",
        { name: /WIP limit/ },
      ),
    ).not.toBeInTheDocument();
  });

  it("hides the marker while counts are loading", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1, 1)];
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json({
          stations: [
            {
              stationId: "input",
              counts: {
                in_progress: 1,
                changes_requested: 0,
                inspecting: 0,
                awaiting_review: 0,
                done: 0,
              },
            },
          ],
          sendBacks: [],
        });
      }),
    );
    renderApp("/line");

    try {
      expect(
        await screen.findByRole("article", { name: "Input" }),
      ).toBeInTheDocument();
      expect(marker(/WIP limit/)).not.toBeInTheDocument();
      release();
      expect(
        await screen.findByRole("img", {
          name: "1 of 1 items, at the WIP limit",
        }),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });

  it("hides the marker when counts fail, then shows it after a retry", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1, 1)];
    db.items = [item("one", "One", "input")];
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(screen.getByRole("article", { name: "Input" })).toBeInTheDocument();
    expect(marker(/WIP limit/)).not.toBeInTheDocument();

    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("img", {
        name: "1 of 1 items, at the WIP limit",
      }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});

describe("station WIP limit API", () => {
  it("stores a limit, leaves an omitted update alone, and clears on null", async () => {
    db.authenticated = true;
    db.stations = [station("kept", "Kept", 1, 3)];

    const listed = (await (await fetch("/api/stations")).json()) as StationList;
    expect(listed.stations[0]).toMatchObject({ id: "kept", wipLimit: 3 });

    const created = await postStation({
      name: "Queue",
      artifact: "notes",
      wipLimit: 8,
    });
    expect(created.status).toBe(201);
    expect(await created.json()).toMatchObject({ name: "Queue", wipLimit: 8 });

    const open = await postStation({ name: "Open", artifact: "notes" });
    expect(open.status).toBe(201);
    const openBody = (await open.json()) as Station;
    expect(openBody.wipLimit).toBeNull();

    const cleared = await postStation({
      name: "Cleared",
      artifact: "notes",
      wipLimit: null,
    });
    expect(cleared.status).toBe(201);
    expect((await cleared.json()) as Station).toMatchObject({ wipLimit: null });

    const renamed = await patchStation("kept", { name: "Kept renamed" });
    expect(renamed.status).toBe(200);
    expect((await renamed.json()) as Station).toMatchObject({
      name: "Kept renamed",
      wipLimit: 3,
    });
    expect(db.stations.find((row) => row.id === "kept")?.wipLimit).toBe(3);

    const removed = await patchStation("kept", { wipLimit: null });
    expect(removed.status).toBe(200);
    expect((await removed.json()) as Station).toMatchObject({ wipLimit: null });
    expect(db.stations.find((row) => row.id === "kept")?.wipLimit).toBeNull();

    const again = (await (await fetch("/api/stations")).json()) as StationList;
    expect(again.stations.map((row) => [row.name, row.wipLimit])).toEqual([
      ["Kept renamed", null],
      ["Queue", 8],
      ["Open", null],
      ["Cleared", null],
    ]);
  });

  it("rejects a bad limit and still rejects unknown keys", async () => {
    db.authenticated = true;
    db.stations = [station("kept", "Kept", 1, 3)];
    const bad = [0, 100, 1.5, "2", true, false];
    for (const wipLimit of bad) {
      const created = await postStation({
        name: "Queue",
        artifact: "notes",
        wipLimit,
      });
      expect(created.status).toBe(400);
      expect(await created.json()).toEqual({
        error: { code: "invalid_request", message: "wipLimit must be 1 to 99" },
      });
      const updated = await patchStation("kept", { wipLimit });
      expect(updated.status).toBe(400);
      expect(await updated.json()).toEqual({
        error: { code: "invalid_request", message: "wipLimit must be 1 to 99" },
      });
    }
    expect(db.stations).toHaveLength(1);
    expect(db.stations[0]?.wipLimit).toBe(3);

    const unknown = await postStation({
      name: "Queue",
      artifact: "notes",
      extra: true,
    });
    expect(unknown.status).toBe(400);
    expect(await unknown.json()).toEqual({
      error: { code: "invalid_request", message: "invalid request" },
    });
    const unknownUpdate = await patchStation("kept", { extra: true });
    expect(unknownUpdate.status).toBe(400);
    expect(await unknownUpdate.json()).toEqual({
      error: { code: "invalid_request", message: "invalid request" },
    });
    const badPosition = await postStation({
      name: "Queue",
      artifact: "notes",
      position: 1.5,
      wipLimit: 1,
    });
    expect(badPosition.status).toBe(400);
    expect(await badPosition.json()).toEqual({
      error: { code: "invalid_request", message: "invalid request" },
    });
  });
});
