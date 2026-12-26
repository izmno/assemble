import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

function item(n: number, title: string, extra: Partial<MockItem> = {}) {
  return {
    id: `item-${n}`,
    number: n,
    title,
    description: null,
    source: null,
    createdAt: new Date(Date.UTC(2026, 0, 1, 0, n)).toISOString(),
    ...extra,
  } satisfies MockItem;
}

function cardTitles() {
  return screen
    .getAllByRole("link", { name: /Ada Lovelace -/ })
    .map((card) => card.textContent ?? "");
}

function recordItemQueries() {
  const queries: URLSearchParams[] = [];
  server.events.on("request:start", ({ request }) => {
    const url = new URL(request.url);
    if (url.pathname === "/api/items") queries.push(url.searchParams);
  });
  return queries;
}

afterEach(() => {
  server.events.removeAllListeners();
});

function tableRows() {
  return within(screen.getByRole("table")).getAllByRole("row").slice(1);
}

describe("board search and status chips", () => {
  it("narrows the cards with the server search", async () => {
    db.authenticated = true;
    db.items = [item(2, "Inbox flow"), item(1, "Edit")];
    const queries = recordItemQueries();
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await screen.findByRole("link", { name: /Edit/ });

    await user.type(
      screen.getByRole("searchbox", { name: "Search items" }),
      "flow",
    );

    await waitFor(() =>
      expect(screen.queryByRole("link", { name: /Edit/ })).toBeNull(),
    );
    expect(cardTitles()).toEqual([expect.stringContaining("Inbox flow")]);
    expect(queries.some((query) => query.get("q") === "flow")).toBe(true);
    expect(router.state.location.search).toMatchObject({ q: "flow" });
  });

  it("shows only items with the picked statuses", async () => {
    db.authenticated = true;
    db.items = [
      item(3, "Waiting", { status: "awaiting_review" }),
      item(2, "Working", { status: "in_progress" }),
      item(1, "Turned down", { status: "rejected" }),
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await screen.findByRole("link", { name: /Working/ });

    const chips = screen.getByRole("group", { name: "Status" });
    await user.click(within(chips).getByRole("button", { name: "Rejected" }));
    await user.click(
      within(chips).getByRole("button", { name: "Awaiting review" }),
    );

    await waitFor(() =>
      expect(screen.queryByRole("link", { name: /Working/ })).toBeNull(),
    );
    expect(
      within(chips).getByRole("button", { name: "Awaiting review" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(cardTitles()).toHaveLength(2);
    expect(router.state.location.search).toMatchObject({
      status: "awaiting_review,rejected",
    });
  });

  it("restores the search from the URL", async () => {
    db.authenticated = true;
    db.items = [item(2, "Inbox flow"), item(1, "Edit")];
    renderApp("/board?q=flow");

    await screen.findByRole("link", { name: /Inbox flow/ });
    expect(screen.getByRole("searchbox", { name: "Search items" })).toHaveValue(
      "flow",
    );
    expect(screen.queryByRole("link", { name: /Edit/ })).toBeNull();
  });

  it("says when nothing matches", async () => {
    db.authenticated = true;
    db.items = [item(1, "Edit")];
    renderApp("/board?q=zzz");

    expect(await screen.findByText("No items match")).toBeInTheDocument();
  });
});

describe("items page", () => {
  it("is in the main navigation", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    const nav = await screen.findByRole("navigation", { name: "Primary" });

    await user.click(within(nav).getByRole("link", { name: "Items" }));

    expect(
      await screen.findByRole("heading", { name: "Items" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items");
  });

  it("lists items newest first, 50 at a time, with Load more", async () => {
    db.authenticated = true;
    db.stations = [
      {
        id: "spec",
        name: "Spec",
        artifact: "Spec",
        position: 1,
        createdAt: "2026-01-01T00:00:00.000Z",
      },
    ];
    db.items = Array.from({ length: 60 }, (_, index) =>
      item(60 - index, `Item ${60 - index}`, {
        stationId: index === 0 ? "spec" : null,
        status: index === 0 ? "awaiting_review" : "in_progress",
      }),
    );
    const queries = recordItemQueries();
    const user = userEvent.setup();
    renderApp("/items");

    const table = await screen.findByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((cell) => cell.textContent),
    ).toEqual(["#", "Title", "Station", "Status", "Changed"]);
    await waitFor(() => expect(tableRows()).toHaveLength(50));
    const first = within(tableRows()[0] as HTMLElement).getAllByRole("cell");
    expect(first.map((cell) => cell.textContent)).toEqual([
      "#60",
      "Item 60",
      "Spec",
      "Awaiting review",
      expect.any(String),
    ]);
    expect(tableRows()[1]).toHaveTextContent("Inbox");
    expect(queries.some((query) => query.get("limit") === "50")).toBe(true);

    await user.click(screen.getByRole("button", { name: "Load more" }));

    await waitFor(() => expect(tableRows()).toHaveLength(60));
    expect(tableRows()[59]).toHaveTextContent("Item 1");
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
    expect(queries.some((query) => query.get("cursor") === "50")).toBe(true);
  });

  it("restores the search and filters from the URL", async () => {
    db.authenticated = true;
    db.items = [
      item(3, "Inbox flow", { status: "done" }),
      item(2, "Other flow", { status: "in_progress" }),
      item(1, "Edit", { status: "done" }),
    ];
    renderApp("/items?q=flow&status=done&stationId=inbox");

    await waitFor(() => expect(tableRows()).toHaveLength(1));
    expect(tableRows()[0]).toHaveTextContent("Inbox flow");
    expect(screen.getByRole("searchbox", { name: "Search items" })).toHaveValue(
      "flow",
    );
    expect(screen.getByRole("combobox", { name: "Status" })).toHaveValue(
      "done",
    );
    expect(screen.getByRole("combobox", { name: "Station" })).toHaveValue(
      "inbox",
    );
  });

  it("puts the search and filters in the URL", async () => {
    db.authenticated = true;
    db.items = [
      item(2, "Inbox flow", { status: "done" }),
      item(1, "Edit", { status: "in_progress" }),
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/items");
    await waitFor(() => expect(tableRows()).toHaveLength(2));

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Status" }),
      "done",
    );
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Station" }),
      "inbox",
    );
    await user.type(
      screen.getByRole("searchbox", { name: "Search items" }),
      "flow",
    );

    await waitFor(() =>
      expect(router.state.location.search).toEqual({
        q: "flow",
        status: "done",
        stationId: "inbox",
      }),
    );
    await waitFor(() => expect(tableRows()).toHaveLength(1));
  });

  it("says when nothing matches", async () => {
    db.authenticated = true;
    db.items = [item(1, "Edit")];
    renderApp("/items?q=zzz");

    expect(await screen.findByText("No items match")).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("shows the server message when the list fails", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/items", () =>
        Response.json(
          { error: { code: "invalid_request", message: "invalid status" } },
          { status: 400 },
        ),
      ),
    );
    renderApp("/items");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "invalid status",
    );
  });
});

// renderApp drops the app's staleTime; these put it back, since the lists
// must refresh after a change even while still fresh.
function renderFresh(path: string) {
  const view = renderApp(path);
  view.queryClient.setDefaultOptions({
    queries: { retry: false, staleTime: 30_000 },
  });
  return view;
}

function go(view: ReturnType<typeof renderApp>, to: string) {
  act(() => {
    void view.router.navigate({ to });
  });
}

describe("items list after changes", () => {
  it("shows an item added on the Board when returning to Items", async () => {
    db.authenticated = true;
    db.items = [item(1, "Edit")];
    const user = userEvent.setup();
    const view = renderFresh("/items");
    await waitFor(() => expect(tableRows()).toHaveLength(1));

    go(view, "/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));
    await screen.findByRole("link", { name: /Rate-limit login/ });

    go(view, "/items");
    await waitFor(() => expect(tableRows()).toHaveLength(2));
    expect(tableRows()[0]).toHaveTextContent("Rate-limit login");
  });

  it("drops a deleted item from Items", async () => {
    db.authenticated = true;
    db.items = [item(2, "Rate-limit login"), item(1, "Edit")];
    const user = userEvent.setup();
    const view = renderFresh("/items");
    await waitFor(() => expect(tableRows()).toHaveLength(2));

    go(view, "/items/item-2");
    const actions = await screen.findByRole("button", {
      name: "Actions for Rate-limit login",
    });
    actions.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByRole("menuitem", { name: "Delete…" }));
    const dialog = await screen.findByRole("alertdialog", {
      name: "Delete this item?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));
    await screen.findByRole("heading", { name: /^Inbox/ });

    go(view, "/items");
    await waitFor(() => expect(tableRows()).toHaveLength(1));
    expect(tableRows()[0]).toHaveTextContent("Edit");
  });

  it("hides Load more until a changed filter has loaded", async () => {
    db.authenticated = true;
    db.items = Array.from({ length: 60 }, (_, index) =>
      item(60 - index, `Item ${60 - index}`, { status: "in_progress" }),
    );
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items", async ({ request }) => {
        if (new URL(request.url).searchParams.has("status")) await gate;
        return undefined;
      }),
    );
    const user = userEvent.setup();
    renderFresh("/items");
    await user.click(await screen.findByRole("button", { name: "Load more" }));
    await waitFor(() => expect(tableRows()).toHaveLength(60));

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Status" }),
      "in_progress",
    );

    expect(tableRows()).toHaveLength(60);
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
    release();
    expect(
      await screen.findByRole("button", { name: "Load more" }),
    ).toBeInTheDocument();
    expect(tableRows()).toHaveLength(50);
  });

  it("keeps one status when the URL names several", async () => {
    db.authenticated = true;
    db.items = [
      item(2, "Shipped", { status: "done" }),
      item(1, "Dropped", { status: "rejected" }),
    ];
    const { router } = renderFresh("/items?status=done,rejected");

    await waitFor(() => expect(tableRows()).toHaveLength(1));
    expect(tableRows()[0]).toHaveTextContent("Shipped");
    expect(screen.getByRole("combobox", { name: "Status" })).toHaveValue(
      "done",
    );
    expect(router.state.location.search).toEqual({ status: "done" });
  });
});
