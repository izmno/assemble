import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { itemsQueryKey } from "@/lib/api/items";
import type { Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { renderApp } from "./render-app";

const created = "2026-12-01T00:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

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

function row(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt: minutesAgo(30),
    ...extra,
  };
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

describe("board columns", () => {
  it("shows one column per station in line order", async () => {
    db.authenticated = true;
    db.stations = [
      station("impl", "Implementation", 4),
      station("spec", "Spec", 3),
      station("input", "Input", 1),
      station("change", "Proposed change", 2),
    ];
    db.items = [
      row("a", "First input", { stationId: "input" }),
      row("b", "Second input", { stationId: "input" }),
      row("c", "A change", { stationId: "change" }),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Input - 2" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((heading) => heading.textContent),
    ).toEqual([
      "Input - 2",
      "Proposed change - 1",
      "Spec - 0",
      "Implementation - 0",
    ]);
    expect(
      screen.queryByRole("heading", { name: /Inbox/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Add a station on the Line to start moving items."),
    ).not.toBeInTheDocument();

    const board = screen.getByRole("heading", { name: "Board" });
    const container = board.parentElement?.parentElement;
    if (!container) throw new Error("missing board");
    expect(container).toHaveClass("flex", "w-full", "flex-col", "gap-6");
    expect(container.className).not.toContain("max-w-3xl");
    expect(container.className).not.toContain("mx-auto");

    const region = screen.getByRole("region", { name: "Board columns" });
    expect(region).toHaveClass(
      "flex",
      "items-stretch",
      "gap-4",
      "overflow-x-auto",
      "pb-2",
    );
    expect(screen.getByRole("region", { name: "Spec - 0" })).toHaveClass(
      "w-[304px]",
      "shrink-0",
    );
    expect(column("Spec - 0").getByText("No items")).toBeInTheDocument();
    expect(
      column("Implementation - 0").getByText("No items"),
    ).toBeInTheDocument();
    expect(column("Spec - 0").queryByRole("list")).not.toBeInTheDocument();

    const cards = column("Input - 2").getAllByRole("link");
    expect(cards[0]).toHaveTextContent("First input");
    expect(cards[1]).toHaveTextContent("Second input");
    expect(cards[0]).toHaveClass("bg-card", "text-left");
    expect(column("Input - 2").getByRole("list")).toHaveClass(
      "overflow-y-auto",
      "p-1",
      "max-h-[calc(100svh-12rem)]",
    );
    expect(cards[0]).toHaveClass("w-[280px]");
    expect(column("Proposed change - 1").getByRole("link")).toHaveTextContent(
      "A change",
    );
    for (const card of screen.getAllByRole("link", {
      name: /Ada Lovelace -/,
    })) {
      expect(card).not.toHaveAttribute("draggable");
    }
    expect(
      screen.queryByText("No items yet. Add the first one."),
    ).not.toBeInTheDocument();
  });

  it("puts an item in its station and inbox items in the inbox column", async () => {
    db.authenticated = true;
    db.stations = [
      station("review", "Review", 2),
      station("input", "Input", 1),
    ];
    db.items = [
      row("elsewhere", "In review", { stationId: "review" }),
      row("owned", "Owned item", { stationId: "input" }),
      row("loose", "Loose item", { stationId: null }),
      row("blank", "Blank station"),
      row("lost", "Lost item", {
        stationId: "00000000-0000-4000-8000-000000000099",
      }),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    const inboxTitles = column("Inbox - 2")
      .getAllByRole("link")
      .map((card) => card.textContent);
    expect(inboxTitles[0]).toContain("Loose item");
    expect(inboxTitles[1]).toContain("Blank station");
    expect(column("Input - 1").getByRole("link")).toHaveTextContent(
      "Owned item",
    );
    expect(column("Review - 1").getByRole("link")).toHaveTextContent(
      "In review",
    );
    expect(
      screen.queryByRole("link", { name: /Lost item/ }),
    ).not.toBeInTheDocument();
  });

  it("adds a new item at the top of the inbox column", async () => {
    db.authenticated = true;
    db.stations = [
      station("change", "Proposed change", 2),
      station("input", "Input", 1),
    ];
    db.items = [
      row("old", "Dark mode for the board", {
        stationId: "input",
        createdAt: minutesAgo(60),
      }),
    ];
    const user = userEvent.setup();
    renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Input - 1" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    const card = column("Inbox - 1").getByRole("link");
    expect(card).toHaveTextContent("Rate-limit login");
    expect(card).toHaveTextContent("Inbox");
    expect(card).not.toHaveTextContent("In progress");
    expect(column("Input - 1").getByRole("link")).toHaveTextContent(
      "Dark mode for the board",
    );
  });

  it("shows a status chip and how long the status has been in place", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1)];
    db.items = [
      row("moved", "Moved along", {
        stationId: "input",
        status: "in_progress",
        createdAt: minutesAgo(2 * 24 * 60),
        statusChangedAt: minutesAgo(5),
      }),
      row("review", "Ready for review", {
        stationId: "input",
        status: "awaiting_review",
        statusChangedAt: minutesAgo(10),
      }),
      row("edits", "Needs edits", {
        stationId: "input",
        status: "changes_requested",
      }),
      row("shipped", "Shipped", { stationId: "input", status: "done" }),
      row("legacy", "Legacy card", {
        stationId: "input",
        createdAt: minutesAgo(2),
      }),
    ];
    renderApp("/board");

    const moved = await screen.findByRole("link", { name: /Moved along/ });
    expect(moved).toHaveTextContent("Ada Lovelace - 5 min ago");
    expect(moved).not.toHaveTextContent("2 days ago");
    expect(
      screen.getByText("Awaiting review", { selector: "span" }),
    ).toHaveClass("bg-accent", "text-accent-foreground");
    expect(
      screen.getByText("Changes requested", { selector: "span" }),
    ).toHaveClass("bg-destructive/10", "text-destructive");
    expect(screen.getByText("Done", { selector: "span" })).toHaveClass(
      "bg-primary/10",
      "text-primary",
    );
    const inProgress = screen.getAllByText("In progress", { selector: "span" });
    expect(inProgress).toHaveLength(2);
    for (const chip of inProgress) {
      expect(chip).toHaveClass("bg-muted", "text-muted-foreground");
    }
    expect(screen.getByRole("link", { name: /Legacy card/ })).toHaveTextContent(
      "Ada Lovelace - 2 min ago",
    );
  });

  it("keeps the inbox and a hint when the line has no stations", async () => {
    db.authenticated = true;
    db.items = [row("a", "Rate-limit login", { createdAt: minutesAgo(2) })];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    const hint = screen.getByText(
      "Add a station on the Line to start moving items.",
    );
    expect(hint.tagName).toBe("P");
    expect(
      hint.compareDocumentPosition(
        screen.getByRole("heading", { name: "Inbox - 1" }),
      ) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: /Rate-limit login/ }),
    ).toHaveTextContent("Ada Lovelace - 2 min ago");
    expect(
      screen.queryByRole("region", { name: "Board columns" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("No items yet. Add the first one."),
    ).not.toBeInTheDocument();
  });

  it("shows the empty inbox hint when there are no items and no stations", async () => {
    db.authenticated = true;
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("No items yet. Add the first one."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Add a station on the Line to start moving items."),
    ).toBeInTheDocument();
  });

  it("opens a read-only panel from a station column", async () => {
    db.authenticated = true;
    db.stations = [
      station("input", "Input", 1),
      station("change", "Proposed change", 2),
    ];
    db.items = [
      row("new", "Rate-limit login", {
        stationId: "change",
        description: "Too many tries on the login form.",
        source: "https://example.com/x",
        createdAt: minutesAgo(2),
      }),
    ];
    const user = userEvent.setup();
    renderApp("/board");

    const change = await screen.findByRole("region", {
      name: "Proposed change - 1",
    });
    const card = within(change).getByRole("link", {
      name: /Rate-limit login/,
    });
    expect(card).toHaveAttribute("href", "/items/new");
    expect(card).not.toHaveAttribute("draggable");
    card.focus();
    await user.keyboard("{Enter}");

    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    await openDetailsTab();
    expect(
      screen.getByText("Too many tries on the login form."),
    ).toBeInTheDocument();
    const link = screen.getByRole("link", {
      name: "example.com",
    });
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

  it("falls back to the inbox when the stations request fails", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1)];
    db.items = [
      row("a", "Alpha", { stationId: "input" }),
      row("b", "Beta", { stationId: null }),
    ];
    server.use(
      http.get("/api/stations", () =>
        problem("The stations could not be loaded."),
      ),
    );
    renderApp("/board");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The stations could not be loaded.",
    );
    expect(
      screen.getByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Alpha/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Beta/ })).toBeInTheDocument();
    expect(
      screen.queryByText("Add a station on the Line to start moving items."),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Board columns" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Input/ }),
    ).not.toBeInTheDocument();
  });

  it("shows only the items alert when the items request fails", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1)];
    db.items = [row("a", "Alpha", { stationId: "input" })];
    server.use(
      http.get("/api/items", () => problem("The items could not be loaded.")),
    );
    renderApp("/board");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The items could not be loaded.",
    );
    expect(screen.queryByRole("heading", { level: 2 })).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Board columns" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Add a station on the Line to start moving items."),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("alert", { name: /stations/i }),
    ).not.toBeInTheDocument();
  });

  it("draws nothing under the header until both requests settle", async () => {
    db.authenticated = true;
    db.stations = [station("input", "Input", 1)];
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations", async () => {
        await gate;
        return HttpResponse.json({ stations: db.stations });
      }),
    );
    const { queryClient } = renderApp("/board");
    try {
      expect(
        await screen.findByRole("heading", { name: "Board" }),
      ).toBeInTheDocument();
      await waitFor(() => {
        expect(queryClient.getQueryData(itemsQueryKey)).toBeDefined();
      });
      expect(
        screen.queryByRole("heading", { level: 2 }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByText("Add a station on the Line to start moving items."),
      ).not.toBeInTheDocument();
      release();
      expect(
        await screen.findByRole("heading", { name: "Input - 0" }),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });
});
