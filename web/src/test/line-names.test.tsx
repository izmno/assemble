import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Line, Project, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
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

function manyLines(count: number): Line[] {
  return Array.from({ length: count }, (_, index) => ({
    id: `line-${index + 1}`,
    name: index === 0 ? "Main line" : `Line ${index + 1}`,
    createdAt,
  }));
}

async function openActions(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Line actions" }));
  return screen.findByRole("menu");
}

async function openAdd(user: ReturnType<typeof userEvent.setup>) {
  const menu = await openActions(user);
  await user.click(within(menu).getByRole("menuitem", { name: "Add a line" }));
  return screen.findByRole("dialog", { name: "Add a line" });
}

async function openRename(user: ReturnType<typeof userEvent.setup>) {
  const menu = await openActions(user);
  await user.click(
    within(menu).getByRole("menuitem", { name: "Rename this line" }),
  );
  return screen.findByRole("dialog", { name: "Rename this line" });
}

describe("line names", () => {
  it("WEB-LNE-01 shows the actions menu with one line", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    const menu = await openActions(user);
    expect(
      within(menu).getByRole("menuitem", { name: "Rename this line" }),
    ).toBeInTheDocument();
    expect(
      within(menu).getByRole("menuitem", { name: "Add a line" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Lines" }),
    ).not.toBeInTheDocument();
  });

  it("WEB-LNE-02 adds a line and shows the empty line with the line menu", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    expect(
      within(dialog).getByRole("button", { name: "Add line" }),
    ).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Name"), "   ");
    expect(
      within(dialog).getByRole("button", { name: "Add line" }),
    ).toBeDisabled();
    await user.clear(within(dialog).getByLabelText("Name"));
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(await screen.findByText(/No stations yet/)).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    const lines = await screen.findByRole("button", { name: "Lines" });
    expect(lines).toHaveTextContent("Groundwork line");
    expect(db.lines.map((row) => row.name)).toEqual([
      "Main line",
      "Groundwork line",
    ]);
    expect(
      db.stations.filter((row) => row.lineId === mainLine.id),
    ).toHaveLength(1);
  });

  it("WEB-LNE-02 rejects a name longer than 64 characters", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.click(within(dialog).getByLabelText("Name"));
    await user.paste("a".repeat(65));
    expect(
      within(dialog).getByRole("button", { name: "Add line" }),
    ).toBeDisabled();
    expect(
      within(dialog).getByText("Name must be 64 characters or fewer."),
    ).toBeVisible();
  });

  it("WEB-LNE-03 shows the note under the name", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    const name = within(dialog).getByLabelText("Name");
    const note = within(dialog).getByText(
      "Choose this line for a project to send its items here.",
    );
    expect(
      name.compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("WEB-LNE-04 keeps the add window open when the name is taken", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "main line");
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(
      await within(dialog).findByText("A line with this name already exists."),
    ).toBeVisible();
    expect(within(dialog).getByLabelText("Name")).toHaveValue("main line");
    expect(
      screen.getByRole("dialog", { name: "Add a line" }),
    ).toBeInTheDocument();
    expect(db.lines).toHaveLength(1);
  });

  it("WEB-LNE-04 keeps the rename window open when the name is taken", async () => {
    db.authenticated = true;
    db.lines = [mainLine, groundLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openRename(user);
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "groundwork line");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    expect(
      await within(dialog).findByText("A line with this name already exists."),
    ).toBeVisible();
    expect(name).toHaveValue("groundwork line");
    expect(
      screen.getByRole("dialog", { name: "Rename this line" }),
    ).toBeInTheDocument();
    expect(db.lines.map((row) => row.name)).toEqual([
      "Main line",
      "Groundwork line",
    ]);
  });

  it("WEB-LNE-05 keeps the window open at 20 lines", async () => {
    db.authenticated = true;
    db.lines = manyLines(20);
    db.stations = [station("input", "Input", 1, "line-1")];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Overflow line");
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(
      await within(dialog).findByText("20 lines is the maximum."),
    ).toBeVisible();
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Overflow line");
    expect(
      screen.getByRole("dialog", { name: "Add a line" }),
    ).toBeInTheDocument();
    expect(db.lines).toHaveLength(20);
  });

  it("WEB-LNE-06 keeps the add window open with the reason when the server cannot be reached", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    server.use(http.post("/api/lines", () => HttpResponse.error()));
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not add the line.",
    );
    expect(within(dialog).getByLabelText("Name")).toHaveValue(
      "Groundwork line",
    );
    expect(
      screen.getByRole("dialog", { name: "Add a line" }),
    ).toBeInTheDocument();
  });

  it("WEB-LNE-06 keeps the rename window open with the reason", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    server.use(
      http.patch("/api/lines/:lineId", () =>
        HttpResponse.json(
          {
            error: {
              code: "internal",
              message: "The line could not be saved.",
            },
          },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openRename(user);
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Software line");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "The line could not be saved.",
    );
    expect(name).toHaveValue("Software line");
  });

  it("WEB-LNE-07 renames the chosen line and leaves stations, items, and projects", async () => {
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
    ];
    db.items = [
      item("main-item", "Main work", { stationId: "input" }),
      item("ground-item", "Ground work", { stationId: "build" }),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const dialog = await openRename(user);
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Main line");
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Software line");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Lines" }),
    ).toHaveTextContent("Software line");
    expect(screen.getByRole("article", { name: "Input" })).toBeInTheDocument();
    expect(screen.getByRole("article", { name: "Spec" })).toBeInTheDocument();
    expect(db.stations.map((row) => row.name)).toEqual([
      "Input",
      "Spec",
      "Build",
    ]);
    expect(db.items.map((row) => row.stationId)).toEqual(["input", "build"]);
    expect(db.projects.map((row) => row.lineId)).toEqual([
      mainLine.id,
      groundLine.id,
    ]);
    expect(db.lines.map((row) => row.name)).toEqual([
      "Software line",
      "Groundwork line",
    ]);
  });

  it("WEB-LNE-08 leaves stations unchanged after the actions menu opens and closes", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [
      station("input", "Input", 1, mainLine.id),
      station("spec", "Spec", 2, mainLine.id),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const menu = await openActions(user);
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByRole("menu")).not.toBeInTheDocument(),
    );
    expect(menu).toBeTruthy();
    expect(
      screen
        .getAllByRole("article")
        .map(
          (card) => within(card).getByRole("heading", { level: 2 }).textContent,
        ),
    ).toEqual(["Input", "Spec"]);
  });

  it("resets the add window when it is closed and opened again", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    const user = userEvent.setup();
    renderApp("/line");

    const first = await openAdd(user);
    await user.type(within(first).getByLabelText("Name"), "Groundwork line");
    await user.click(within(first).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    const second = await openAdd(user);
    expect(within(second).getByLabelText("Name")).toHaveValue("");
    expect(
      within(second).queryByText("A line with this name already exists."),
    ).not.toBeInTheDocument();
  });

  it("does not add the line twice while the first add is running", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    let posts = 0;
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post("/api/lines", async ({ request }) => {
        posts += 1;
        const body = (await request.json()) as { name: string };
        await gate;
        const created: Line = {
          id: "line-new",
          name: body.name,
          createdAt,
        };
        db.lines = [mainLine, created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    const submit = within(dialog).getByRole("button", { name: "Add line" });
    const pending = user.click(submit);
    await waitFor(() => expect(submit).toBeDisabled());
    await user.click(submit);
    release();
    await pending;

    expect(await screen.findByText(/No stations yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Lines" })).toHaveTextContent(
      "Groundwork line",
    );
    expect(posts).toBe(1);
    expect(db.lines).toHaveLength(2);
  });
});
