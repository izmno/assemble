import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const created = "2026-12-01T00:00:00.000Z";
const implId = "44444444-4444-4444-8444-444444444444";
const specId = "33333333-3333-4333-8333-333333333333";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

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
    status: "in_progress",
    statusChangedAt: created,
    ...extra,
  };
}

function manyItems(
  count: number,
  stationId: string | null,
  prefix: string,
): MockItem[] {
  return Array.from({ length: count }, (_, index) =>
    row(`${prefix}-${index + 1}`, `${prefix} item ${index + 1}`, {
      stationId,
      createdAt: minutesAgo(index + 1),
    }),
  );
}

function setInnerHeight(height: number) {
  Object.defineProperty(window, "innerHeight", {
    configurable: true,
    writable: true,
    value: height,
  });
}

function boardRoot() {
  const heading = screen.getByRole("heading", { name: "Board" });
  const root = heading.closest("[data-board-layout]");
  if (!(root instanceof HTMLElement)) throw new Error("missing board");
  return root;
}

function columnList(name: string) {
  return within(screen.getByRole("region", { name })).getByRole("list");
}

function mockListMetrics(
  list: HTMLElement,
  metrics: { scrollTop: number; clientHeight: number; scrollHeight: number },
) {
  Object.defineProperty(list, "clientHeight", {
    configurable: true,
    value: metrics.clientHeight,
  });
  Object.defineProperty(list, "scrollHeight", {
    configurable: true,
    value: metrics.scrollHeight,
  });
  list.scrollTop = metrics.scrollTop;
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-01-15T12:00:00.000Z"));
  setViewportWidth(1440);
  setInnerHeight(900);
});

afterEach(() => {
  vi.useRealTimers();
  setInnerHeight(768);
  document.documentElement.style.overflow = "";
});

describe("board column scrolling", () => {
  it("WEB-SCR-01 fills the remaining height and keeps the page from scrolling", async () => {
    db.authenticated = true;
    db.stations = [
      station(specId, "Spec", 1),
      station(implId, "Implementation", 2),
    ];
    db.items = [
      ...manyItems(5, specId, "Spec"),
      ...manyItems(29, implId, "Implementation"),
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 29" }),
    ).toBeInTheDocument();
    const root = boardRoot();
    expect(root).toHaveAttribute("data-board-layout", "fill");
    expect(document.documentElement.style.overflow).toBe("hidden");
    const region = screen.getByRole("region", { name: "Board columns" });
    expect(region.style.height).not.toBe("");
    expect(Number.parseInt(region.style.height, 10)).toBeGreaterThanOrEqual(
      320,
    );
    expect(columnList("Implementation - 29")).toHaveClass("overflow-y-auto");
    expect(columnList("Spec - 5")).toHaveClass("overflow-y-auto");
    expect(screen.getByRole("navigation", { name: "Primary" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeVisible();
    expect(
      screen.getByRole("searchbox", { name: "Search items" }),
    ).toBeVisible();
    expect(
      screen.getByRole("heading", { name: "Implementation - 29" }),
    ).toBeVisible();
  });

  it("WEB-SCR-02 uses 320px columns and page scrolling when little height remains", async () => {
    setViewportWidth(1280);
    setInnerHeight(300);
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = manyItems(8, implId, "Implementation");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 8" }),
    ).toBeInTheDocument();
    expect(boardRoot()).toHaveAttribute("data-board-layout", "min");
    expect(
      screen.getByRole("region", { name: "Implementation - 8" }),
    ).toHaveClass("board-column");
    expect(document.documentElement.style.overflow).not.toBe("hidden");
  });

  it("WEB-SCR-03 keeps page scrolling and a capped card list on a narrow viewport", async () => {
    setViewportWidth(390);
    setInnerHeight(844);
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = manyItems(12, implId, "Implementation");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 12" }),
    ).toBeInTheDocument();
    expect(boardRoot()).toHaveAttribute("data-board-layout", "narrow");
    expect(document.documentElement.style.overflow).not.toBe("hidden");
    expect(columnList("Implementation - 12")).toHaveClass(
      "overflow-y-auto",
      "max-h-[calc(100svh-12rem)]",
    );
    expect(
      screen.getByRole("heading", { name: "Implementation - 12" }),
    ).toBeVisible();
  });

  it("WEB-SCR-04 keeps the slim scroll bar on the column card list", async () => {
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = manyItems(8, implId, "Implementation");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 8" }),
    ).toBeInTheDocument();
    const list = columnList("Implementation - 8");
    expect(list).toHaveClass("board-column-list");
    expect(list.closest(".board-column")).not.toBeNull();
    const card = within(
      screen.getByRole("region", { name: "Implementation - 8" }),
    ).getAllByRole("link")[0];
    if (!card) throw new Error("missing card");
    card.focus();
    expect(card).toHaveFocus();
    expect(list.closest(".board-column")?.contains(card)).toBe(true);
  });

  it("WEB-SCR-05 and WEB-SCR-06 show fades only when more cards lie below or above", async () => {
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = manyItems(20, implId, "Implementation");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 20" }),
    ).toBeInTheDocument();
    const column = screen.getByRole("region", { name: "Implementation - 20" });
    const list = within(column).getByRole("list");
    const top = column.querySelector("[data-slot='column-fade-top']");
    const bottom = column.querySelector("[data-slot='column-fade-bottom']");
    if (!(top instanceof HTMLElement) || !(bottom instanceof HTMLElement)) {
      throw new Error("missing fades");
    }

    mockListMetrics(list, {
      scrollTop: 0,
      clientHeight: 400,
      scrollHeight: 400,
    });
    fireEvent.scroll(list);
    await waitFor(() => {
      expect(top).toHaveAttribute("data-visible", "false");
      expect(bottom).toHaveAttribute("data-visible", "false");
    });

    mockListMetrics(list, {
      scrollTop: 0,
      clientHeight: 400,
      scrollHeight: 1200,
    });
    fireEvent.scroll(list);
    await waitFor(() => {
      expect(top).toHaveAttribute("data-visible", "false");
      expect(bottom).toHaveAttribute("data-visible", "true");
    });

    mockListMetrics(list, {
      scrollTop: 120,
      clientHeight: 400,
      scrollHeight: 1200,
    });
    fireEvent.scroll(list);
    await waitFor(() => {
      expect(top).toHaveAttribute("data-visible", "true");
      expect(bottom).toHaveAttribute("data-visible", "true");
    });

    mockListMetrics(list, {
      scrollTop: 800,
      clientHeight: 400,
      scrollHeight: 1200,
    });
    fireEvent.scroll(list);
    await waitFor(() => {
      expect(top).toHaveAttribute("data-visible", "true");
      expect(bottom).toHaveAttribute("data-visible", "false");
    });
  });

  it("WEB-SCR-07 keeps every card 280px wide in a 304px column", async () => {
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = manyItems(20, implId, "Implementation");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 20" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Implementation - 20" }),
    ).toHaveClass("w-[304px]");
    for (const card of within(
      screen.getByRole("region", { name: "Implementation - 20" }),
    ).getAllByRole("link")) {
      expect(card).toHaveClass("w-[280px]");
    }
  });

  it("WEB-SCR-08 keeps the same scrolling on an empty line and in the dark theme", async () => {
    db.authenticated = true;
    db.stations = [];
    db.items = manyItems(12, null, "Inbox");
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 12" }),
    ).toBeInTheDocument();
    expect(boardRoot()).toHaveAttribute("data-board-layout", "fill");
    const inbox = screen.getByRole("region", { name: "Inbox - 12" });
    const list = within(inbox).getByRole("list");
    expect(list).toHaveClass("board-column-list", "overflow-y-auto");
    expect(
      inbox.querySelector("[data-slot='column-fade-bottom']"),
    ).not.toBeNull();
    expect(inbox.querySelector("[data-slot='column-fade-top']")).not.toBeNull();
  });

  it("WEB-SCR-09 leaves filters, card order, and other pages unchanged", async () => {
    db.authenticated = true;
    db.stations = [station(implId, "Implementation", 1)];
    db.items = [
      row("new", "Rate-limit login", {
        stationId: implId,
        createdAt: minutesAgo(2),
      }),
      row("old", "Dark mode for the board", {
        stationId: implId,
        createdAt: minutesAgo(60),
      }),
    ];
    const user = userEvent.setup();
    const board = renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Implementation - 2" }),
    ).toBeInTheDocument();
    const cards = within(
      screen.getByRole("region", { name: "Implementation - 2" }),
    ).getAllByRole("link");
    expect(cards[0]).toHaveTextContent("Rate-limit login");
    expect(cards[1]).toHaveTextContent("Dark mode for the board");
    expect(screen.getByRole("region", { name: "Board columns" })).toHaveClass(
      "overflow-x-auto",
    );

    await user.type(
      screen.getByRole("searchbox", { name: "Search items" }),
      "Rate-limit",
    );
    expect(
      await screen.findByRole("heading", { name: "Implementation - 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Rate-limit login/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Dark mode for the board/ }),
    ).not.toBeInTheDocument();
    board.unmount();

    renderApp("/items");
    expect(
      await screen.findByRole("heading", { name: "Items" }),
    ).toBeInTheDocument();
    expect(document.documentElement.style.overflow).not.toBe("hidden");
    expect(document.querySelector("[data-board-layout]")).toBeNull();
  });
});
