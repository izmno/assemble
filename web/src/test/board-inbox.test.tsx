import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { renderApp } from "./render-app";

const created = "2026-12-01T00:00:00.000Z";

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-01-15T12:00:00.000Z"));
});

afterEach(() => {
  vi.useRealTimers();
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
    artifact: name,
    position,
    createdAt: created,
    ...(wipLimit === undefined ? {} : { wipLimit }),
  };
}

function row(id: string, title: string, stationId: string | null): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt: created,
    stationId,
    status: "in_progress",
    statusChangedAt: created,
  };
}

function open(stations: Station[], items: MockItem[], path = "/board") {
  db.authenticated = true;
  db.stations = stations;
  db.items = items;
  return renderApp(path);
}

function column(name: string) {
  return within(screen.getByRole("region", { name }));
}

function headings() {
  return screen
    .getAllByRole("heading", { level: 2 })
    .map((heading) => heading.textContent);
}

const change = () => station("change", "Change proposal", 1);
const spec = () => station("spec", "Spec", 2);

describe("board inbox column", () => {
  it("shows an inbox column left of the first station", async () => {
    open(
      [spec(), change()],
      [row("b", "Item B", "change"), row("a", "Item A", null)],
    );

    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(headings()).toEqual([
      "Inbox - 1",
      "Change proposal - 1",
      "Spec - 0",
    ]);
    expect(column("Inbox - 1").getByRole("link")).toHaveTextContent("Item A");
    expect(column("Change proposal - 1").getByRole("link")).toHaveTextContent(
      "Item B",
    );
    expect(column("Spec - 0").getByText("No items")).toBeInTheDocument();
    expect(column("Inbox - 1").queryByRole("img")).not.toBeInTheDocument();
  });

  it("counts only that station's items toward its WIP limit", async () => {
    open(
      [station("change", "Change proposal", 1, 1), spec()],
      [
        row("there", "On the station", "change"),
        row("in-1", "First inbox", null),
        row("in-2", "Second inbox", null),
      ],
    );

    expect(
      await screen.findByRole("heading", { name: "Change proposal 1 / 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "1 of 1 items, at the WIP limit" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /3 \/ 1/ }),
    ).not.toBeInTheDocument();
    expect(column("Change proposal 1 / 1").getAllByRole("link")).toHaveLength(
      1,
    );
    expect(column("Inbox - 2").getAllByRole("link")).toHaveLength(2);
  });

  it("shows an Inbox chip instead of the status", async () => {
    open([change()], [row("a", "Item A", null)]);

    const card = await screen.findByRole("link", { name: /Item A/ });
    expect(within(card).getByText("Inbox")).toHaveClass(
      "bg-muted",
      "text-muted-foreground",
    );
    expect(within(card).queryByText("In progress")).not.toBeInTheDocument();
  });

  it("hides the inbox column when every item is at a station", async () => {
    open([change(), spec()], [row("b", "Item B", "change")]);

    expect(
      await screen.findByRole("heading", { name: "Change proposal - 1" }),
    ).toBeInTheDocument();
    expect(headings()[0]).toBe("Change proposal - 1");
    expect(
      screen.queryByRole("heading", { name: /Inbox/ }),
    ).not.toBeInTheDocument();
  });

  it("shows an empty inbox column for the inbox filter", async () => {
    open([change()], [row("b", "Item B", "change")], "/board?stationId=inbox");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Showing Inbox")).toBeInTheDocument();
    expect(column("Inbox - 0").getByText("No items")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /Change proposal/ }),
    ).not.toBeInTheDocument();
  });

  it("keeps the inbox list when the line has no stations", async () => {
    open([], [row("a", "Item A", null), row("b", "Item B", null)]);

    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Add a station on the Line to start moving items."),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Item A/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Item B/ })).toBeInTheDocument();
    expect(
      screen.getAllByText("In progress", { selector: "span" }),
    ).toHaveLength(2);
    expect(
      screen.queryByRole("region", { name: "Board columns" }),
    ).not.toBeInTheDocument();
  });

  it("opens the item page from an inbox card", async () => {
    const user = userEvent.setup();
    const view = open(
      [change()],
      [
        {
          ...row("a", "Item A", null),
          description: "A note for the item page.",
        },
      ],
    );
    const card = await screen.findByRole("link", { name: /Item A/ });
    expect(card).toHaveAttribute("href", "/items/a");
    await user.click(card);

    expect(view.router.state.location.pathname).toBe("/items/a");
    expect(
      await screen.findByRole("heading", { name: "Item A" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Inbox")).toBeInTheDocument();
  });
});
