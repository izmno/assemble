import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Project, Station } from "@/lib/api/types";
import { rememberProjectFilter } from "@/lib/project-filter";
import { formatRelativeTime } from "@/lib/relative-time";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const goblineryId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const unknownId = "00000000-0000-4000-8000-000000000099";
const proposalId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";

class FakeEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];

  readonly url: string;
  readyState = FakeEventSource.CONNECTING;
  closed = false;
  onopen: ((event: Event) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  private listeners = new Map<string, Set<(event: Event) => void>>();

  constructor(url: string | URL) {
    this.url = String(url);
    FakeEventSource.instances.push(this);
  }

  static reset() {
    FakeEventSource.instances = [];
  }

  static current(): FakeEventSource {
    const source = FakeEventSource.instances.find((item) => !item.closed);
    if (!source) throw new Error("expected an open event stream");
    return source;
  }

  addEventListener(type: string, listener: (event: Event) => void) {
    const set = this.listeners.get(type) ?? new Set();
    set.add(listener);
    this.listeners.set(type, set);
  }

  emit(type: string, data: string) {
    const event = new MessageEvent(type, { data });
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }

  close() {
    this.readyState = FakeEventSource.CLOSED;
    this.closed = true;
  }
}

let installed: typeof EventSource;

beforeEach(() => {
  installed = globalThis.EventSource;
  FakeEventSource.reset();
  globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
});

afterEach(() => {
  cleanup();
  globalThis.EventSource = installed;
  server.events.removeAllListeners();
});

function project(id: string, name: string): Project {
  return { id, name, description: null, lineId: null, createdAt };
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
    description: null,
    source: null,
    createdAt,
    stationId: extra.stationId === undefined ? specId : extra.stationId,
    status: extra.status ?? "awaiting_review",
    statusChangedAt: extra.statusChangedAt ?? createdAt,
    number: extra.number ?? 1,
    ...extra,
  };
}

function seedLine() {
  db.authenticated = true;
  db.stations = [
    station(proposalId, "Proposal", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
  ];
}

function seedProjects() {
  seedLine();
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

function waitingQueries(queries: URLSearchParams[]) {
  return queries.filter((query) => query.get("status") === "awaiting_review");
}

async function primaryNav() {
  return screen.findByRole("navigation", { name: "Primary" });
}

function navLabels(nav: HTMLElement) {
  return within(nav)
    .getAllByRole("link")
    .map((link) => link.textContent);
}

describe("review page", () => {
  it("REV-01 puts Review first in the primary navigation on desktop and phone", async () => {
    seedLine();
    setViewportWidth(1280);
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    const desktop = await primaryNav();
    expect(navLabels(desktop)[0]).toBe("Review");
    expect(navLabels(desktop)).toEqual([
      "Review",
      "Line",
      "Board",
      "Items",
      "Projects",
      "Settings",
    ]);

    await user.click(within(desktop).getByRole("link", { name: "Review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
    await waitFor(() => expect(document.title).toBe("Review · Assemble"));

    cleanup();
    seedLine();
    setViewportWidth(390);
    renderApp("/line");
    await user.click(await screen.findByRole("button", { name: "Menu" }));
    const phone = await primaryNav();
    expect(navLabels(phone)).toEqual([
      "Review",
      "Line",
      "Board",
      "Items",
      "Projects",
      "Settings",
    ]);
  });

  it("REV-01 sends a signed-out visit to /review to sign-in", async () => {
    renderApp("/review");
    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/review",
    );
  });

  it("REV-02 shows the all-projects waiting count in the Review link", async () => {
    seedProjects();
    db.items = [
      item("a", "Assemble wait", {
        number: 1,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("g", "Goblin wait", {
        number: 2,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    rememberProjectFilter(assembleId);
    renderApp("/review");

    expect(
      await screen.findByRole("link", { name: "Review (2)" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
  });

  it("REV-02 omits the count when nothing waits or the count cannot load", async () => {
    seedLine();
    renderApp("/line");
    expect(
      await screen.findByRole("link", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Review \(/ }),
    ).not.toBeInTheDocument();

    cleanup();
    seedLine();
    db.items = [item("one", "Waiting")];
    server.use(
      http.get("/api/items", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    renderApp("/line");
    expect(
      await screen.findByRole("link", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Review \(/ }),
    ).not.toBeInTheDocument();
  });

  it("REV-03 REV-04 lists waiting items by station in review order", async () => {
    seedLine();
    const older = "2026-12-01T08:00:00.000Z";
    const newer = "2026-12-03T08:00:00.000Z";
    db.items = [
      item("spec-new", "Newer spec", {
        number: 4,
        stationId: specId,
        statusChangedAt: newer,
      }),
      item("spec-old", "Older spec", {
        number: 2,
        stationId: specId,
        statusChangedAt: older,
      }),
      item("proposal", "Proposal wait", {
        number: 1,
        stationId: proposalId,
        statusChangedAt: newer,
      }),
      item("build-busy", "Still building", {
        number: 5,
        stationId: buildId,
        status: "in_progress",
      }),
    ];
    renderApp("/review");

    expect(
      await screen.findByText("3 items wait for a decision."),
    ).toBeInTheDocument();
    const headings = screen
      .getAllByRole("heading", { level: 2 })
      .map((heading) => heading.textContent);
    expect(headings).toEqual(["Proposal 1 waiting", "Spec 2 waiting"]);
    expect(
      screen.queryByRole("heading", { name: /Build/ }),
    ).not.toBeInTheDocument();

    const proposal = screen.getByRole("region", { name: "Proposal 1 waiting" });
    const spec = screen.getByRole("region", { name: "Spec 2 waiting" });
    expect(
      within(proposal).getByRole("link", { name: /#1 Proposal wait/ }),
    ).toHaveAttribute("href", "/items/proposal");
    expect(
      within(spec)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      expect.stringContaining("#2 Older spec"),
      expect.stringContaining("#4 Newer spec"),
    ]);
    expect(
      within(spec).getByText(formatRelativeTime(older)),
    ).toBeInTheDocument();
  });

  it("REV-03 sorts a waiting-since tie by lower item number", async () => {
    seedLine();
    const same = "2026-12-02T00:00:00.000Z";
    db.items = [
      item("high", "Higher number", {
        number: 9,
        statusChangedAt: same,
      }),
      item("low", "Lower number", {
        number: 3,
        statusChangedAt: same,
      }),
    ];
    renderApp("/review");
    const spec = await screen.findByRole("region", { name: "Spec 2 waiting" });
    expect(
      within(spec)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      expect.stringContaining("#3 Lower number"),
      expect.stringContaining("#9 Higher number"),
    ]);
  });

  it("REV-04 uses createdAt when statusChangedAt is missing", async () => {
    seedLine();
    const added = "2026-11-20T00:00:00.000Z";
    db.items = [
      item("missing", "No status time", {
        number: 7,
        createdAt: added,
        statusChangedAt: undefined,
      }),
    ];
    renderApp("/review");
    const row = await screen.findByRole("link", { name: /#7 No status time/ });
    expect(row).toHaveTextContent(formatRelativeTime(added));
  });

  it("REV-05 shows three items and hides the rest behind more", async () => {
    seedLine();
    db.items = [1, 2, 3].map((n) =>
      item(`three-${n}`, `Three ${n}`, {
        number: n,
        statusChangedAt: `2026-12-0${n}T00:00:00.000Z`,
      }),
    );
    renderApp("/review");
    expect(
      await screen.findByRole("region", { name: "Spec 3 waiting" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /more/ }),
    ).not.toBeInTheDocument();

    cleanup();
    seedLine();
    db.items = [1, 2, 3, 4].map((n) =>
      item(`four-${n}`, `Four ${n}`, {
        number: n,
        statusChangedAt: `2026-12-0${n}T00:00:00.000Z`,
      }),
    );
    const user = userEvent.setup();
    renderApp("/review");
    const spec = await screen.findByRole("region", { name: "Spec 4 waiting" });
    expect(within(spec).getAllByRole("link")).toHaveLength(3);
    expect(
      within(spec).queryByRole("link", { name: /#4 Four 4/ }),
    ).not.toBeInTheDocument();
    const more = within(spec).getByRole("button", { name: "1 more" });
    expect(more).toHaveAttribute("aria-expanded", "false");
    await user.click(more);
    expect(more).toHaveAttribute("aria-expanded", "true");
    expect(
      within(spec).getByRole("link", { name: /#4 Four 4/ }),
    ).toBeInTheDocument();
    expect(within(spec).getAllByRole("link")).toHaveLength(4);
  });

  it("REV-06 REV-07 covers empty, project, and other-project lines", async () => {
    seedProjects();
    renderApp("/review");
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/wait in other projects/),
    ).not.toBeInTheDocument();

    cleanup();
    seedProjects();
    db.items = [
      item("g1", "Goblin 1", {
        number: 1,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    renderApp("/review");
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();

    cleanup();
    seedProjects();
    db.items = [1, 2, 3, 4].map((n) =>
      item(`g-${n}`, `Goblin ${n}`, {
        number: n,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    );
    const user = userEvent.setup();
    renderApp(`/review?project=${assembleId}`);
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("4 items wait in other projects."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("combobox", { name: "Project" }),
    ).toHaveValue(assembleId);

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Project" }),
      goblineryId,
    );
    expect(
      await screen.findByText("4 items wait for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/wait in other projects/),
    ).not.toBeInTheDocument();

    cleanup();
    seedProjects();
    db.items = [
      item("a", "Assemble wait", {
        number: 1,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("g", "Goblin wait", {
        number: 2,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    renderApp(`/review?project=${assembleId}`);
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/wait in other projects/),
    ).not.toBeInTheDocument();

    cleanup();
    seedProjects();
    db.items = [
      item("g", "Goblin wait", {
        number: 1,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ];
    renderApp("/review?project=none");
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("1 item waits in other projects."),
    ).toBeInTheDocument();
  });

  it("REV-06 shows the unknown project notice and can show all projects", async () => {
    seedProjects();
    db.items = [
      item("a", "Assemble wait", {
        project: { id: assembleId, name: "Assemble" },
      }),
    ];
    const user = userEvent.setup();
    const { router } = renderApp(`/review?project=${unknownId}`);
    expect(
      await screen.findByText("This project does not exist"),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show all projects" }));
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({ project: "all" }),
    );
  });

  it("REV-08 updates the page and nav count after item.changed", async () => {
    seedLine();
    renderApp("/review");
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Review" })).toBeInTheDocument();

    db.items = [item("live", "Now waiting", { number: 8 })];
    act(() => {
      FakeEventSource.current().emit(
        "item.changed",
        JSON.stringify({
          itemId: "live",
          stationId: specId,
          at: createdAt,
        }),
      );
    });
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /#8 Now waiting/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Review (1)" }),
    ).toBeInTheDocument();

    db.items = [];
    act(() => {
      FakeEventSource.current().emit(
        "item.changed",
        JSON.stringify({
          itemId: "live",
          stationId: specId,
          at: createdAt,
        }),
      );
    });
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Review" })).toBeInTheDocument();
  });

  it("REV-09 shows the load failure and Retry for items and stations", async () => {
    seedLine();
    db.items = [item("one", "Waiting")];
    server.use(
      http.get("/api/items", () =>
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
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Review" })).toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Review (1)" }),
    ).toBeInTheDocument();

    cleanup();
    seedLine();
    db.items = [item("one", "Waiting")];
    server.use(
      http.get("/api/stations", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    renderApp("/review");
    expect(
      await screen.findByText(
        "Could not load the items that wait for a decision.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByText("1 item waits for a decision."),
    ).toBeInTheDocument();
  });

  it("REV-10 paginates the complete waiting list and shares one query", async () => {
    seedLine();
    db.items = Array.from({ length: 230 }, (_, index) =>
      item(`wait-${index + 1}`, `Waiting ${index + 1}`, {
        number: index + 1,
        statusChangedAt: new Date(Date.UTC(2026, 0, 1, 0, index)).toISOString(),
      }),
    );
    const queries = recordItemQueries();
    const user = userEvent.setup();
    renderApp("/review");

    expect(
      await screen.findByText("230 items wait for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Review (230)" }),
    ).toBeInTheDocument();
    const pages = waitingQueries(queries);
    expect(pages.length).toBe(2);
    expect(pages.every((query) => query.get("limit") === "200")).toBe(true);
    expect(pages.every((query) => query.get("projectId") == null)).toBe(true);
    expect(pages[0]?.get("cursor")).toBeNull();
    expect(pages[1]?.get("cursor")).toBe("200");

    const spec = screen.getByRole("region", { name: "Spec 230 waiting" });
    expect(within(spec).getAllByRole("link")).toHaveLength(3);
    await user.click(within(spec).getByRole("button", { name: "227 more" }));
    expect(within(spec).getAllByRole("link")).toHaveLength(230);
    expect(
      within(spec).getByRole("link", { name: /#230 Waiting 230/ }),
    ).toBeInTheDocument();
  });

  it("REV-11 leaves the landing page, Board, and Items unchanged", async () => {
    seedLine();
    db.items = [
      item("wait", "Waiting item", { number: 1 }),
      item("busy", "Busy item", { number: 2, status: "in_progress" }),
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/");
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line");

    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: /Waiting item/ }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Items" }));
    expect(
      await screen.findByRole("heading", { name: "Items" }),
    ).toBeInTheDocument();
    expect(await screen.findByText("Waiting item")).toBeInTheDocument();
    expect(screen.getByText("Busy item")).toBeInTheDocument();
  });
});
