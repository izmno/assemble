import { act, screen, waitFor, within } from "@testing-library/react";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { LineWorker, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";
const NOW = "2026-12-25T12:00:00.000Z";
const in30s = "2026-12-25T12:00:30.000Z";
const in60s = "2026-12-25T12:01:00.000Z";
const expired = "2026-12-25T11:59:59.000Z";
const live = "2099-01-01T00:00:00.000Z";

const zeroCounts = {
  in_progress: 0,
  changes_requested: 0,
  inspecting: 0,
  awaiting_review: 0,
  done: 0,
};

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
}

function item(
  id: string,
  extras: Partial<MockItem> & { stationId?: string | null } = {},
): MockItem {
  return {
    id,
    title: id,
    description: null,
    source: null,
    createdAt,
    stationId: extras.stationId ?? "proposal",
    statusChangedAt: createdAt,
    status: "in_progress",
    ...extras,
  };
}

function worker(
  itemId: string,
  itemNumber: number,
  by: string,
  role: LineWorker["role"],
  expiresAt: string,
): LineWorker {
  return { itemId, itemNumber, by, role, expiresAt };
}

function summaryBody({
  waiting = 0,
  stationId = "proposal",
  counts = zeroCounts,
  working = [] as LineWorker[],
}: {
  waiting?: number;
  stationId?: string;
  counts?: typeof zeroCounts;
  working?: LineWorker[];
} = {}) {
  return {
    inbox: { waiting },
    stations: [{ stationId, counts, working }],
    sendBacks: [],
  };
}

function inboxRegion() {
  return screen.getByRole("region", { name: "Inbox" });
}

function column(card: HTMLElement, label: string) {
  return within(card).getByRole("heading", { name: label })
    .parentElement as HTMLElement;
}

function seedLine() {
  db.authenticated = true;
  db.stations = [station("proposal", "Proposal", 1)];
}

describe("line inbox and workers", () => {
  it("WEB-INB-01 shows the Inbox row above station 1 without an insert button", async () => {
    seedLine();
    db.stations = [
      station("proposal", "Proposal", 1),
      station("spec", "Spec", 2),
    ];
    db.items = [
      item("wait-1", { stationId: null, number: 1 }),
      item("wait-2", { stationId: null, number: 2 }),
    ];
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(within(inbox).getByRole("heading", { name: "Inbox" })).toBeVisible();
    expect(await within(inbox).findByText("2 waiting")).toBeInTheDocument();
    expect(
      within(inbox).getByText("Proposal takes these."),
    ).toBeInTheDocument();
    const open = within(inbox).getByRole("link", { name: "Open Inbox" });
    expect(open).toHaveAttribute("href", "/board?stationId=inbox&project=all");

    const proposal = screen.getByRole("article", { name: "Proposal" });
    expect(
      inbox.compareDocumentPosition(proposal) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Add station at position 1" }),
    ).not.toBeInTheDocument();
    const insertBetween = screen.getByRole("button", {
      name: "Add station at position 2",
    });
    expect(
      proposal.compareDocumentPosition(insertBetween) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("WEB-INB-01 shows 0 waiting when the Inbox is empty", async () => {
    seedLine();
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(await within(inbox).findByText("0 waiting")).toBeInTheDocument();
  });

  it("WEB-INB-02 shows the Inbox row on an empty line without a takes sentence", async () => {
    db.authenticated = true;
    db.items = [item("wait-1", { stationId: null, number: 1 })];
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(within(inbox).getByRole("heading", { name: "Inbox" })).toBeVisible();
    expect(await within(inbox).findByText("1 waiting")).toBeInTheDocument();
    expect(within(inbox).queryByText(/takes these/)).not.toBeInTheDocument();
    expect(
      within(inbox).getByRole("link", { name: "Open Inbox" }),
    ).toHaveAttribute("href", "/board?stationId=inbox&project=all");
    const add = screen.getByRole("button", { name: "Add your first station" });
    expect(
      inbox.compareDocumentPosition(add) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("WEB-INB-03 keeps Inbox copy and omits waiting and names while counts load", async () => {
    seedLine();
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json(
          summaryBody({
            waiting: 4,
            working: [worker("item-12", 12, "Ada", "builder", live)],
          }),
        );
      }),
    );
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(within(inbox).getByText("Inbox")).toBeInTheDocument();
    expect(
      within(inbox).getByRole("link", { name: "Open Inbox" }),
    ).toBeInTheDocument();
    expect(
      within(inbox).getByText("Proposal takes these."),
    ).toBeInTheDocument();
    expect(within(inbox).queryByText(/waiting/)).not.toBeInTheDocument();
    expect(screen.queryByText("Ada on #12")).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    release();
    expect(await within(inbox).findByText("4 waiting")).toBeInTheDocument();
    expect(await screen.findByText("Ada on #12")).toBeInTheDocument();
  });

  it("WEB-INB-03 keeps Inbox copy, omits waiting and names, and keeps Retry after a summary error", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    expect(within(inbox).getByText("Inbox")).toBeInTheDocument();
    expect(
      within(inbox).getByRole("link", { name: "Open Inbox" }),
    ).toBeInTheDocument();
    expect(
      within(inbox).getByText("Proposal takes these."),
    ).toBeInTheDocument();
    expect(within(inbox).queryByText(/waiting/)).not.toBeInTheDocument();
    expect(screen.queryByText(/ on #/)).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
  });

  it("WEB-INB-04 lists builder claims under WORKER in response order", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody({
            working: [
              worker("item-4", 4, "Grace Hopper", "builder", live),
              worker("item-9", 9, "Ada Lovelace", "inspector", live),
              worker("item-15", 15, "Alan Turing", "builder", live),
            ],
          }),
        ),
      ),
    );
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const workerCol = column(card, "WORKER");
    const names = await within(workerCol).findAllByRole("link", {
      name: / on #/,
    });
    expect(names.map((node) => node.textContent)).toEqual([
      "Grace Hopper on #4",
      "Alan Turing on #15",
    ]);
    expect(names[0]).toHaveAttribute("href", "/items/item-4");
    expect(names[1]).toHaveAttribute("href", "/items/item-15");
    expect(
      within(workerCol).queryByText("Ada Lovelace on #9"),
    ).not.toBeInTheDocument();
  });

  it("WEB-INB-05 lists inspector claims under REVIEWED BY", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody({
            working: [
              worker("item-4", 4, "Grace Hopper", "builder", live),
              worker("item-9", 9, "Ada Lovelace", "inspector", live),
            ],
          }),
        ),
      ),
    );
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const reviewed = column(card, "REVIEWED BY");
    const inspector = await within(reviewed).findByRole("link", {
      name: "Ada Lovelace on #9",
    });
    expect(inspector).toHaveAttribute("href", "/items/item-9");
    expect(
      within(reviewed).queryByText("Grace Hopper on #4"),
    ).not.toBeInTheDocument();
    expect(
      within(column(card, "WORKER")).queryByText("Ada Lovelace on #9"),
    ).not.toBeInTheDocument();
  });

  it("WEB-INB-06 falls back to Someone when the claim name is blank", async () => {
    seedLine();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody({
            working: [worker("item-12", 12, "   ", "builder", live)],
          }),
        ),
      ),
    );
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(
      await within(column(card, "WORKER")).findByRole("link", {
        name: "Someone on #12",
      }),
    ).toHaveAttribute("href", "/items/item-12");
  });

  it("WEB-INB-07 renders names as plain text independent of the counts", async () => {
    seedLine();
    db.items = [
      item("claimed", {
        stationId: null,
        number: 12,
        claim: { by: "Ada", role: "builder", expiresAt: live },
      }),
      item("open", { stationId: "proposal", number: 13 }),
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const workerCol = column(card, "WORKER");
    expect(
      await within(workerCol).findByRole("link", {
        name: "1 building at Proposal",
      }),
    ).toBeInTheDocument();
    const name = within(workerCol).getByRole("link", { name: "Ada on #12" });
    expect(name).toHaveTextContent("Ada on #12");
    expect(name.textContent).toBe("Ada on #12");
    expect(workerCol.textContent).not.toMatch(/agent|human|model/i);
    expect(within(workerCol).queryByText(/#13/)).not.toBeInTheDocument();
  });

  it("WEB-INB-07 shows a claimed Inbox name beside 0 building", async () => {
    seedLine();
    db.items = [
      item("claimed", {
        stationId: null,
        number: 12,
        claim: { by: "Ada", role: "builder", expiresAt: live },
      }),
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const workerCol = column(card, "WORKER");
    expect(
      await within(workerCol).findByRole("link", {
        name: "0 building at Proposal",
      }),
    ).toBeInTheDocument();
    expect(
      within(workerCol).getByRole("link", { name: "Ada on #12" }),
    ).toBeInTheDocument();
    expect(await screen.findByText("0 waiting")).toBeInTheDocument();
  });

  it("WEB-INB-08 hides claims that are already expired on render", async () => {
    seedLine();
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date(NOW));
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody({
            working: [
              worker("item-1", 1, "Ada", "builder", expired),
              worker("item-2", 2, "Grace", "builder", NOW),
              worker("item-3", 3, "Alan", "builder", in60s),
            ],
          }),
        ),
      ),
    );
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(
      await within(column(card, "WORKER")).findByText("Alan on #3"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Ada on #1")).not.toBeInTheDocument();
    expect(screen.queryByText("Grace on #2")).not.toBeInTheDocument();
    vi.useRealTimers();
  });
});

describe("line claim expiry", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date(NOW));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("WEB-INB-08 removes an expired name locally and updates waiting after refetch", async () => {
    seedLine();
    let calls = 0;
    server.use(
      http.get("/api/line/summary", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            summaryBody({
              waiting: 1,
              working: [worker("item-12", 12, "Ada", "builder", in30s)],
            }),
          );
        }
        return HttpResponse.json(summaryBody({ waiting: 2, working: [] }));
      }),
    );
    renderApp("/line");

    expect(await screen.findByText("Ada on #12")).toBeInTheDocument();
    expect(await screen.findByText("1 waiting")).toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });

    await waitFor(() => {
      expect(screen.queryByText("Ada on #12")).not.toBeInTheDocument();
    });
    expect(await screen.findByText("2 waiting")).toBeInTheDocument();
    expect(calls).toBeGreaterThan(1);
  });

  it("WEB-INB-08 keeps counts when the expiry refetch fails", async () => {
    seedLine();
    let calls = 0;
    server.use(
      http.get("/api/line/summary", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            summaryBody({
              waiting: 1,
              counts: { ...zeroCounts, in_progress: 3 },
              working: [worker("item-12", 12, "Ada", "builder", in30s)],
            }),
          );
        }
        return HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        );
      }),
    );
    renderApp("/line");

    expect(await screen.findByText("Ada on #12")).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: "3 building at Proposal" }),
    ).toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });

    await waitFor(() => {
      expect(screen.queryByText("Ada on #12")).not.toBeInTheDocument();
    });
    expect(
      screen.getByRole("link", { name: "3 building at Proposal" }),
    ).toBeInTheDocument();
    expect(screen.getByText("1 waiting")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("WEB-INB-08 schedules one timeout for the soonest expiry and clears it on unmount", async () => {
    seedLine();
    const intervalSpy = vi.spyOn(window, "setInterval");
    const timeoutSpy = vi.spyOn(window, "setTimeout");
    const clearSpy = vi.spyOn(window, "clearTimeout");
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody({
            working: [
              worker("item-12", 12, "Ada", "builder", in30s),
              worker("item-15", 15, "Grace", "inspector", in60s),
            ],
          }),
        ),
      ),
    );
    const view = renderApp("/line");

    expect(await screen.findByText("Ada on #12")).toBeInTheDocument();
    expect(screen.getByText("Grace on #15")).toBeInTheDocument();
    expect(intervalSpy.mock.calls.every((call) => call[1] !== 1_000)).toBe(
      true,
    );
    const expiryDelays = timeoutSpy.mock.calls
      .map((call) => call[1])
      .filter(
        (delay): delay is number =>
          typeof delay === "number" && delay > 1_000 && delay <= 30_000,
      );
    expect(expiryDelays.length).toBeGreaterThan(0);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(29_000);
    });
    expect(screen.getByText("Ada on #12")).toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_000);
    });
    await waitFor(() => {
      expect(screen.queryByText("Ada on #12")).not.toBeInTheDocument();
    });
    expect(screen.getByText("Grace on #15")).toBeInTheDocument();

    const clearsBefore = clearSpy.mock.calls.length;
    view.unmount();
    expect(clearSpy.mock.calls.length).toBeGreaterThan(clearsBefore);
    intervalSpy.mockRestore();
    timeoutSpy.mockRestore();
    clearSpy.mockRestore();
  });

  it("WEB-INB-09 keeps station columns, counts, send-backs, window, and insert buttons", async () => {
    db.authenticated = true;
    db.stations = [
      station("proposal", "Proposal", 1),
      station("spec", "Spec", 2),
    ];
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    const proposal = await screen.findByRole("article", { name: "Proposal" });
    expect(column(proposal, "TAKES")).toHaveTextContent("Inbox item");
    expect(
      await within(column(proposal, "WORKER")).findByRole("link", {
        name: "0 building at Proposal",
      }),
    ).toBeInTheDocument();
    expect(column(proposal, "MAKES")).toHaveTextContent("Proposal");
    expect(
      await within(column(proposal, "REVIEWED BY")).findByRole("link", {
        name: "0 to review at Proposal",
      }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Window")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 3" }),
    ).toBeInTheDocument();
    expect(
      inbox.compareDocumentPosition(proposal) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(inboxRegion()).toBeInTheDocument();
  });
});
