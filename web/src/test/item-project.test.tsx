import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import type { Project, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const goblineryId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const assignedId = "11111111-1111-4111-8111-111111111111";
const openId = "22222222-2222-4222-8222-222222222222";
const longName = "N".repeat(64);

afterEach(() => {
  server.events.removeAllListeners();
});

function project(id: string, name: string): Project {
  return { id, name, description: null, createdAt };
}

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
}

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: "Note",
    source: null,
    createdAt,
    stationId: extra.stationId === undefined ? null : extra.stationId,
    status: "in_progress",
    statusChangedAt: createdAt,
    revision: 1,
    number: extra.number ?? 26,
    ...extra,
  };
}

function seedProjects() {
  db.authenticated = true;
  db.projects = [
    project(goblineryId, "Goblinery"),
    project(assembleId, "Assemble"),
  ];
}

function seedAssignedItems() {
  seedProjects();
  db.items = [
    item(assignedId, "Assigned work", {
      number: 26,
      project: { id: goblineryId, name: "Goblinery" },
    }),
    item(openId, "Open work", { number: 27, project: null }),
  ];
}

function recordBodies(method: string, path: string) {
  const bodies: unknown[] = [];
  const pending: Promise<void>[] = [];
  server.events.on("request:start", ({ request }) => {
    const url = new URL(request.url);
    if (request.method !== method || url.pathname !== path) return;
    pending.push(
      request
        .clone()
        .json()
        .then((body) => {
          bodies.push(body);
        }),
    );
  });
  return { bodies, flush: () => Promise.all(pending) };
}

function failProjects() {
  server.use(
    http.get("/api/projects", () =>
      HttpResponse.json(
        { error: { code: "internal", message: "nope" } },
        { status: 500 },
      ),
    ),
  );
}

describe("item projects", () => {
  it("lists No project first and sends the chosen projectId", async () => {
    seedProjects();
    setViewportWidth(1280);
    const seen = recordBodies("POST", "/api/items");
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const select = await within(dialog).findByLabelText("Project");
    expect(select).toHaveValue("");
    expect(
      within(select)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["No project", "Assemble", "Goblinery"]);

    await user.selectOptions(select, goblineryId);
    await user.type(within(dialog).getByLabelText("Title"), "Pan the map");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    await waitFor(() => expect(seen.bodies).toHaveLength(1));
    await seen.flush();
    expect(seen.bodies[0]).toMatchObject({
      title: "Pan the map",
      projectId: goblineryId,
    });
    expect(
      await screen.findByRole("link", { name: /Pan the map/ }),
    ).toHaveTextContent("Goblinery");
  });

  it("omits projectId when No project stays selected", async () => {
    seedProjects();
    const seen = recordBodies("POST", "/api/items");
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await within(dialog).findByLabelText("Project");
    await user.type(within(dialog).getByLabelText("Title"), "Inbox draft");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    await waitFor(() => expect(seen.bodies).toHaveLength(1));
    await seen.flush();
    expect(seen.bodies[0]).not.toHaveProperty("projectId");
  });

  it("sends projectId only when the edit selection changes", async () => {
    seedAssignedItems();
    setViewportWidth(1280);
    const seen = recordBodies("PATCH", `/api/items/${assignedId}`);
    const user = userEvent.setup();
    renderApp(`/items/${assignedId}`);
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    const select = await screen.findByLabelText("Project");
    expect(select).toHaveValue(goblineryId);

    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Renamed work");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(
      await screen.findByRole("heading", { level: 1, name: /Renamed work/ }),
    ).toBeInTheDocument();
    await seen.flush();
    expect(seen.bodies[0]).toEqual({
      revision: 1,
      title: "Renamed work",
      description: "Note",
    });

    await user.click(screen.getByRole("button", { name: "Edit" }));
    await user.selectOptions(await screen.findByLabelText("Project"), "");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(seen.bodies).toHaveLength(2));
    await seen.flush();
    expect(seen.bodies[1]).toMatchObject({ projectId: null });
    expect(await screen.findByText("No project")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Edit" }));
    await user.selectOptions(
      await screen.findByLabelText("Project"),
      goblineryId,
    );
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(seen.bodies).toHaveLength(3));
    await seen.flush();
    expect(seen.bodies[2]).toMatchObject({ projectId: goblineryId });
    expect(await screen.findByText("Goblinery")).toBeInTheDocument();
  });

  it("shows a truncated project name on the card and hides it when unassigned", async () => {
    seedProjects();
    db.projects = [project(goblineryId, longName)];
    db.items = [
      item(assignedId, "Assigned work", {
        project: { id: goblineryId, name: longName },
      }),
      item(openId, "Open work", { number: 27, project: null }),
    ];
    renderApp("/board");

    const assigned = await screen.findByRole("link", { name: /Assigned work/ });
    const label = within(assigned).getByText(longName);
    expect(label).toHaveClass("truncate");
    expect(label).toHaveAttribute("title", longName);
    expect(assigned.textContent?.indexOf(longName) ?? -1).toBeLessThan(
      assigned.textContent?.indexOf("Assigned work") ?? -1,
    );

    const open = screen.getByRole("link", { name: /Open work/ });
    expect(within(open).queryByText(longName)).not.toBeInTheDocument();
    expect(within(open).queryByText("No project")).not.toBeInTheDocument();
    expect(open.querySelector("[title]")).toBeNull();
  });

  it("shows Project between Title and Station", async () => {
    seedAssignedItems();
    renderApp("/items");

    const table = await screen.findByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((cell) => cell.textContent),
    ).toEqual(["#", "Title", "Project", "Station", "Status", "Changed"]);
    const assigned = within(table).getByRole("row", { name: /Assigned work/ });
    const open = within(table).getByRole("row", { name: /Open work/ });
    expect(within(assigned).getByText("Goblinery")).toBeInTheDocument();
    expect(within(open).getByText("No project")).toBeInTheDocument();
  });

  it("shows the full project name in the item header", async () => {
    seedAssignedItems();
    db.items = [
      item(assignedId, "Assigned work", {
        number: 26,
        stationId: "spec",
        project: { id: goblineryId, name: longName },
      }),
      item(openId, "Open work", {
        number: 27,
        stationId: "spec",
        project: null,
      }),
    ];
    db.projects = [project(goblineryId, longName)];
    db.stations = [station("spec", "Spec", 1)];
    const user = userEvent.setup();
    renderApp(`/items/${assignedId}`);

    const heading = await screen.findByRole("heading", {
      level: 1,
      name: /Assigned work/,
    });
    const header = heading.closest("header");
    if (!(header instanceof HTMLElement)) throw new Error("missing header");
    expect(await within(header).findByText(longName)).toBeInTheDocument();
    expect(await within(header).findByText("Spec")).toBeInTheDocument();
    expect(within(header).getByText("In progress")).toBeInTheDocument();
    expect(within(header).getByText(longName)).not.toHaveClass("truncate");

    await user.click(screen.getByRole("link", { name: "Back to Board" }));
    await user.click(await screen.findByRole("link", { name: /Open work/ }));
    const openHeading = await screen.findByRole("heading", {
      level: 1,
      name: /Open work/,
    });
    const openHeader = openHeading.closest("header");
    if (!(openHeader instanceof HTMLElement)) throw new Error("missing header");
    expect(
      await within(openHeader).findByText("No project"),
    ).toBeInTheDocument();
  });

  it("hides project UI when no projects exist", async () => {
    db.authenticated = true;
    db.items = [
      item(assignedId, "Assigned work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    const user = userEvent.setup();
    renderApp("/board");

    const card = await screen.findByRole("link", { name: /Assigned work/ });
    expect(within(card).queryByText("Goblinery")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(within(dialog).queryByLabelText("Project")).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    await user.click(screen.getByRole("link", { name: "Items" }));
    const table = await screen.findByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((cell) => cell.textContent),
    ).toEqual(["#", "Title", "Station", "Status", "Changed"]);

    await user.click(
      within(table).getByRole("link", { name: "Assigned work" }),
    );
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: /Assigned work/,
    });
    const header = heading.closest("header");
    if (!(header instanceof HTMLElement)) throw new Error("missing header");
    expect(within(header).queryByText("Goblinery")).not.toBeInTheDocument();
    expect(within(header).queryByText("No project")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.queryByLabelText("Project")).not.toBeInTheDocument();
  });

  it("still adds an item when projects fail to load", async () => {
    db.authenticated = true;
    failProjects();
    const seen = recordBodies("POST", "/api/items");
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(
      await within(dialog).findByText(
        "Could not load projects, so the Project menu is unavailable. This item will be added without a project.",
      ),
    ).toBeInTheDocument();
    expect(within(dialog).queryByLabelText("Project")).not.toBeInTheDocument();
    await user.type(within(dialog).getByLabelText("Title"), "Still added");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(
      await screen.findByRole("link", { name: /Still added/ }),
    ).toBeInTheDocument();
    await seen.flush();
    expect(seen.bodies[0]).not.toHaveProperty("projectId");
  });

  it("keeps the item project when projects fail to load", async () => {
    seedAssignedItems();
    failProjects();
    const seen = recordBodies("PATCH", `/api/items/${assignedId}`);
    const user = userEvent.setup();
    renderApp(`/items/${assignedId}`);
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    expect(screen.queryByLabelText("Project")).not.toBeInTheDocument();
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Kept project");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: /Kept project/ }),
    ).toBeInTheDocument();
    await seen.flush();
    expect(seen.bodies[0]).toEqual({
      revision: 1,
      title: "Kept project",
      description: "Note",
    });
    expect(db.items.find((row) => row.id === assignedId)?.project).toEqual({
      id: goblineryId,
      name: "Goblinery",
    });
  });

  it("shows a renamed project on board, items, and the item page", async () => {
    seedAssignedItems();
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    expect(
      await screen.findByRole("link", { name: /Assigned work/ }),
    ).toHaveTextContent("Goblinery");

    await user.click(screen.getByRole("link", { name: "Projects" }));
    const goblinery = (await screen.findByText("Goblinery")).closest("li");
    if (!(goblinery instanceof HTMLElement)) throw new Error("missing project");
    await user.click(within(goblinery).getByRole("button", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit project" });
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Mapworks");
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );
    expect(await screen.findByText("Mapworks")).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("link", { name: /Assigned work/ }),
    ).toHaveTextContent("Mapworks");
    expect(screen.queryByText("Goblinery")).not.toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Items" }));
    const table = await screen.findByRole("table");
    expect(within(table).getByText("Mapworks")).toBeInTheDocument();

    await user.click(
      within(table).getByRole("link", { name: "Assigned work" }),
    );
    expect(router.state.location.pathname).toBe(`/items/${assignedId}`);
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: /Assigned work/,
    });
    const header = heading.closest("header");
    if (!(header instanceof HTMLElement)) throw new Error("missing header");
    expect(within(header).getByText("Mapworks")).toBeInTheDocument();
  });

  it("keeps Line, Board order, and Start at unchanged", async () => {
    seedAssignedItems();
    db.stations = [
      station("impl", "Implementation", 2),
      station("spec", "Spec", 1),
    ];
    db.items = [
      item(assignedId, "Assigned work", {
        stationId: "spec",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item(openId, "Open work", {
        number: 27,
        stationId: "impl",
        project: null,
      }),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getAllByRole("article")
        .map(
          (card) => within(card).getByRole("heading", { level: 2 }).textContent,
        ),
    ).toEqual(["Spec", "Implementation"]);
    expect(screen.queryByLabelText("Project")).not.toBeInTheDocument();
    expect(screen.queryByRole("columnheader", { name: "Project" })).toBeNull();

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((heading) => heading.textContent),
    ).toEqual(["Spec - 1", "Implementation - 1"]);

    await user.click(screen.getByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const startAt = within(dialog).getByLabelText("Start at");
    expect(startAt).toHaveValue("inbox");
    expect(
      within(startAt)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["Inbox", "Spec", "Implementation"]);
  });

  it("renders project names as plain text", async () => {
    db.authenticated = true;
    db.projects = [project(goblineryId, "<b>Goblinery</b>")];
    db.items = [
      item(assignedId, "Assigned work", {
        project: { id: goblineryId, name: "<b>Goblinery</b>" },
      }),
    ];
    renderApp("/board");
    const card = await screen.findByRole("link", { name: /Assigned work/ });
    expect(within(card).getByText("<b>Goblinery</b>")).toBeInTheDocument();
    expect(card.querySelector("b")).toBeNull();
  });
});
