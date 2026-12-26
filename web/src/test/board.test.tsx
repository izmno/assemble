import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { renderApp } from "./render-app";

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

const fixedNow = new Date("2026-01-15T12:00:00.000Z");

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(fixedNow);
});

afterEach(() => {
  vi.useRealTimers();
});

describe("board", () => {
  it("shows an empty inbox and the add button", async () => {
    db.authenticated = true;
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add item" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("No items yet. Add the first one."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Nothing to review/)).not.toBeInTheDocument();
  });

  it("lists item cards newest first", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "new",
        title: "Rate-limit login",
        description: "Too many tries on the login form.",
        source: "https://example.com/x",
        createdAt: minutesAgo(2),
      },
      {
        id: "old",
        title: "Dark mode for the board",
        description: null,
        source: null,
        createdAt: minutesAgo(60 * 26),
      },
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    const cards = screen.getAllByRole("link", { name: /Ada Lovelace -/ });
    expect(cards[0]).toHaveTextContent("Rate-limit login");
    expect(cards[0]).toHaveTextContent("Ada Lovelace - 2 min ago");
    expect(cards[1]).toHaveTextContent("Dark mode for the board");
    expect(screen.queryByText(/Nothing to review/)).not.toBeInTheDocument();
  });

  it("keeps add disabled until the title has text, and escape does not create", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));

    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const submit = within(dialog).getByRole("button", { name: "Add item" });
    expect(submit).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Title"), "   ");
    expect(submit).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    expect(submit).toBeEnabled();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("cancel closes the dialog without creating an item", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("adds a card at the top of inbox without leaving the page", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "old",
        title: "Dark mode for the board",
        description: null,
        source: null,
        createdAt: minutesAgo(60),
      },
    ];
    const user = userEvent.setup();
    renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.type(
      within(dialog).getByLabelText("Description"),
      "Too many tries on the login form.",
    );
    await user.type(
      within(dialog).getByLabelText("Source link"),
      "https://example.com/x",
    );
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    const cards = screen.getAllByRole("link", { name: /Ada Lovelace -/ });
    expect(cards[0]).toHaveTextContent("Rate-limit login");
    expect(cards[1]).toHaveTextContent("Dark mode for the board");
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
  });

  it("keeps the dialog and the entered values when save fails", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Bad link");
    await user.type(
      within(dialog).getByLabelText("Source link"),
      "javascript:alert(1)",
    );
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(await within(dialog).findByRole("alert")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Title")).toHaveValue("Bad link");
    expect(within(dialog).getByLabelText("Source link")).toHaveValue(
      "javascript:alert(1)",
    );
    expect(
      screen.getByRole("dialog", { name: "Add item" }),
    ).toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("keeps the dialog open when the network fails", async () => {
    db.authenticated = true;
    server.use(http.post("/api/items", () => HttpResponse.error()));
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      /could not add the item/i,
    );
    expect(within(dialog).getByLabelText("Title")).toHaveValue(
      "Rate-limit login",
    );
  });

  it("opens the item page from a card", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "new",
        title: "Rate-limit login",
        description: "Too many tries on the login form.",
        source: "https://example.com/x",
        createdAt: minutesAgo(2),
      },
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    const card = await screen.findByRole("link", { name: /Rate-limit login/ });
    expect(card).toHaveAttribute("href", "/items/new");
    await user.click(card);

    expect(router.state.location.pathname).toBe("/items/new");
    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    await openDetailsTab();
    expect(
      screen.getByText("Too many tries on the login form."),
    ).toBeInTheDocument();
    const link = screen.getByRole("link", { name: "example.com" });
    expect(link).toHaveAttribute("href", "https://example.com/x");
    expect(link).toHaveAttribute("target", "_blank");
    expect(
      screen.getByRole("button", { name: /Actions for / }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^(move|delete)/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("dialog", { name: "Rate-limit login" }),
    ).not.toBeInTheDocument();
  });
});

const created = "2026-12-01T00:00:00.000Z";

function placed(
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
    createdAt: created,
    stationId,
    status,
    statusChangedAt: created,
  };
}

function boardStations() {
  db.authenticated = true;
  db.stations = [
    {
      id: "input",
      name: "Input",
      artifact: "Input entry",
      position: 1,
      createdAt: created,
    },
    {
      id: "spec",
      name: "Spec",
      artifact: "Spec page",
      position: 2,
      createdAt: created,
    },
  ];
  db.items = [
    placed("spec-work", "Spec work", "spec"),
    placed("done-work", "Done work", "spec", "done"),
    placed("input-work", "Input work", "input"),
    placed("inbox-work", "Inbox work", null),
    placed("lost-work", "Lost work", "00000000-0000-4000-8000-000000000099"),
  ];
}

describe("board station filter", () => {
  it("shows one station and returns to every column", async () => {
    boardStations();
    const user = userEvent.setup();
    renderApp("/board?stationId=spec");

    expect(await screen.findByText("Showing Spec")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Spec work/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Done work/ })).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Input/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Input work/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Inbox work/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Lost work/ }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Show all stations" }));
    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Input - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Showing Spec")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Show all stations" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Inbox work/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Lost work/ }),
    ).not.toBeInTheDocument();
  });

  it("keeps every column when the station is not on the line", async () => {
    boardStations();
    const user = userEvent.setup();
    renderApp("/board?stationId=00000000-0000-4000-8000-000000000099");

    expect(
      await screen.findByText("That station is not on the line."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Input - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: "Show all stations" }));
    expect(
      screen.queryByText("That station is not on the line."),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Input - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
  });

  it.each([
    "/board",
    "/board?stationId=",
    "/board?stationId=1",
    "/board?stationId=true",
    "/board?stationId=null",
    "/board?extra=no",
  ])("leaves the board unchanged for %s", async (path) => {
    boardStations();
    renderApp(path);

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Input - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Spec - 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Showing /)).not.toBeInTheDocument();
    expect(
      screen.queryByText("That station is not on the line."),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Show all stations" }),
    ).not.toBeInTheDocument();
  });
});

describe("preserved pages", () => {
  it("still renders the line page", async () => {
    db.authenticated = true;
    renderApp("/line");
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
  });
});
