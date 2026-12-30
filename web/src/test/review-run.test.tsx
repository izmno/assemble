import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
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

beforeEach(() => {
  setViewportWidth(1280);
});

afterEach(() => {
  cleanup();
  toast.dismiss();
});

describe("review run", () => {
  it("RUN-01 shows Review all and station Review buttons only while items wait", async () => {
    seedLine([]);
    renderApp("/review");
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Review all/ }),
    ).not.toBeInTheDocument();

    cleanup();
    seedLine([
      item("p1", "Proposal wait", {
        number: 1,
        stationId: proposalId,
      }),
      item("s1", "Spec wait", { number: 2, stationId: specId }),
      item("s2", "Later spec", {
        number: 3,
        stationId: specId,
        statusChangedAt: "2026-12-03T00:00:00.000Z",
      }),
    ]);
    renderApp("/review");
    expect(
      await screen.findByRole("button", { name: "Review all 3" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Review 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Review 2" }),
    ).toBeInTheDocument();
  });

  it("RUN-02 starts at the first item of the chosen list", async () => {
    seedLine([
      item("p1", "Proposal wait", { number: 1, stationId: proposalId }),
      item("s1", "Spec wait", { number: 2, stationId: specId }),
    ]);
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    const proposal = await screen.findByRole("region", {
      name: "Proposal 1 waiting",
    });
    await user.click(
      within(proposal).getByRole("button", { name: "Review 1" }),
    );
    expect(
      await screen.findByRole("heading", { name: /Proposal wait/ }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/p1");
    expect(router.state.location.search).toMatchObject({ review: 1 });
    expect(screen.getByText("Reviewing 1 of 1")).toBeInTheDocument();

    cleanup();
    seedLine([
      item("p1", "Proposal wait", { number: 1, stationId: proposalId }),
      item("s1", "Spec wait", { number: 2, stationId: specId }),
    ]);
    const again = userEvent.setup();
    const all = renderApp("/review");
    await startAll(again);
    expect(
      await screen.findByRole("heading", { name: /Proposal wait/ }),
    ).toBeInTheDocument();
    expect(all.router.state.location.search).toMatchObject({ review: 1 });
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
  });

  it("RUN-03 replaces navigation with the review bar and hides Board", async () => {
    seedLine([item("s1", "Spec wait", { number: 4 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    expect(
      screen.queryByRole("navigation", { name: "Primary" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /account menu/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Exit review" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Skip" })).toBeVisible();
    expect(
      screen.queryByRole("navigation", { name: "Breadcrumb" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Board" }),
    ).not.toBeInTheDocument();
    expect(
      await screen.findByRole("complementary", { name: "Conversation" }),
    ).toBeInTheDocument();
  });

  it("RUN-04 records a decision, shows the review message, and opens the next item", async () => {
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
    await user.click(await screen.findByRole("button", { name: "Approve" }));
    expect(
      await screen.findByText("#1 approved. Moved to Build."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 2 of 2")).toBeInTheDocument();
  });

  it("RUN-04 covers last-station approve, changes, send back, and reject", async () => {
    seedLine([item("b1", "Build wait", { number: 8, stationId: buildId })]);
    const finishUser = userEvent.setup();
    renderApp("/review");
    await startAll(finishUser);
    await finishUser.click(
      await screen.findByRole("button", { name: "Approve" }),
    );
    expect(
      await screen.findByText("#8 approved. Item done."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();

    cleanup();
    seedLine([
      item("s1", "Spec wait", { number: 9 }),
      item("s2", "Another spec", {
        number: 10,
        statusChangedAt: "2026-12-03T00:00:00.000Z",
      }),
      item("s3", "Last spec", {
        number: 11,
        statusChangedAt: "2026-12-04T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await screen.findByRole("heading", { name: /Spec wait/ });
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
    expect(
      await screen.findByText("#9 changes requested."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: /Another spec/ }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Decision actions" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Send back..." }),
    );
    const send = await screen.findByRole("dialog", {
      name: "Send back to an earlier station",
    });
    expect(await within(send).findByLabelText("Return to")).toBeInTheDocument();
    await user.type(within(send).getByLabelText("Why?"), "Needs a rewrite.");
    const sendButton = within(send).getByRole("button", { name: "Send back" });
    await waitFor(() => expect(sendButton).toBeEnabled());
    await user.click(sendButton);
    expect(
      await screen.findByText("#10 sent back to Proposal."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: /Last spec/ }),
    ).toBeInTheDocument();

    await chooseItemAction(user, "Reject…", "Last spec");
    const reject = await screen.findByRole("dialog", { name: "Reject item" });
    await user.type(within(reject).getByLabelText("Reason"), "Out of scope.");
    await user.click(within(reject).getByRole("button", { name: "Reject" }));
    expect(await screen.findByText("#11 rejected.")).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 3 items",
      }),
    ).toBeInTheDocument();
  }, 15_000);

  it("RUN-05 skip leaves the item waiting and opens the next to-do", async () => {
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
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(db.items.find((row) => row.id === "s1")?.status).toBe(
      "awaiting_review",
    );
  });

  it("RUN-06 wraps to the first remaining to-do and ends when none remain", async () => {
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
    const { router } = renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Reviewing 1 of 3" }));
    await user.click(
      await screen.findByRole("button", { name: /#3 Third spec/ }),
    );
    expect(
      await screen.findByRole("heading", { name: /Third spec/ }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 3")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through all 3 items",
      }),
    ).toBeInTheDocument();
    expect(router.state.location.search).toMatchObject({ review: "end" });
  });

  it("RUN-07 previous steps back onto handled items and is unavailable on the first", async () => {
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
    expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Skipped")).toBeInTheDocument();
  });

  it("RUN-08 shows the result and Next on a handled item", async () => {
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
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByText("Skipped")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Approve/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Skip" }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
  });

  it("RUN-09 opens the list from the position and jumps to an entry", async () => {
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
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Reviewing 2 of 2" }));
    const list = await screen.findByRole("dialog", { name: "Review list" });
    expect(within(list).getByText("#1 First spec")).toBeInTheDocument();
    expect(within(list).getByText("Skipped")).toBeInTheDocument();
    expect(within(list).getByText("#2 Second spec")).toBeInTheDocument();
    expect(within(list).getByText("To do")).toBeInTheDocument();
    await user.click(
      within(list).getByRole("button", { name: /#1 First spec/ }),
    );
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
  });

  it("RUN-10 keeps the list fixed and marks items that are no longer waiting", async () => {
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
    db.items = [
      ...db.items.map((row) =>
        row.id === "s2" ? { ...row, status: "changes_requested" } : row,
      ),
      item("s4", "New wait", {
        number: 4,
        statusChangedAt: "2026-12-04T00:00:00.000Z",
      }),
    ];
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", { name: /Third spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 3 of 3")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("No longer waiting")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
  });

  it("RUN-10 marks the current item when it stops waiting while shown", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    const view = renderApp("/review");
    await startAll(user);
    db.items = [
      item("s1", "First spec", {
        number: 1,
        status: "changes_requested",
      }),
    ];
    await view.queryClient.invalidateQueries({ queryKey: ["items", "s1"] });
    expect(await screen.findByText("No longer waiting")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
  });

  it("RUN-11 stays on the item when a decision fails", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    db.messages = {
      s1: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: specId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt,
        },
      ],
    };
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    expect(
      await screen.findByRole("button", { name: "Approve" }),
    ).toBeDisabled();

    cleanup();
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    server.use(
      http.post("/api/items/:itemId/review", () =>
        HttpResponse.json(
          {
            error: {
              code: "internal",
              message:
                "Could not record your decision. Check your connection and try again.",
            },
          },
          { status: 500 },
        ),
      ),
    );
    const again = userEvent.setup();
    renderApp("/review");
    await startAll(again);
    const approve = await screen.findByRole("button", {
      name: "Approve",
    });
    await waitFor(() => expect(approve).toBeEnabled());
    await again.click(approve);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not record your decision. Check your connection and try again.",
    );
    expect(
      screen.getByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Skip" })).toBeInTheDocument();
  });

  it("RUN-11 shows the open-question error and stays on the item", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    server.use(
      http.post("/api/items/:itemId/review", () =>
        HttpResponse.json(
          {
            error: {
              code: "open_questions",
              message: "answer the open question first",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const approve = await screen.findByRole("button", {
      name: "Approve",
    });
    await waitFor(() => expect(approve).toBeEnabled());
    await user.click(approve);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Answer the open question first.",
    );
    expect(
      screen.getByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Skip" })).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
  });

  it("RUN-11 marks not_reviewable and stays with Next", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    server.use(
      http.post("/api/items/:itemId/review", () =>
        HttpResponse.json(
          {
            error: {
              code: "not_reviewable",
              message: "item is not awaiting review",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(await screen.findByRole("button", { name: "Approve" }));
    expect(
      await screen.findByText("This item is no longer awaiting review."),
    ).toBeInTheDocument();
    expect(await screen.findByText("No longer waiting")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
  });

  it("RUN-12 keeps unsent text between items and asks before leaving", async () => {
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
    const composer = await screen.findByRole("textbox", {
      name: "Write a comment, or what should change...",
    });
    await user.type(composer, "Keep this note");
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("textbox", {
        name: "Write a comment, or what should change...",
      }),
    ).toHaveValue("Keep this note");
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    const leave = await screen.findByRole("dialog", { name: "Leave review?" });
    await user.click(within(leave).getByRole("button", { name: "Stay" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Exit review" })).toHaveFocus(),
    );
    expect(
      screen.getByRole("textbox", {
        name: "Write a comment, or what should change...",
      }),
    ).toHaveValue("Keep this note");
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    await user.click(
      within(
        await screen.findByRole("dialog", { name: "Leave review?" }),
      ).getByRole("button", { name: "Leave review" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
  });

  it("RUN-12 exits immediately when there is no unsent text", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("dialog", { name: "Leave review?" }),
    ).not.toBeInTheDocument();
  });

  it("RUN-12 stays at the end of a review when leaving is declined", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.type(
      await screen.findByRole("textbox", {
        name: "Write a comment, or what should change...",
      }),
      "Still writing",
    );
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Exit review" }));
    const leave = await screen.findByRole("dialog", { name: "Leave review?" });
    await user.click(within(leave).getByRole("button", { name: "Stay" }));
    expect(
      await screen.findByRole("heading", {
        name: "You've been through 1 item",
      }),
    ).toBeInTheDocument();
  });

  it("RUN-13 redirects a review address without a running review", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const { router } = renderApp("/items/s1?review=1");
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
  });

  it("RUN-14 leaves the review view for another item and Back returns", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    db.links = [
      {
        itemId: "s1",
        type: "depends_on",
        targetId: "s2",
        createdAt,
      },
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("tab", { name: "Details" }));
    const link = await screen.findByRole("link", { name: /#2 Second spec/ });
    await user.click(link);
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    router.history.back();
    expect(
      await screen.findByRole("navigation", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
  });

  it("RUN-14 RUN-16 keep a normal-page decision out of the review runner", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    db.links = [
      {
        itemId: "s1",
        type: "depends_on",
        targetId: "s2",
        createdAt,
      },
    ];
    const user = userEvent.setup();
    const { router } = renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("tab", { name: "Details" }));
    await user.click(
      await screen.findByRole("link", { name: /#2 Second spec/ }),
    );
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    const approve = await screen.findByRole("button", {
      name: "Approve and move to Build",
    });
    await waitFor(() => expect(approve).toBeEnabled());
    await user.click(approve);
    expect(
      await screen.findByText("Approved. Moved to Build."),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/s2");
    expect(router.state.location.search).not.toMatchObject({ review: 2 });
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    router.history.back();
    expect(
      await screen.findByRole("navigation", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(screen.getByText("Reviewing 1 of 2")).toBeInTheDocument();
  });

  it("RUN-16 opening a waiting item from Review stays on the normal page", async () => {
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
    router.history.back();
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    await user.click(
      await screen.findByRole("link", { name: /#2 Second spec/ }),
    );
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    const approve = await screen.findByRole("button", {
      name: "Approve and move to Build",
    });
    await waitFor(() => expect(approve).toBeEnabled());
    await user.click(approve);
    expect(
      await screen.findByText("Approved. Moved to Build."),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/items/s2");
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
  });

  it("RUN-15 uses a compact bar on a phone", async () => {
    setViewportWidth(390);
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
    expect(screen.getByRole("button", { name: "Exit review" })).toBeVisible();
    expect(screen.getByRole("button", { name: "1 of 2" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Skip" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByRole("button", { name: "Next" })).toBeVisible();
  });

  it("RUN-16 leaves items opened elsewhere unchanged", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    renderApp("/items/s1");
    expect(
      await screen.findByRole("heading", { name: /First spec/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Review" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: /^Approve/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Breadcrumb" }),
    ).toBeInTheDocument();
  });

  it("RUN-01 hides Review all for a project with nothing waiting", async () => {
    db.authenticated = true;
    db.projects = [
      {
        id: assembleId,
        name: "Assemble",
        description: null,
        lineId: null,
        createdAt,
      },
    ];
    seedLine([
      item("s1", "Other wait", {
        number: 1,
        project: { id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", name: "Other" },
      }),
    ]);
    renderApp(`/review?project=${assembleId}`);
    expect(
      await screen.findByText("Nothing waits for a decision."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Review all/ }),
    ).not.toBeInTheDocument();
  });
});
