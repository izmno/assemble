import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import type { Project, Station } from "@/lib/api/types";
import {
  readRememberedProject,
  rememberedProjectKey,
  rememberProjectFilter,
} from "@/lib/project-filter";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const goblineryId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const unknownId = "00000000-0000-4000-8000-000000000099";
const specId = "33333333-3333-4333-8333-333333333333";
const inboxItem = "11111111-1111-4111-8111-111111111111";

afterEach(() => {
  server.events.removeAllListeners();
});

function project(id: string, name: string): Project {
  return { id, name, description: null, lineId: null, createdAt };
}

function station(
  id: string,
  name: string,
  position: number,
  wipLimit?: number,
): Station {
  return {
    id,
    name,
    artifact: name,
    position,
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
    description: null,
    source: null,
    createdAt,
    stationId: extra.stationId === undefined ? null : extra.stationId,
    status: extra.status ?? "in_progress",
    statusChangedAt: createdAt,
    number: extra.number ?? 1,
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

function recordItemQueries() {
  const queries: URLSearchParams[] = [];
  server.events.on("request:start", ({ request }) => {
    const url = new URL(request.url);
    if (url.pathname === "/api/items") queries.push(url.searchParams);
  });
  return queries;
}

function recordProjectGets() {
  let count = 0;
  server.events.on("request:start", ({ request }) => {
    const url = new URL(request.url);
    if (request.method === "GET" && url.pathname === "/api/projects") {
      count += 1;
    }
  });
  return {
    get count() {
      return count;
    },
  };
}

async function projectMenu() {
  return screen.findByRole("combobox", { name: "Project" });
}

describe("project filter", () => {
  it("WFLT-01 WFLT-03 defaults to All projects and writes ?project=all", async () => {
    seedProjects();
    db.items = [
      item(inboxItem, "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("open", "Open work", { number: 2, project: null }),
    ];
    const queries = recordItemQueries();
    const { router } = renderApp("/board");

    const menu = await projectMenu();
    expect(menu).toHaveValue("all");
    expect(
      within(menu)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["All projects", "Assemble", "Goblinery", "No project"]);
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ project: "all" }),
    );
    expect(
      await screen.findByRole("link", { name: /Goblin work/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Open work/ })).toBeInTheDocument();
    expect(queries.some((query) => query.get("projectId") == null)).toBe(true);
  });

  it("WFLT-01 filters Board cards and combines with status", async () => {
    seedProjects();
    db.items = [
      item("g-progress", "Goblin progress", {
        status: "in_progress",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("g-review", "Goblin review", {
        number: 2,
        status: "awaiting_review",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a-progress", "Assemble progress", {
        number: 3,
        status: "in_progress",
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const queries = recordItemQueries();
    const user = userEvent.setup();
    renderApp("/board");
    await screen.findByRole("link", { name: /Goblin progress/ });

    await user.selectOptions(await projectMenu(), goblineryId);
    const chips = screen.getByRole("group", { name: "Status" });
    await user.click(
      within(chips).getByRole("button", { name: "In progress" }),
    );

    await waitFor(() =>
      expect(
        queries.some(
          (query) =>
            query.get("projectId") === goblineryId &&
            query.get("status") === "in_progress",
        ),
      ).toBe(true),
    );
    expect(
      await screen.findByRole("link", { name: /Goblin progress/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Goblin review/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Assemble progress/ }),
    ).not.toBeInTheDocument();
  });

  it("WFLT-01 shows the same menu on Items and filters the table", async () => {
    seedProjects();
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a", "Assemble work", {
        number: 2,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const queries = recordItemQueries();
    const user = userEvent.setup();
    const { router } = renderApp("/items");

    await user.selectOptions(await projectMenu(), goblineryId);
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        project: goblineryId,
      }),
    );
    await waitFor(() =>
      expect(
        queries.some((query) => query.get("projectId") === goblineryId),
      ).toBe(true),
    );
    expect(await screen.findByText("Goblin work")).toBeInTheDocument();
    expect(screen.queryByText("Assemble work")).not.toBeInTheDocument();
  });

  it("WFLT-02 applies ?project=none from the URL", async () => {
    seedProjects();
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("open", "Open work", { number: 2, project: null }),
    ];
    const queries = recordItemQueries();
    renderApp("/board?project=none");

    expect(await projectMenu()).toHaveValue("none");
    expect(
      await screen.findByRole("link", { name: /Open work/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Goblin work/ }),
    ).not.toBeInTheDocument();
    expect(queries.some((query) => query.get("projectId") === "none")).toBe(
      true,
    );
  });

  it("WFLT-02 WFLT-03 restores the remembered project on /items", async () => {
    seedProjects();
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    const user = userEvent.setup();
    const view = renderApp("/board");
    await user.selectOptions(await projectMenu(), goblineryId);
    expect(readRememberedProject()).toBe(goblineryId);

    await user.click(
      within(screen.getByRole("navigation", { name: "Primary" })).getByRole(
        "link",
        { name: "Items" },
      ),
    );

    expect(
      await screen.findByRole("heading", { name: "Items" }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(view.router.state.location.search).toMatchObject({
        project: goblineryId,
      }),
    );
    expect(await projectMenu()).toHaveValue(goblineryId);
  });

  it("WFLT-03 keeps the remembered choice when a shared link opens", async () => {
    seedProjects();
    rememberProjectFilter(goblineryId);
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a", "Assemble work", {
        number: 2,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const view = renderApp("/board?project=all");

    expect(await projectMenu()).toHaveValue("all");
    expect(
      await screen.findByRole("link", { name: /Goblin work/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Assemble work/ }),
    ).toBeInTheDocument();
    expect(readRememberedProject()).toBe(goblineryId);

    view.unmount();
    const later = renderApp("/board");
    await waitFor(() =>
      expect(later.router.state.location.search).toMatchObject({
        project: goblineryId,
      }),
    );
    expect(await projectMenu()).toHaveValue(goblineryId);
    expect(
      screen.queryByRole("link", { name: /Assemble work/ }),
    ).not.toBeInTheDocument();
  });

  it("WFLT-04 opens Board from Line with project=all and keeps the remembered choice", async () => {
    seedProjects();
    rememberProjectFilter(goblineryId);
    db.stations = [station(specId, "Spec", 1)];
    db.items = [
      item("wait", "Inbox goblin", {
        stationId: null,
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("other", "Inbox assemble", {
        number: 2,
        stationId: null,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("build", "Spec goblin", {
        number: 3,
        stationId: specId,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(
      within(inbox).getByRole("link", { name: "Open Inbox" }),
    ).toHaveAttribute("href", "/board?stationId=inbox&project=all");
    expect(
      await screen.findByRole("link", { name: "1 building at Spec" }),
    ).toHaveAttribute("href", `/board?stationId=${specId}&project=all`);

    await user.click(within(inbox).getByRole("link", { name: "Open Inbox" }));
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        stationId: "inbox",
        project: "all",
      }),
    );
    expect(
      await screen.findByRole("link", { name: /Inbox goblin/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Inbox assemble/ }),
    ).toBeInTheDocument();
    expect(readRememberedProject()).toBe(goblineryId);
  });

  it("WFLT-05 pre-fills Add item with the filtered project", async () => {
    seedProjects();
    const user = userEvent.setup();
    renderApp(`/board?project=${goblineryId}`);
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const select = await within(dialog).findByLabelText("Project");
    expect(select).toHaveValue(goblineryId);
    await user.selectOptions(select, assembleId);
    expect(select).toHaveValue(assembleId);
    await user.selectOptions(select, "");
    expect(select).toHaveValue("");
  });

  it("WFLT-05 defaults Add item to No project for all and none", async () => {
    seedProjects();
    const user = userEvent.setup();
    const view = renderApp("/board?project=all");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    let dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(await within(dialog).findByLabelText("Project")).toHaveValue("");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    view.unmount();
    renderApp("/board?project=none");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(await within(dialog).findByLabelText("Project")).toHaveValue("");
  });

  it("WFLT-06 counts unfinished shown cards in an unconstrained column", async () => {
    seedProjects();
    db.items = [
      item("g1", "Goblin one", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a1", "Assemble one", {
        number: 2,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("a2", "Assemble two", {
        number: 3,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    renderApp(`/board?project=${goblineryId}`);

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/shown/)).not.toBeInTheDocument();
  });

  it("WFLT-07 shows shared WIP and n shown while a project is filtered", async () => {
    seedProjects();
    db.stations = [station(specId, "Spec", 1, 3)];
    db.items = [
      item("a1", "Assemble spec one", {
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("a2", "Assemble spec two", {
        number: 2,
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    renderApp(`/board?project=${goblineryId}`);

    expect(
      await screen.findByRole("heading", { name: "Spec 2 / 3" }),
    ).toBeInTheDocument();
    expect(screen.getByText("0 shown")).toBeInTheDocument();
  });

  it("WFLT-07 narrows both WIP numbers with q and status", async () => {
    seedProjects();
    db.stations = [station(specId, "Spec", 1, 3)];
    db.items = [
      item("g-flow", "Goblin flow", {
        stationId: specId,
        status: "in_progress",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a-flow", "Assemble flow", {
        number: 2,
        stationId: specId,
        status: "in_progress",
        project: { id: assembleId, name: "Assemble" },
      }),
      item("a-other", "Assemble other", {
        number: 3,
        stationId: specId,
        status: "awaiting_review",
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    renderApp(`/board?project=${goblineryId}&q=flow&status=in_progress`);

    expect(
      await screen.findByRole("heading", { name: "Spec 2 / 3" }),
    ).toBeInTheDocument();
    expect(screen.getByText("1 shown")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Goblin flow/ }),
    ).toBeInTheDocument();
  });

  it("WFLT-07 WFLT-11 keeps the baseline WIP header for All projects", async () => {
    seedProjects();
    db.stations = [station(specId, "Spec", 1, 3)];
    db.items = [
      item("a1", "Assemble spec", {
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    renderApp("/board?project=all");

    expect(
      await screen.findByRole("heading", { name: "Spec 1 / 3" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/shown/)).not.toBeInTheDocument();
  });

  it("WFLT-07 shows shared WIP for No project as well", async () => {
    seedProjects();
    db.stations = [station(specId, "Spec", 1, 3)];
    db.items = [
      item("open", "Open spec", { stationId: specId, project: null }),
      item("g", "Goblin spec", {
        number: 2,
        stationId: specId,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    renderApp("/board?project=none");

    expect(
      await screen.findByRole("heading", { name: "Spec 2 / 3" }),
    ).toBeInTheDocument();
    expect(screen.getByText("1 shown")).toBeInTheDocument();
  });

  it("WFLT-08 shows an error for an unknown URL project and resets", async () => {
    seedProjects();
    const user = userEvent.setup();
    const { router } = renderApp(`/board?project=${unknownId}`);

    expect(
      await screen.findByText("This project does not exist"),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show all projects" }));
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ project: "all" }),
    );
    expect(await projectMenu()).toHaveValue("all");
  });

  it("WFLT-08 forgets a remembered project that is no longer listed", async () => {
    seedProjects();
    db.projects = [project(assembleId, "Assemble")];
    rememberProjectFilter(goblineryId);
    const { router } = renderApp("/board");

    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ project: "all" }),
    );
    expect(readRememberedProject()).toBeNull();
    expect(await projectMenu()).toHaveValue("all");
  });

  it("WFLT-09 keeps the filter when projects fail and retries", async () => {
    seedProjects();
    rememberProjectFilter(goblineryId);
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    let fail = true;
    server.use(
      http.get("/api/projects", () => {
        if (fail) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({
          projects: [
            project(assembleId, "Assemble"),
            project(goblineryId, "Goblinery"),
          ],
        });
      }),
    );
    const queries = recordItemQueries();
    const gets = recordProjectGets();
    const user = userEvent.setup();
    renderApp(`/board?project=${goblineryId}`);

    expect(
      await screen.findByText("Could not load projects."),
    ).toBeInTheDocument();
    expect(readRememberedProject()).toBe(goblineryId);
    expect(
      await screen.findByRole("link", { name: /Goblin work/ }),
    ).toBeInTheDocument();
    expect(
      queries.some((query) => query.get("projectId") === goblineryId),
    ).toBe(true);

    const before = gets.count;
    fail = false;
    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(gets.count).toBeGreaterThan(before));
    expect(await projectMenu()).toHaveValue(goblineryId);
    expect(readRememberedProject()).toBe(goblineryId);
  });

  it("WFLT-10 hides the menu and leaves the URL alone when no projects exist", async () => {
    db.authenticated = true;
    db.projects = [];
    const { router } = renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    await screen.findByRole("heading", { name: "Inbox - 0" });
    expect(
      screen.queryByRole("combobox", { name: "Project" }),
    ).not.toBeInTheDocument();
    expect(router.state.location.search).not.toHaveProperty("project");
    expect(router.state.location.href).not.toMatch(/project=/);
  });

  it("WFLT-11 keeps Line, the item page, and the other filters unchanged", async () => {
    seedProjects();
    rememberProjectFilter(goblineryId);
    db.stations = [station(specId, "Spec", 1)];
    db.items = [
      item("g", "Goblin spec", {
        stationId: specId,
        status: "in_progress",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a", "Assemble spec", {
        number: 2,
        stationId: specId,
        status: "awaiting_review",
        project: { id: assembleId, name: "Assemble" },
      }),
      item("rej", "Rejected goblin", {
        number: 3,
        stationId: specId,
        status: "rejected",
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a-build", "Assemble building", {
        number: 4,
        stationId: specId,
        status: "in_progress",
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const user = userEvent.setup();
    const view = renderApp(`/board?project=${goblineryId}&stationId=${specId}`);
    expect(await screen.findByText("Showing Spec")).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: /Goblin spec/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Rejected goblin/ }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("checkbox", { name: "Show rejected" }));
    expect(
      await screen.findByRole("link", { name: /Rejected goblin/ }),
    ).toBeInTheDocument();

    await user.click(
      within(screen.getByRole("navigation", { name: "Primary" })).getByRole(
        "link",
        { name: "Line" },
      ),
    );
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: "3 building at Spec" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "1 to review at Spec" }),
    ).toBeInTheDocument();

    view.unmount();
    renderApp("/items/g");
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: /Goblin spec/,
    });
    expect(heading).toBeInTheDocument();
    expect((await screen.findAllByText("Goblinery")).length).toBeGreaterThan(0);
  });

  it("does not let a slower previous project response replace the active filter", async () => {
    seedProjects();
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a", "Assemble work", {
        number: 2,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items", async ({ request }) => {
        const projectId = new URL(request.url).searchParams.get("projectId");
        if (projectId === assembleId) await gate;
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderApp("/board?project=all");
    await screen.findByRole("link", { name: /Goblin work/ });

    await user.selectOptions(await projectMenu(), assembleId);
    await user.selectOptions(await projectMenu(), goblineryId);
    expect(
      await screen.findByRole("link", { name: /Goblin work/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Assemble work/ }),
    ).not.toBeInTheDocument();
    release();
    await waitFor(() =>
      expect(
        screen.queryByRole("link", { name: /Assemble work/ }),
      ).not.toBeInTheDocument(),
    );
  });

  it("keeps filtering when localStorage writes fail", async () => {
    seedProjects();
    db.items = [
      item("g", "Goblin work", {
        project: { id: goblineryId, name: "Goblinery" },
      }),
      item("a", "Assemble work", {
        number: 2,
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const original = localStorage.setItem.bind(localStorage);
    localStorage.setItem = (key, value) => {
      if (key === rememberedProjectKey) throw new Error("quota");
      original(key, value);
    };
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await user.selectOptions(await projectMenu(), goblineryId);
    localStorage.setItem = original;

    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        project: goblineryId,
      }),
    );
    expect(
      await screen.findByRole("link", { name: /Goblin work/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Assemble work/ }),
    ).not.toBeInTheDocument();
  });
});
