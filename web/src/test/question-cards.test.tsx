import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import {
  answerFieldRows,
  conversationEntries,
} from "@/lib/conversation-messages";
import { db, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const questionId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const otherQuestionId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const created = "2026-12-01T00:00:00.000Z";
const moveTo = "Approve and move to Spec";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function seed(extra: { stationId?: string | null; status?: string } = {}) {
  const stationId = extra.stationId === undefined ? specId : extra.stationId;
  db.authenticated = true;
  db.stations = [
    station(inputId, "Input", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
  ];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId,
      status: extra.status ?? "in_progress",
      statusChangedAt: created,
    },
  ];
  if (stationId) {
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId,
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
      ],
    };
  }
}

function stored(
  partial: Partial<MockMessage> &
    Pick<MockMessage, "id" | "body" | "kind" | "createdAt">,
): MockMessage {
  return {
    stationId: specId,
    role: "human",
    author: "Ada Lovelace",
    replyTo: null,
    resolved: false,
    ...partial,
  };
}

async function conversation() {
  return screen.findByRole("complementary", { name: "Conversation" });
}

function watchPosts() {
  const posts: unknown[] = [];
  const pending: Promise<void>[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method !== "POST" || !url.pathname.endsWith("/messages")) {
      return;
    }
    pending.push(
      request
        .clone()
        .json()
        .then((body) => {
          posts.push(body);
        }),
    );
  };
  server.events.on("request:start", listener);
  return {
    posts,
    async flush() {
      await Promise.all(pending);
    },
    stop() {
      server.events.removeListener("request:start", listener);
    },
  };
}

describe("question cards", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("QUE-01 shows an open question as a coloured card with its answer field", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          role: "builder",
          author: "Grace Hopper",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const card = (await within(aside).findByText("Which limit?")).closest(
      "article",
    );
    expect(card).toHaveClass("border-accent");
    expect(card).toHaveTextContent("B");
    expect(card).toHaveTextContent("Builder asks");
    expect(card?.querySelector(".rounded-sm")).not.toBeNull();
    expect(
      within(card as HTMLElement).getByPlaceholderText("Write an answer..."),
    ).toBeInTheDocument();
    expect(
      within(card as HTMLElement).getByRole("button", { name: "Answer" }),
    ).toBeDisabled();
    expect(within(aside).queryByText("Open question")).not.toBeInTheDocument();
  });

  it("QUE-01 names a person and an inspector who ask", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          role: "human",
          author: "Sam",
          body: "Which account?",
          createdAt: created,
        }),
        stored({
          id: otherQuestionId,
          kind: "question",
          role: "inspector",
          author: "Inspect bot",
          body: "Is the retry counted?",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const person = (await within(aside).findByText("Which account?")).closest(
      "article",
    );
    expect(person).toHaveTextContent("Sam asks");
    expect(person?.querySelector(".rounded-full")).not.toBeNull();
    const inspector = within(aside)
      .getByText("Is the retry counted?")
      .closest("article");
    expect(inspector).toHaveTextContent("Inspector asks");
    expect(inspector).toHaveTextContent("I");
  });

  it("QUE-01 shows no cards while messages are still loading", async () => {
    seed();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items/:itemId/messages", async () => {
        await gate;
        return HttpResponse.json({
          messages: [
            stored({
              id: questionId,
              kind: "question",
              body: "Which limit?",
              createdAt: created,
            }),
          ],
        });
      }),
    );
    renderApp(`/items/${itemId}`);
    try {
      expect(
        await screen.findByText("Loading conversation…"),
      ).toBeInTheDocument();
      expect(
        screen.queryByPlaceholderText("Write an answer..."),
      ).not.toBeInTheDocument();
      expect(screen.queryByText("Which limit?")).not.toBeInTheDocument();
      release();
      expect(await screen.findByText("Which limit?")).toBeInTheDocument();
      expect(
        screen.getByPlaceholderText("Write an answer..."),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });

  it("QUE-02 grows the answer field with the typed lines", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const field = await screen.findByLabelText("Answer");
    expect(field).toHaveAttribute("rows", "1");
    await user.type(field, "one{Enter}two{Enter}three");
    expect(field).toHaveValue("one\ntwo\nthree");
    expect(field).toHaveAttribute("rows", "3");
  });

  it("QUE-03 keeps a separate draft on each open question", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
        stored({
          id: otherQuestionId,
          kind: "question",
          body: "Which account?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const first = (await within(aside).findByText("Which limit?")).closest(
      "article",
    ) as HTMLElement;
    const second = within(aside)
      .getByText("Which account?")
      .closest("article") as HTMLElement;
    expect(first.compareDocumentPosition(second)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
    await user.type(within(first).getByLabelText("Answer"), "Ten tries");
    await user.type(within(second).getByLabelText("Answer"), "The service");
    expect(within(first).getByLabelText("Answer")).toHaveValue("Ten tries");
    expect(within(second).getByLabelText("Answer")).toHaveValue("The service");
    await user.click(within(first).getByLabelText("Answer"));
    expect(within(second).getByLabelText("Answer")).toHaveValue("The service");
  });

  it("QUE-04 posts a non-blank answer and ignores a second send", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const watched = watchPosts();
    server.use(
      http.post("/api/items/:itemId/messages", async ({ request }) => {
        await gate;
        const body = (await request.json()) as {
          kind: string;
          body: string;
          replyTo: string;
        };
        const answer = stored({
          id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
          kind: "answer",
          body: body.body,
          replyTo: body.replyTo,
          resolved: false,
          createdAt: created,
        });
        const question = db.messages[itemId]?.find(
          (message) => message.id === questionId,
        );
        if (question) question.resolved = true;
        db.messages[itemId] = [...(db.messages[itemId] ?? []), answer];
        return HttpResponse.json(answer, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const field = await within(aside).findByLabelText("Answer");
    const send = within(aside).getByRole("button", { name: "Answer" });
    await user.type(field, "   ");
    expect(send).toBeDisabled();
    await user.clear(field);
    await user.type(field, "Ten tries");
    expect(send).toBeEnabled();
    await user.click(send);
    expect(send).toBeDisabled();
    await user.click(send);
    await user.keyboard("{Control>}{Enter}{/Control}");
    release();
    expect(await within(aside).findByText("Answered")).toBeInTheDocument();
    await watched.flush();
    expect(watched.posts).toEqual([
      { kind: "answer", body: "Ten tries", replyTo: questionId },
    ]);
    expect(watched.posts[0]).not.toHaveProperty("role");
    watched.stop();
  });

  it("QUE-04 sends with Ctrl+Enter and Cmd+Enter", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    const first = renderApp(`/items/${itemId}`);
    const field = await screen.findByLabelText("Answer");
    await user.type(field, "Ten tries");
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(await screen.findByText("Answered")).toBeInTheDocument();
    expect(screen.getByText("Ten tries")).toBeInTheDocument();
    first.unmount();

    db.messages = {
      [itemId]: [
        stored({
          id: otherQuestionId,
          kind: "question",
          body: "Which account?",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const next = await screen.findByLabelText("Answer");
    await user.type(next, "The service");
    await user.keyboard("{Meta>}{Enter}{/Meta}");
    expect(await screen.findByText("Answered")).toBeInTheDocument();
    expect(screen.getByText("The service")).toBeInTheDocument();
  });

  it("QUE-05 holds answers inside the card and keeps an orphan answer separate", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          resolved: true,
          createdAt: created,
        }),
        stored({
          id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
          kind: "answer",
          body: "Ten tries",
          replyTo: questionId,
          createdAt: created,
        }),
        stored({
          id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
          kind: "answer",
          body: "Or five",
          replyTo: questionId,
          createdAt: created,
        }),
        stored({
          id: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
          kind: "answer",
          body: "Orphan reply",
          replyTo: "ffffffff-ffff-4fff-8fff-ffffffffffff",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const card = (await within(aside).findByText("Which limit?")).closest(
      "article",
    );
    expect(card).not.toHaveClass("border-accent");
    expect(card).toHaveTextContent("Answered");
    expect(card).toHaveTextContent("Ten tries");
    expect(card).toHaveTextContent("Or five");
    expect(
      within(card as HTMLElement).queryByLabelText("Answer"),
    ).not.toBeInTheDocument();
    const orphan = within(aside).getByText("Orphan reply").closest("article");
    expect(orphan).not.toBe(card);
    expect(orphan).toHaveTextContent("Answer");
    expect(within(aside).getAllByText("Ten tries")).toHaveLength(1);
    expect(within(aside).getAllByText("Or five")).toHaveLength(1);
  });

  it("QUE-06 keeps the draft and shows the failure reason as an alert", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    server.use(
      http.post("/api/items/:itemId/messages", () => {
        server.resetHandlers();
        return HttpResponse.json(
          {
            error: {
              code: "invalid_request",
              message: "replyTo must be a question",
            },
          },
          { status: 400 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    await user.type(await within(aside).findByLabelText("Answer"), "Ten tries");
    await user.click(within(aside).getByRole("button", { name: "Answer" }));
    const alert = await within(aside).findByRole("alert");
    expect(alert).toHaveTextContent("replyTo must be a question");
    expect(within(aside).getByLabelText("Answer")).toHaveValue("Ten tries");
    await user.click(within(aside).getByRole("button", { name: "Answer" }));
    expect(await within(aside).findByText("Answered")).toBeInTheDocument();
    expect(within(aside).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("QUE-07 shows cards without an answer field on another station", async () => {
    seed({ stationId: buildId });
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          stationId: inputId,
          kind: "question",
          body: "Which limit?",
          resolved: true,
          createdAt: created,
        }),
        stored({
          id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
          stationId: inputId,
          kind: "answer",
          body: "Ten tries",
          replyTo: questionId,
          createdAt: created,
        }),
        stored({
          id: otherQuestionId,
          stationId: inputId,
          kind: "question",
          body: "Which account?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const earlier = await within(aside).findByRole("button", {
      name: /Earlier stations/,
    });
    await user.click(earlier);
    await user.click(within(aside).getByRole("button", { name: "Input" }));
    const answered = (await within(aside).findByText("Which limit?")).closest(
      "article",
    );
    expect(answered).toHaveTextContent("Answered");
    expect(answered).toHaveTextContent("Ten tries");
    const open = within(aside).getByText("Which account?").closest("article");
    expect(open).toHaveClass("border-accent");
    expect(open).toHaveTextContent("asks");
    expect(within(aside).queryByLabelText("Answer")).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: "Answer" }),
    ).not.toBeInTheDocument();
  });

  it("QUE-08 still blocks approval and renders Markdown in an answer", async () => {
    seed({ stationId: inputId, status: "awaiting_review" });
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          stationId: inputId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const approve = await screen.findByRole("button", { name: moveTo });
    expect(approve).toBeDisabled();
    expect(
      screen.getByText("Answer 1 question to approve"),
    ).toBeInTheDocument();
    await user.type(await screen.findByLabelText("Answer"), "Use **ten**");
    await user.click(screen.getByRole("button", { name: "Answer" }));
    expect(await screen.findByText("Answered")).toBeInTheDocument();
    expect(screen.getByText("ten").tagName).toBe("STRONG");
    await waitFor(() => expect(approve).toBeEnabled());
    expect(
      screen.queryByText("Answer 1 question to approve"),
    ).not.toBeInTheDocument();
  });

  it("hides an unsent draft when another answer closes the question", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "Which limit?",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    await user.type(await screen.findByLabelText("Answer"), "My draft");
    const question = db.messages[itemId]?.[0];
    if (question) question.resolved = true;
    db.messages[itemId] = [
      ...(db.messages[itemId] ?? []),
      stored({
        id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
        kind: "answer",
        body: "Already answered",
        replyTo: questionId,
        createdAt: created,
      }),
    ];
    await view.queryClient.invalidateQueries({
      queryKey: ["items", itemId, "messages"],
    });
    expect(await screen.findByText("Answered")).toBeInTheDocument();
    expect(screen.getByText("Already answered")).toBeInTheDocument();
    expect(screen.queryByLabelText("Answer")).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue("My draft")).not.toBeInTheDocument();
  });
});

describe("question grouping", () => {
  it("nests answers with their question and leaves orphans in place", () => {
    const question = stored({
      id: questionId,
      kind: "question",
      body: "Which limit?",
      createdAt: created,
    });
    const answer = stored({
      id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
      kind: "answer",
      body: "Ten tries",
      replyTo: questionId,
      createdAt: created,
    });
    const orphan = stored({
      id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
      kind: "answer",
      body: "Orphan reply",
      replyTo: "ffffffff-ffff-4fff-8fff-ffffffffffff",
      createdAt: created,
    });
    expect(conversationEntries([question, answer, orphan])).toEqual([
      { type: "question", question, answers: [answer] },
      { type: "message", message: orphan },
    ]);
    expect(answerFieldRows("")).toBe(1);
    expect(answerFieldRows("one\ntwo\nthree")).toBe(3);
  });
});
