import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Item, LineWorker, Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const NOW = "2026-12-13T15:00:00.000Z";
const in12m = "2026-12-13T15:12:00.000Z";
const live = "2099-01-01T00:00:00.000Z";
const createdAt = "2026-12-01T00:00:00.000Z";

const builderId = "11111111-1111-4111-8111-111111111111";
const inspectorId = "22222222-2222-4222-8222-222222222222";
const fallbackId = "33333333-3333-4333-8333-333333333333";
const omittedId = "44444444-4444-4444-8444-444444444444";
const blankId = "55555555-5555-4555-8555-555555555555";

const writer = { id: "7a10", name: "Proposal writer" };
const reviewer = { id: "8b21", name: "Spec reviewer" };
const account = "izmno"; // pragma: allowlist secret
const longName = "Proposal writer for quarterly planning and review notes!!!!!";

type Claim = NonNullable<Item["claim"]>;

class FakeEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];

  readonly url: string;
  readyState = FakeEventSource.CONNECTING;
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

  closed = false;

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

function station(): Station {
  return {
    id: "proposal",
    name: "Proposal",
    artifact: "Change proposal",
    position: 1,
    createdAt,
  };
}

function seedBoard(
  rows: Array<{
    id: string;
    title: string;
    number?: number;
    claim?: Claim | null;
  }>,
) {
  db.authenticated = true;
  db.items = rows.map((row) => ({
    id: row.id,
    title: row.title,
    description: null,
    source: null,
    createdAt: NOW,
    statusChangedAt: NOW,
    stationId: null,
    status: "in_progress",
    number: row.number,
    ...(row.claim === undefined ? {} : { claim: row.claim }),
  }));
}

function worker(
  itemId: string,
  itemNumber: number,
  by: string,
  role: LineWorker["role"],
  extras: Partial<LineWorker> = {},
): LineWorker {
  return { itemId, itemNumber, by, role, expiresAt: live, ...extras };
}

function summaryBody(working: LineWorker[], inProgress = working.length) {
  return {
    inbox: { waiting: 0 },
    stations: [
      {
        stationId: "proposal",
        counts: {
          in_progress: inProgress,
          changes_requested: 0,
          inspecting: 0,
          awaiting_review: 0,
          done: 0,
        },
        working,
      },
    ],
    sendBacks: [],
  };
}

function seedLine() {
  db.authenticated = true;
  db.stations = [station()];
}

function column(card: HTMLElement, label: string) {
  return within(card).getByRole("heading", { name: label })
    .parentElement as HTMLElement;
}

async function hover(user: ReturnType<typeof userEvent.setup>, node: Element) {
  await user.hover(node);
  return screen.findByRole("tooltip");
}

describe("named agent claims", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date(NOW));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows the agent name on the Line, Board card, and item page", async () => {
    seedLine();
    db.items = [
      {
        id: builderId,
        title: "Rate-limit login",
        description: null,
        source: null,
        createdAt: NOW,
        statusChangedAt: NOW,
        stationId: "proposal",
        status: "in_progress",
        number: 42,
        claim: {
          by: account,
          agent: writer,
          role: "builder",
          expiresAt: in12m,
        },
      },
      {
        id: inspectorId,
        title: "Check the spec",
        description: null,
        source: null,
        createdAt: NOW,
        statusChangedAt: NOW,
        stationId: "proposal",
        status: "inspecting",
        number: 7,
        claim: {
          by: account,
          agent: reviewer,
          role: "inspector",
          expiresAt: in12m,
        },
      },
    ];

    const line = renderApp("/line");
    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(
      await within(column(card, "WORKER")).findByText("Proposal writer on #42"),
    ).toBeInTheDocument();
    expect(
      within(column(card, "REVIEWED BY")).getByText("Spec reviewer on #7"),
    ).toBeInTheDocument();
    expect(screen.queryByText(`${account} on #42`)).not.toBeInTheDocument();
    line.unmount();

    const board = renderApp("/board");
    expect(
      await screen.findByText("Builder at work - Proposal writer - 12m"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Inspector at work - Spec reviewer - 12m"),
    ).toBeInTheDocument();
    board.unmount();

    renderApp(`/items/${builderId}`);
    expect(
      await screen.findByText("Builder at work - Proposal writer - 12m"),
    ).toBeInTheDocument();
  });

  it("falls back to the account name when the agent is null or omitted", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            worker(fallbackId, 43, account, "builder", { agent: null }),
            worker(omittedId, 44, account, "builder"),
          ]),
        ),
      ),
    );
    const line = renderApp("/line");
    expect(await screen.findByText(`${account} on #43`)).toBeInTheDocument();
    expect(screen.getByText(`${account} on #44`)).toBeInTheDocument();
    line.unmount();

    seedBoard([
      {
        id: fallbackId,
        title: "Null agent",
        claim: {
          by: account,
          agent: null,
          role: "builder",
          expiresAt: in12m,
        },
      },
      {
        id: omittedId,
        title: "Omitted agent",
        claim: { by: account, role: "builder", expiresAt: in12m },
      },
    ]);
    const board = renderApp("/board");
    expect(
      await screen.findAllByText(`Builder at work - ${account} - 12m`),
    ).toHaveLength(2);
    board.unmount();

    renderApp(`/items/${fallbackId}`);
    expect(
      await screen.findByText(`Builder at work - ${account} - 12m`),
    ).toBeInTheDocument();
  });

  it("shows the account on hover and keyboard focus, and names it for screen readers on the Line", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            worker(builderId, 42, account, "builder", { agent: writer }),
            worker(blankId, 8, "", "inspector", { agent: reviewer }),
          ]),
        ),
      ),
    );
    const line = renderApp("/line");
    const claim = await screen.findByRole("link", {
      name: `Proposal writer on #42, for ${account}`,
    });
    expect(claim).toHaveTextContent("Proposal writer on #42");
    expect(
      screen.getByRole("link", { name: "Spec reviewer on #8" }),
    ).toBeInTheDocument();

    expect(await hover(user, claim)).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
    await user.unhover(claim);
    await waitFor(() => {
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    });

    claim.focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
    claim.blur();
    await waitFor(() => {
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    });
    const blank = screen.getByRole("link", { name: "Spec reviewer on #8" });
    blank.focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Spec reviewer",
    );
    expect(screen.getByRole("tooltip")).not.toHaveTextContent(", for");
    line.unmount();

    seedBoard([
      {
        id: builderId,
        title: "Rate-limit login",
        claim: {
          by: account,
          agent: writer,
          role: "builder",
          expiresAt: in12m,
        },
      },
      {
        id: blankId,
        title: "Unknown account",
        claim: {
          by: "",
          agent: reviewer,
          role: "inspector",
          expiresAt: in12m,
        },
      },
    ]);
    const board = renderApp("/board");
    const badge = await screen.findByText(
      "Builder at work - Proposal writer - 12m",
    );
    expect(await hover(user, badge)).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
    await user.unhover(badge);
    const card = screen.getByRole("link", { name: /Rate-limit login/ });
    card.focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
    card.blur();
    await waitFor(() => {
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    });
    const unknown = screen.getByText("Inspector at work - Spec reviewer - 12m");
    await user.hover(unknown);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Spec reviewer",
    );
    expect(screen.getByRole("tooltip")).not.toHaveTextContent(", for");
    await user.unhover(unknown);
    screen.getByRole("link", { name: /Unknown account/ }).focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Spec reviewer",
    );
    board.unmount();

    renderApp(`/items/${builderId}`);
    const itemBadge = await screen.findByText(
      "Builder at work - Proposal writer - 12m",
    );
    expect(await hover(user, itemBadge)).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
    await user.unhover(itemBadge);
    const focusTarget =
      itemBadge.closest("[tabindex='0']") ?? itemBadge.parentElement;
    expect(focusTarget).toBeTruthy();
    (focusTarget as HTMLElement).focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      `Proposal writer, for ${account}`,
    );
  });

  it("omits the account on hover when the named-agent claim has an empty account", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    seedBoard([
      {
        id: blankId,
        title: "Unknown account",
        claim: {
          by: "",
          agent: reviewer,
          role: "inspector",
          expiresAt: in12m,
        },
      },
    ]);
    renderApp(`/items/${blankId}`);
    const badge = await screen.findByText(
      "Inspector at work - Spec reviewer - 12m",
    );
    expect(await hover(user, badge)).toHaveTextContent("Spec reviewer");
    expect(screen.getByRole("tooltip")).not.toHaveTextContent(", for");
    await user.unhover(badge);
    const focusTarget = badge.closest("[tabindex='0']") ?? badge.parentElement;
    (focusTarget as HTMLElement).focus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Spec reviewer",
    );
  });

  it("wraps a long agent name on the Line and on a Board card", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            worker(builderId, 42, account, "builder", {
              agent: { id: "long", name: longName },
            }),
          ]),
        ),
      ),
    );
    const line = renderApp("/line");
    const stationCard = await screen.findByRole("article", {
      name: "Proposal",
    });
    const workerCol = column(stationCard, "WORKER");
    const name = await within(workerCol).findByRole("link", {
      name: `${longName} on #42, for ${account}`,
    });
    expect(name).toHaveClass("break-words", "min-w-0", "max-w-full");
    expect(workerCol).toHaveClass("min-w-0");
    expect(name.className).not.toMatch(/\bwhitespace-nowrap\b/);
    line.unmount();

    seedBoard([
      {
        id: builderId,
        title: "Long agent",
        claim: {
          by: account,
          agent: { id: "long", name: longName },
          role: "builder",
          expiresAt: in12m,
        },
      },
    ]);
    renderApp("/board");
    const badge = await screen.findByText(
      `Builder at work - ${longName} - 12m`,
    );
    const boardCard = screen.getByRole("link", { name: /Long agent/ });
    expect(badge).toHaveClass("break-words", "min-w-0");
    expect(boardCard).toHaveClass("w-[280px]", "min-w-0");
    expect(boardCard.className).not.toMatch(/\bw-fit\b/);
  });

  it("keeps expiry minutes on a named-agent badge", async () => {
    seedBoard([
      {
        id: builderId,
        title: "Timed work",
        claim: {
          by: account,
          agent: writer,
          role: "builder",
          expiresAt: in12m,
        },
      },
    ]);
    renderApp("/board");
    expect(
      await screen.findByText("Builder at work - Proposal writer - 12m"),
    ).toBeInTheDocument();
  });
});

describe("named agent live updates", () => {
  beforeEach(() => {
    installed = globalThis.EventSource;
    FakeEventSource.reset();
    globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
  });

  afterEach(() => {
    globalThis.EventSource = installed;
  });

  it("shows a new named-agent claim on the Line without a reload and updates the building count", async () => {
    seedLine();
    db.items = [];
    renderApp("/line");
    expect(
      await screen.findByRole("link", { name: "0 building at Proposal" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/on #42/)).not.toBeInTheDocument();

    db.items = [
      {
        id: builderId,
        title: "Rate-limit login",
        description: null,
        source: null,
        createdAt,
        statusChangedAt: createdAt,
        stationId: "proposal",
        status: "in_progress",
        number: 42,
        claim: {
          by: account,
          agent: writer,
          role: "builder",
          expiresAt: live,
        },
      },
    ];
    act(() => {
      FakeEventSource.current().emit(
        "item.changed",
        JSON.stringify({
          itemId: builderId,
          stationId: "proposal",
          at: createdAt,
        }),
      );
    });

    const claim = await screen.findByRole("link", {
      name: `Proposal writer on #42, for ${account}`,
    });
    expect(claim).toHaveAttribute("href", `/items/${builderId}`);
    expect(
      await screen.findByRole("link", { name: "1 building at Proposal" }),
    ).toBeInTheDocument();
  });

  it("removes a named-agent claim from the Line when a live update clears it", async () => {
    seedLine();
    db.items = [
      {
        id: builderId,
        title: "Rate-limit login",
        description: null,
        source: null,
        createdAt,
        statusChangedAt: createdAt,
        stationId: "proposal",
        status: "in_progress",
        number: 42,
        claim: {
          by: account,
          agent: writer,
          role: "builder",
          expiresAt: live,
        },
      },
    ];
    renderApp("/line");
    expect(
      await screen.findByText("Proposal writer on #42"),
    ).toBeInTheDocument();

    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.claim = null;
    act(() => {
      FakeEventSource.current().emit(
        "item.changed",
        JSON.stringify({
          itemId: builderId,
          stationId: "proposal",
          at: createdAt,
        }),
      );
    });

    await waitFor(() => {
      expect(
        screen.queryByText("Proposal writer on #42"),
      ).not.toBeInTheDocument();
    });
    expect(
      screen.getByRole("link", { name: "1 building at Proposal" }),
    ).toBeInTheDocument();
  });
});
