import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Project, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const goblineryId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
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
  setViewportWidth(1280);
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
    description: extra.description ?? null,
    source: null,
    createdAt,
    stationId: extra.stationId === undefined ? specId : extra.stationId,
    status: extra.status ?? "awaiting_review",
    statusChangedAt: extra.statusChangedAt ?? createdAt,
    number: extra.number ?? 1,
    ...extra,
  };
}

function seedLine(items: MockItem[] = []) {
  db.authenticated = true;
  db.stations = [
    station(proposalId, "Change proposal", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
  ];
  db.items = items;
  db.messages = {};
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

function seedProjects(items: MockItem[] = []) {
  seedLine(items);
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
  return queries.filter(
    (query) =>
      query.get("status") === "awaiting_review" && query.get("limit") === "200",
  );
}

function column(name: string) {
  return within(screen.getByRole("region", { name }));
}

function problem(message: string) {
  return HttpResponse.json(
    { error: { code: "internal", message } },
    { status: 500 },
  );
}

describe("board column review", () => {
  it("BCOL-01 shows Review n under a station with waiting items and hides it otherwise", async () => {
    seedLine([
      item("inbox", "Inbox wait", {
        number: 1,
        stationId: null,
        status: "in_progress",
      }),
      item("p1", "Proposal wait", {
        number: 2,
        stationId: proposalId,
      }),
      item("p2", "Later proposal", {
        number: 3,
        stationId: proposalId,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
      item("s1", "Busy spec", {
        number: 4,
        stationId: specId,
        status: "in_progress",
      }),
    ]);
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Change proposal - 2" }),
    ).toBeInTheDocument();
    const proposal = column("Change proposal - 2");
    const review = proposal.getByRole("button", {
      name: "Review 2 at Change proposal",
    });
    expect(review).toHaveTextContent("Review 2");
    expect(
      review.compareDocumentPosition(
        screen.getByRole("heading", { name: "Change proposal - 2" }),
      ) & Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    expect(
      column("Inbox - 1").queryByRole("button", { name: /Review / }),
    ).not.toBeInTheDocument();
    expect(
      column("Spec - 1").queryByRole("button", { name: /Review / }),
    ).not.toBeInTheDocument();
    expect(
      column("Build - 0").queryByRole("button", { name: /Review / }),
    ).not.toBeInTheDocument();
  });

  it("BCOL-01 hides Review when the waiting count cannot load and keeps the Board", async () => {
    seedLine([
      item("p1", "Proposal wait", { number: 1, stationId: proposalId }),
    ]);
    server.use(
      http.get("/api/items", ({ request }) => {
        const params = new URL(request.url).searchParams;
        if (
          params.get("status") === "awaiting_review" &&
          params.get("limit") === "200"
        ) {
          return problem("The waiting items could not be loaded.");
        }
        return undefined;
      }),
    );
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Change proposal - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Proposal wait/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Review \d+ at / }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("BCOL-01 updates the button after item.changed", async () => {
    seedLine([]);
    renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Spec - 0" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Review \d+ at / }),
    ).not.toBeInTheDocument();

    db.items = [item("live", "Now waiting", { number: 8, stationId: specId })];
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
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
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
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Review 1 at Spec" }),
      ).not.toBeInTheDocument(),
    );
  });

  it("BCOL-02 counts every matching waiting item across pages and follows search and project", async () => {
    seedProjects(
      Array.from({ length: 230 }, (_, index) =>
        item(`wait-${index + 1}`, `Waiting ${index + 1}`, {
          number: index + 1,
          stationId: specId,
          project: { id: assembleId, name: "Assemble" },
          statusChangedAt: new Date(
            Date.UTC(2026, 0, 1, 0, index),
          ).toISOString(),
        }),
      ),
    );
    const queries = recordItemQueries();
    renderApp(`/board?project=${assembleId}`);

    expect(
      await screen.findByRole("button", { name: "Review 230 at Spec" }),
    ).toBeInTheDocument();
    const pages = waitingQueries(queries).filter(
      (query) => query.get("projectId") === assembleId,
    );
    expect(pages.length).toBe(2);
    expect(pages.every((query) => query.get("stationId") == null)).toBe(true);
    expect(pages[0]?.get("cursor")).toBeNull();
    expect(pages[1]?.get("cursor")).toBe("200");
    expect(
      screen.getByRole("heading", { name: "Spec - 200" }),
    ).toBeInTheDocument();
  });

  it("BCOL-02 limits the count and the started review to search and project", async () => {
    seedProjects([
      item("a1", "Login assemble", {
        number: 1,
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
        statusChangedAt: "2026-12-01T00:00:00.000Z",
      }),
      item("a2", "Other assemble", {
        number: 2,
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
      }),
      item("g1", "Login goblin", {
        number: 3,
        stationId: specId,
        project: { id: goblineryId, name: "Goblinery" },
      }),
    ]);
    const queries = recordItemQueries();
    const user = userEvent.setup();
    const { router } = renderApp(
      `/board?q=login&project=${assembleId}&stationId=${specId}`,
    );

    expect(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Other assemble/ }),
    ).not.toBeInTheDocument();
    const pages = waitingQueries(queries).filter(
      (query) =>
        query.get("q") === "login" && query.get("projectId") === assembleId,
    );
    expect(pages.length).toBeGreaterThan(0);
    expect(pages.every((query) => query.get("stationId") == null)).toBe(true);

    await user.click(screen.getByRole("button", { name: "Review 1 at Spec" }));
    expect(
      await screen.findByRole("heading", { name: /Login assemble/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 1")).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/a1");
  });

  it("BCOL-02 hides Review when search matches no waiting items", async () => {
    seedLine([item("s1", "Waiting spec", { number: 1, stationId: specId })]);
    renderApp("/board?q=zzz");

    expect(
      await screen.findByRole("heading", { name: "Spec - 0" }),
    ).toBeInTheDocument();
    expect(screen.getAllByText("No items match").length).toBeGreaterThan(0);
    expect(
      screen.queryByRole("button", { name: /Review \d+ at / }),
    ).not.toBeInTheDocument();
  });

  it("BCOL-03 hides Review when statuses omit awaiting review and shows it when awaiting review is chosen", async () => {
    seedLine([
      item("s1", "Waiting spec", { number: 1, stationId: specId }),
      item("s2", "Looking spec", {
        number: 2,
        stationId: specId,
        status: "inspecting",
      }),
      item("s3", "Busy spec", {
        number: 3,
        stationId: specId,
        status: "in_progress",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/board");
    expect(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    ).toBeInTheDocument();

    const chips = screen.getByRole("group", { name: "Status" });
    await user.click(
      within(chips).getByRole("button", { name: "In progress" }),
    );
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: /Review \d+ at / }),
      ).not.toBeInTheDocument(),
    );
    expect(
      await screen.findByRole("link", { name: /Busy spec/ }),
    ).toBeInTheDocument();

    await user.click(
      within(chips).getByRole("button", { name: "In progress" }),
    );
    await user.click(
      within(chips).getByRole("button", { name: "Awaiting review" }),
    );
    await user.click(within(chips).getByRole("button", { name: "Inspecting" }));
    expect(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Looking spec/ }),
    ).toBeInTheDocument();
  });

  it("BCOL-04 starts the column review longest-waiting first", async () => {
    seedLine([
      item("newer", "Newer wait", {
        number: 1,
        stationId: specId,
        statusChangedAt: "2026-12-03T00:00:00.000Z",
      }),
      item("older", "Older wait", {
        number: 9,
        stationId: specId,
        statusChangedAt: "2026-12-01T00:00:00.000Z",
      }),
      item("tie-high", "Tie high", {
        number: 8,
        stationId: specId,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
      item("tie-low", "Tie low", {
        number: 2,
        stationId: specId,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
      item("other", "Proposal wait", {
        number: 4,
        stationId: proposalId,
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await user.click(
      await screen.findByRole("button", { name: "Review 4 at Spec" }),
    );
    expect(
      await screen.findByRole("heading", { name: /Older wait/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/older");
    expect(router.state.location.search).toMatchObject({ review: 1 });
    expect(screen.getByText("Reviewing 1 of 4")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Reviewing 1 of 4" }));
    const list = await screen.findByRole("dialog", { name: "Review list" });
    expect(
      within(list)
        .getAllByRole("button")
        .map((button) => button.textContent),
    ).toEqual([
      expect.stringContaining("Older wait"),
      expect.stringContaining("Tie low"),
      expect.stringContaining("Tie high"),
      expect.stringContaining("Newer wait"),
    ]);
  });

  it("BCOL-05 returns to the same Board filters after Exit review", async () => {
    seedProjects([
      item("s1", "Login spec", {
        number: 1,
        stationId: specId,
        project: { id: assembleId, name: "Assemble" },
      }),
    ]);
    const user = userEvent.setup();
    const path = `/board?q=login&project=${assembleId}&status=awaiting_review,inspecting&stationId=${specId}`;
    const { router } = renderApp(path);
    await user.click(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    );
    expect(
      await screen.findByRole("navigation", { name: "Review" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
    expect(router.state.location.search).toMatchObject({
      q: "login",
      project: assembleId,
      status: "inspecting,awaiting_review",
      stationId: specId,
    });
    expect(screen.getByRole("searchbox", { name: "Search items" })).toHaveValue(
      "login",
    );
    expect(screen.getByText("Showing Spec")).toBeInTheDocument();
  });

  it("BCOL-05 returns to the same Board when the review ends", async () => {
    seedLine([item("s1", "Spec wait", { number: 1, stationId: specId })]);
    const user = userEvent.setup();
    const { router } = renderApp(`/board?stationId=${specId}`);
    await user.click(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    );
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to the Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
    expect(router.state.location.search).toMatchObject({ stationId: specId });
    expect(screen.getByText("Showing Spec")).toBeInTheDocument();
  });

  it("BCOL-06 opens a waiting card on the normal item page", async () => {
    seedLine([item("s1", "Waiting spec", { number: 1, stationId: specId })]);
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await user.click(await screen.findByRole("link", { name: /Waiting spec/ }));
    expect(
      await screen.findByRole("heading", { name: /Waiting spec/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/s1");
    expect(router.state.location.search).not.toMatchObject({ review: 1 });
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
  });
});
