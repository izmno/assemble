import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Station } from "@/lib/api/types";
import {
  setEntryResult,
  setLastShownIndex,
  startReviewSession,
} from "@/lib/review-session";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { chooseItemAction } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const proposalId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const assembleId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";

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

function seedLine(items: MockItem[]) {
  db.authenticated = true;
  db.stations = [
    station(proposalId, "Proposal", 1),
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

async function startAll(user: ReturnType<typeof userEvent.setup>) {
  await user.click(
    await screen.findByRole("button", { name: /Review all \d+/ }),
  );
  expect(
    await screen.findByRole("navigation", { name: "Review" }),
  ).toBeInTheDocument();
}

async function finishBySkipping(
  user: ReturnType<typeof userEvent.setup>,
  count: number,
) {
  for (let step = 0; step < count; step += 1) {
    await user.click(screen.getByRole("button", { name: "Skip" }));
    if (step < count - 1) {
      await screen.findByRole("button", { name: "Skip" });
    }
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
  toast.dismiss();
  globalThis.EventSource = installed;
  vi.useRealTimers();
});

describe("review end page", () => {
  it("END-01 shows the end page when no entry is left to do", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await finishBySkipping(user, 2);
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 2 items",
      }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/s2");
    expect(router.state.location.search).toMatchObject({ review: "end" });
    const bar = screen.getByRole("navigation", { name: "Review" });
    expect(
      within(bar).getByRole("button", { name: "Exit review" }),
    ).toBeInTheDocument();
    expect(within(bar).getByText("Review finished")).toBeInTheDocument();
    expect(within(bar).getByRole("button", { name: "Previous" })).toBeEnabled();
    expect(
      within(bar).queryByRole("button", { name: "Skip" }),
    ).not.toBeInTheDocument();
    expect(
      within(bar).queryByRole("button", { name: "Next" }),
    ).not.toBeInTheDocument();
    await user.click(within(bar).getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ review: 2 });
  });

  it("END-01 reloads of ?review=end without a running review open Review", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const { router } = renderApp("/items/s1?review=end");
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
  });

  it("END-02 names one item and lists each result that happened", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("(1 approved)")).toBeInTheDocument();
    expect(screen.queryByText(/skipped/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Go to the skipped item" }),
    ).not.toBeInTheDocument();
  });

  it("END-03 lists skipped first and folds approved entries", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
      item("s3", "Third spec", {
        number: 3,
        statusChangedAt: "2026-12-03T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    await screen.findByRole("heading", { name: /Third spec/ });
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 3 items",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("(1 approved) (2 skipped)")).toBeInTheDocument();
    const listed = screen.getAllByRole("button", { name: /#\d / });
    expect(listed[0]).toHaveTextContent("#1 First spec");
    expect(listed[0]).toHaveTextContent("Skipped");
    expect(listed[1]).toHaveTextContent("#3 Third spec");
    expect(listed[1]).toHaveTextContent("Skipped");
    expect(screen.queryByText("#2 Second spec")).not.toBeInTheDocument();
    const showApproved = screen.getByRole("button", {
      name: "Show 1 approved",
    });
    expect(showApproved).toHaveAttribute("aria-expanded", "false");
    await user.click(showApproved);
    expect(showApproved).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("#2 Second spec")).toBeInTheDocument();
    expect(screen.getByText("Approved")).toBeInTheDocument();
  });

  it("END-03 hides Show 0 approved when nothing was approved", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Show \d+ approved/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("(1 skipped)")).toBeInTheDocument();
  });

  it("END-03 orders sent back, rejected, and no longer waiting after skipped", async () => {
    seedLine([
      item("s1", "Skip me", { number: 1 }),
      item("s2", "Change me", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
      item("s3", "Send me", {
        number: 3,
        statusChangedAt: "2026-12-03T00:00:00.000Z",
      }),
      item("s4", "Reject me", {
        number: 4,
        statusChangedAt: "2026-12-04T00:00:00.000Z",
      }),
      item("s5", "Gone already", {
        number: 5,
        statusChangedAt: "2026-12-05T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Change me/ });
    await user.click(screen.getByRole("button", { name: "Request changes" }));
    const changes = await screen.findByRole("dialog", {
      name: "Request changes",
    });
    await user.type(
      within(changes).getByLabelText("What should the builder change?"),
      "Please tighten this.",
    );
    await user.click(
      within(changes).getByRole("button", { name: "Request changes" }),
    );
    await screen.findByRole("heading", { name: /Send me/ });
    await chooseItemAction(user, "Send back...", "Send me");
    const send = await screen.findByRole("dialog", {
      name: "Send back to an earlier station",
    });
    expect(await within(send).findByLabelText("Return to")).toBeInTheDocument();
    await user.type(within(send).getByLabelText("Why?"), "Needs a rewrite.");
    const sendButton = within(send).getByRole("button", { name: "Send back" });
    await waitFor(() => expect(sendButton).toBeEnabled());
    await user.click(sendButton);
    await screen.findByRole("heading", { name: /Reject me/ });
    db.items = db.items.map((row) =>
      row.id === "s5" ? { ...row, status: "changes_requested" } : row,
    );
    await chooseItemAction(user, "Reject…", "Reject me");
    const reject = await screen.findByRole("dialog", { name: "Reject item" });
    await user.type(within(reject).getByLabelText("Reason"), "Out of scope.");
    await user.click(within(reject).getByRole("button", { name: "Reject" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 5 items",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "(1 changes requested) (1 skipped) (1 sent back) (1 rejected) (1 no longer waiting)",
      ),
    ).toBeInTheDocument();
    const listed = screen.getAllByRole("button", { name: /#\d / });
    expect(listed.map((button) => button.textContent)).toEqual([
      "#1 Skip meSkipped",
      "#2 Change meChanges requested",
      "#3 Send meSent back to Proposal",
      "#4 Reject meRejected",
      "#5 Gone alreadyNo longer waiting",
    ]);
  });

  it("END-04 opens an entry from the end page and Previous returns to the last shown item", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await finishBySkipping(user, 2);
    await screen.findByRole("heading", {
      name: "You've been through all 2 items",
    });
    await user.click(screen.getByRole("button", { name: /#1 First spec/ }));
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Reviewing 1 of 2" }));
    expect(
      await screen.findByRole("dialog", { name: "Review list" }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 2 items",
      }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ review: 1 });
  });

  it("END-04 browser Back from the end page opens the last shown entry", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await finishBySkipping(user, 2);
    await screen.findByRole("heading", {
      name: "You've been through all 2 items",
    });
    router.history.back();
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 2 of 2")).toBeInTheDocument();
  });

  it("END-05 reopens skipped items and returns to the end page afterwards", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await finishBySkipping(user, 2);
    expect(
      await screen.findByRole("button", { name: "Review 2 skipped items" }),
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "Review 2 skipped items" }),
    );
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 2 items",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("(2 approved)")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /skipped item/ }),
    ).not.toBeInTheDocument();
  });

  it("END-05 opens the single skipped item", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("button", { name: "Go to the skipped item" }),
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "Go to the skipped item" }),
    );
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Skip" })).toBeInTheDocument();
  });

  it("END-06 shows items that wait now and starts a new review of them", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    await screen.findByRole("heading", {
      name: "You've been through 1 item",
    });
    db.items = [
      ...db.items,
      item("s2", "New wait", {
        number: 2,
        statusChangedAt: "2026-12-04T00:00:00.000Z",
      }),
    ];
    await act(async () => {
      FakeEventSource.current().emit(
        "item.changed",
        JSON.stringify({
          itemId: "s2",
          stationId: specId,
          at: "2026-12-04T00:00:00.000Z",
        }),
      );
    });
    expect(
      await screen.findByText("1 more item waits now"),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Review it" }));
    expect(
      await screen.findByRole("heading", { name: /New wait/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 1")).toBeInTheDocument();
  });

  it("END-06 counts an approved item that is waiting again", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    const view = renderApp("/review");
    await startAll(user);
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    await screen.findByRole("heading", {
      name: "You've been through 1 item",
    });
    expect(
      screen.queryByText(/more items? waits? now/),
    ).not.toBeInTheDocument();
    db.items = db.items.map((row) =>
      row.id === "s1"
        ? {
            ...row,
            stationId: specId,
            status: "awaiting_review",
            statusChangedAt: "2026-12-06T00:00:00.000Z",
          }
        : row,
    );
    await view.queryClient.invalidateQueries({
      queryKey: ["items", "list"],
    });
    expect(
      await screen.findByText("1 more item waits now"),
    ).toBeInTheDocument();
  });

  it("END-06 leaves skipped items out of the waiting-now line", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await finishBySkipping(user, 2);
    await screen.findByRole("heading", {
      name: "You've been through all 2 items",
    });
    await waitFor(() =>
      expect(
        screen.queryByText(/more items? waits? now/),
      ).not.toBeInTheDocument(),
    );
  });

  it("END-06 hides the waiting-now line when the waiting list fails", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    server.use(
      http.get("/api/items", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("status") === "awaiting_review") {
          return HttpResponse.json(
            {
              error: {
                code: "internal",
                message: "Could not load the items that wait for a decision.",
              },
            },
            { status: 500 },
          );
        }
        return undefined;
      }),
    );
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("#1 First spec")).toBeInTheDocument();
    expect(
      screen.queryByText(/more items? waits? now/),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Review it" }),
    ).not.toBeInTheDocument();
  });

  it("END-06 keeps a station review to that station", async () => {
    seedLine([
      item("p1", "Proposal wait", { number: 1, stationId: proposalId }),
      item("s1", "Spec wait", { number: 2, stationId: specId }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    const spec = await screen.findByRole("region", { name: "Spec 1 waiting" });
    await user.click(within(spec).getByRole("button", { name: "Review 1" }));
    await screen.findByRole("heading", { name: /Spec wait/ });
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    await screen.findByRole("heading", {
      name: "You've been through 1 item",
    });
    await waitFor(() =>
      expect(
        screen.queryByText(/more items? waits? now/),
      ).not.toBeInTheDocument(),
    );
  });

  it("END-07 returns to Review with the project the review started with", async () => {
    db.projects = [
      {
        id: assembleId,
        name: "Assemble",
        description: null,
        createdAt,
      },
    ];
    seedLine([
      item("s1", "First spec", {
        number: 1,
        project: { id: assembleId, name: "Assemble" },
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp(`/review?project=${assembleId}`);
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", {
      name: "You've been through 1 item",
    });
    await user.click(screen.getByRole("button", { name: "Back to Review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
    expect(router.state.location.search).toMatchObject({
      project: assembleId,
    });
  });

  it("END-07 Exit review on the end page returns to the start page", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", {
      name: "You've been through 1 item",
    });
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
  });

  it("END-07 returns to the Board after a column review finishes", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    const { router } = renderApp("/board?q=First");
    await user.click(
      await screen.findByRole("button", { name: "Review 1 at Spec" }),
    );
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("button", { name: "Back to the Board" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to the Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
    expect(router.state.location.search).toMatchObject({ q: "First" });
  });

  it("END-07 returns to the Board when the review started there", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    startReviewSession(
      [
        {
          itemId: "s1",
          number: 1,
          title: "First spec",
          stationId: specId,
          result: "open",
        },
      ],
      "all",
      {
        kind: "board",
        q: "First",
        project: assembleId,
      },
    );
    setEntryResult(0, "skipped");
    setLastShownIndex(0);
    const user = userEvent.setup();
    const { router } = renderApp("/items/s1?review=end");
    expect(
      await screen.findByRole("button", { name: "Back to the Board" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to the Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
    expect(router.state.location.search).toMatchObject({
      q: "First",
      project: assembleId,
    });
  });

  it("END-08 leaves during a review without showing the end page", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: /You've been through/ }),
    ).not.toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
    expect(db.items.find((row) => row.id === "s1")?.status).toBe(
      "awaiting_review",
    );
  });
});
