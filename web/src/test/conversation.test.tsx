import {
  act,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { Station } from "@/lib/api/types";
import { formatDate } from "@/lib/format";
import { db, type MockMessage, resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const shipId = "55555555-5555-4555-8555-555555555555";
const questionId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const created = "2026-12-01T00:00:00.000Z";

function minutesAgo(minutes: number) {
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

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function seed(stationId: string | null = specId) {
  db.authenticated = true;
  db.stations = [
    station(inputId, "Input", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
    station(shipId, "Ship", 4),
  ];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: minutesAgo(5),
      stationId,
      status: "in_progress",
      statusChangedAt: minutesAgo(5),
    },
  ];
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

function watchPosts() {
  const posts: { csrf: string | null; body: unknown }[] = [];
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
          posts.push({ csrf: request.headers.get(CSRF_HEADER), body });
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

describe("conversation", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("renders messages in order with role, author, time, and safe markdown", async () => {
    seed();
    const oldest = minutesAgo(30);
    const middle = minutesAgo(10);
    const newest = minutesAgo(2);
    db.messages = {
      [itemId]: [
        stored({
          id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
          kind: "comment",
          role: "inspector",
          author: "",
          body: "Ship it",
          createdAt: newest,
        }),
        stored({
          id: questionId,
          kind: "question",
          role: "builder",
          author: "Grace Hopper",
          body: "What is the limit?",
          createdAt: middle,
        }),
        stored({
          id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Hello **team**\n\n<script>alert(1)</script>",
          createdAt: oldest,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);

    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    expect(
      await within(aside).findByRole("heading", {
        name: "Conversation - Spec",
      }),
    ).toBeInTheDocument();
    expect(aside.textContent).toMatch(
      /Ada Lovelace[\s\S]*Builder[\s\S]*Inspector/,
    );
    expect(aside.textContent).toMatch(
      /Hello[\s\S]*What is the limit\?[\s\S]*Ship it/,
    );
    expect(within(aside).getByText("Ada Lovelace")).toBeInTheDocument();
    expect(within(aside).getByText("AL")).toBeInTheDocument();
    expect(within(aside).getByText("Builder")).toBeInTheDocument();
    expect(within(aside).queryByText("Grace Hopper")).not.toBeInTheDocument();
    const ship = within(aside).getByText("Ship it").closest("article");
    expect(ship).not.toHaveTextContent("Ada Lovelace");
    expect(ship).toHaveTextContent("Inspector");
    expect(within(aside).getByText("30 min ago")).toHaveAttribute(
      "title",
      formatDate(oldest),
    );
    expect(within(aside).getByText("team").tagName).toBe("STRONG");
    expect(aside.querySelector("script")).toBeNull();
    expect(aside).toHaveTextContent("<script>alert(1)</script>");
    const question = within(aside)
      .getByText("What is the limit?")
      .closest("article");
    expect(question).toHaveClass("border-accent");
    expect(question).toHaveTextContent("Builder asks");
    expect(within(aside).getByText("1 open question")).toBeInTheDocument();
    expect(within(aside).queryByText("Answered")).not.toBeInTheDocument();
  });

  it("shows the empty conversation prompt on the current station", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("No messages yet. Start the conversation below."),
    ).toBeInTheDocument();
  });

  it("shows a loading status until the conversation arrives", async () => {
    seed();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items/:itemId/messages", async () => {
        await gate;
        return HttpResponse.json({ messages: [] });
      }),
    );
    renderApp(`/items/${itemId}`);
    try {
      const loading = await screen.findByText("Loading conversation…");
      expect(loading).toHaveAttribute("role", "status");
      release();
      expect(
        await screen.findByText(
          "No messages yet. Start the conversation below.",
        ),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });

  it("retries a failed conversation load", async () => {
    seed();
    let calls = 0;
    server.use(
      http.get("/api/items/:itemId/messages", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ messages: [] });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    expect(await within(aside).findByRole("alert")).toHaveTextContent(
      "Could not load the conversation.",
    );
    await user.click(within(aside).getByRole("button", { name: "Retry" }));
    expect(
      await within(aside).findByText(
        "No messages yet. Start the conversation below.",
      ),
    ).toBeInTheDocument();
  });

  it("sends a comment and a question without a role", async () => {
    seed();
    const watched = watchPosts();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    expect(within(aside).queryByText("Message type")).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("radio", { name: "Comment" }),
    ).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("radio", { name: "Question" }),
    ).not.toBeInTheDocument();
    expect(within(aside).getByText("Message")).toHaveClass("sr-only");
    expect(
      within(aside).queryByRole("tab", { name: "Write" }),
    ).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("tab", { name: "Preview" }),
    ).not.toBeInTheDocument();
    const box = aside.querySelector("[data-slot=composer-box]");
    expect(box).not.toBeNull();
    expect(box).toContainElement(message);
    expect(box).toContainElement(
      within(aside).getByRole("button", { name: "Needs an answer" }),
    );
    expect(box).toContainElement(
      within(aside).getByRole("button", { name: "Preview" }),
    );
    expect(box).toContainElement(
      within(aside).getByRole("button", { name: "Send" }),
    );
    expect(
      within(aside).getByRole("button", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-pressed", "false");
    expect(message).toHaveAttribute("placeholder", "Write a comment...");
    expect(message).toHaveAttribute("rows", "1");
    const send = screen.getByRole("button", { name: "Send" });
    expect(send).toBeDisabled();
    await user.type(message, "   ");
    expect(send).toBeDisabled();
    await user.clear(message);
    await user.type(message, "  Hello team  ");
    expect(send).toBeEnabled();
    await user.click(send);

    expect(await screen.findByText("Hello team")).toBeInTheDocument();
    expect(message).toHaveValue("");
    expect(
      screen.getByRole("button", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-pressed", "false");
    await watched.flush();
    expect(watched.posts[0]).toEqual({
      csrf: CSRF_VALUE,
      body: { kind: "comment", body: "Hello team" },
    });
    expect(watched.posts[0]?.body).not.toHaveProperty("role");

    await user.click(screen.getByRole("button", { name: "Needs an answer" }));
    expect(
      screen.getByRole("button", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(message).toHaveAttribute("placeholder", "Ask a question...");
    await user.type(message, "Why?");
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByText("Why?")).toBeInTheDocument();
    expect(
      screen.getByPlaceholderText("Write an answer..."),
    ).toBeInTheDocument();
    expect(screen.getByText("1 open question")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-pressed", "false");
    expect(message).toHaveValue("");
    expect(message).toHaveAttribute("placeholder", "Write a comment...");
    await watched.flush();
    expect(watched.posts[1]).toEqual({
      csrf: CSRF_VALUE,
      body: { kind: "question", body: "Why?" },
    });
    watched.stop();
  });

  it("keeps the draft and retries a rejected send", async () => {
    seed();
    server.use(
      http.post("/api/items/:itemId/messages", () => {
        server.resetHandlers();
        return HttpResponse.json(
          {
            error: {
              code: "invalid_request",
              message: "body must be at most 10000 characters",
            },
          },
          { status: 400 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    await user.click(screen.getByRole("button", { name: "Needs an answer" }));
    await user.type(message, "Keep me");
    await user.click(screen.getByRole("button", { name: "Send" }));
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    const alert = await within(aside).findByRole("alert");
    expect(alert).toHaveTextContent("body must be at most 10000 characters");
    expect(
      aside.querySelector("[data-slot=composer-box]")?.nextElementSibling,
    ).toBe(alert);
    expect(message).toHaveValue("Keep me");
    expect(
      screen.getByRole("button", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByText("Keep me")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(message).toHaveValue("");
    expect(db.messages[itemId]?.[0]?.kind).toBe("question");
    expect(db.messages[itemId]?.[0]?.body).toBe("Keep me");
  });

  it("answers an open question and clears the count", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "What is the limit?",
          createdAt: minutesAgo(4),
        }),
      ],
    };
    const watched = watchPosts();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    const answer = await within(aside).findByLabelText("Answer");
    const send = within(aside).getByRole("button", { name: "Answer" });
    expect(send).toBeDisabled();
    await user.type(answer, "   ");
    expect(send).toBeDisabled();
    await user.clear(answer);
    await user.type(answer, "Ten tries");
    expect(send).toBeEnabled();
    await user.click(send);

    expect(await within(aside).findByText("Answered")).toBeInTheDocument();
    expect(within(aside).getByText("Ten tries")).toBeInTheDocument();
    expect(
      within(aside).queryByText("1 open question"),
    ).not.toBeInTheDocument();
    expect(within(aside).queryByLabelText("Answer")).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: "Answer" }),
    ).not.toBeInTheDocument();
    await watched.flush();
    expect(watched.posts[0]).toEqual({
      csrf: CSRF_VALUE,
      body: { kind: "answer", body: "Ten tries", replyTo: questionId },
    });
    expect(watched.posts[0]?.body).not.toHaveProperty("role");
    expect(
      db.messages[itemId]?.find((message) => message.id === questionId)
        ?.resolved,
    ).toBe(true);
    watched.stop();
  });

  it("keeps an answer draft when sending fails", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "What is the limit?",
          createdAt: minutesAgo(4),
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
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    await user.type(await within(aside).findByLabelText("Answer"), "Ten tries");
    await user.click(within(aside).getByRole("button", { name: "Answer" }));
    expect(await within(aside).findByRole("alert")).toHaveTextContent(
      "replyTo must be a question",
    );
    expect(within(aside).getByLabelText("Answer")).toHaveValue("Ten tries");
    await user.click(within(aside).getByRole("button", { name: "Answer" }));
    expect(await within(aside).findByText("Answered")).toBeInTheDocument();
    expect(within(aside).queryByLabelText("Answer")).not.toBeInTheDocument();
  });

  it("sends the composer with Ctrl+Enter", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    await user.type(message, "Hello");
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(await screen.findByText("Hello")).toBeInTheDocument();
    expect(message).toHaveValue("");
  });

  it("sends the composer with Cmd+Enter", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    await user.type(message, "Hello");
    await user.keyboard("{Meta>}{Enter}{/Meta}");
    expect(await screen.findByText("Hello")).toBeInTheDocument();
    expect(message).toHaveValue("");
  });

  it("inserts a newline on Enter without sending", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    await user.type(message, "Hello");
    await user.keyboard("{Enter}");
    await user.type(message, "World");
    expect(message).toHaveValue("Hello\nWorld");
    expect(
      screen.getByText("No messages yet. Start the conversation below."),
    ).toBeInTheDocument();
  });

  it("grows the composer with the text up to 8 lines", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    expect(message).toHaveAttribute("rows", "1");
    await user.type(message, "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight");
    expect(message).toHaveAttribute("rows", "8");
    await user.type(message, "\nnine\nten");
    expect(message).toHaveAttribute("rows", "8");
  });

  it("previews markdown in place of the composer field", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    await user.click(within(aside).getByRole("button", { name: "Preview" }));
    expect(within(aside).getByText("Nothing to preview")).toBeInTheDocument();
    expect(within(aside).queryByLabelText("Message")).not.toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: "Write" }),
    ).toBeInTheDocument();
    await user.click(within(aside).getByRole("button", { name: "Write" }));
    await user.type(
      within(aside).getByLabelText("Message"),
      "**bold**\n\n<script>alert(1)</script>",
    );
    await user.click(within(aside).getByRole("button", { name: "Preview" }));
    expect(within(aside).getByText("bold").tagName).toBe("STRONG");
    expect(aside.querySelector("script")).toBeNull();
    expect(aside).toHaveTextContent("<script>alert(1)</script>");
    await user.click(within(aside).getByRole("button", { name: "Write" }));
    expect(within(aside).getByLabelText("Message")).toHaveValue(
      "**bold**\n\n<script>alert(1)</script>",
    );
  });

  it("disables send while a send is pending", async () => {
    seed();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post("/api/items/:itemId/messages", async () => {
        await gate;
        server.resetHandlers();
        return HttpResponse.json(
          {
            error: {
              code: "internal",
              message: "hold",
            },
          },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const message = await screen.findByLabelText("Message");
    await user.type(message, "Hold");
    const send = screen.getByRole("button", { name: "Send" });
    await user.click(send);
    try {
      await waitFor(() => {
        expect(send).toBeDisabled();
      });
      expect(message).toHaveValue("Hold");
    } finally {
      release();
    }
    expect(await screen.findByRole("alert")).toHaveTextContent("hold");
    expect(send).toBeEnabled();
  });

  it("keeps Write and Preview tabs on other markdown forms", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(
      within(dialog).getByRole("tab", { name: "Write" }),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByRole("tab", { name: "Preview" }),
    ).toBeInTheDocument();
  });

  it("lists earlier stations and makes them read-only", async () => {
    seed(buildId);
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          stationId: buildId,
          kind: "question",
          body: "Current question",
          createdAt: minutesAgo(3),
        }),
        stored({
          id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
          stationId: inputId,
          kind: "comment",
          body: "Earlier note",
          createdAt: minutesAgo(8),
        }),
      ],
    };
    const urls: string[] = [];
    const listener = ({ request }: { request: Request }) => {
      const url = new URL(request.url);
      if (request.method === "GET" && url.pathname.endsWith("/messages")) {
        urls.push(request.url);
      }
    };
    server.events.on("request:start", listener);
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    expect(
      await within(aside).findByText("Current question"),
    ).toBeInTheDocument();
    const earlier = await within(aside).findByRole("button", {
      name: /Earlier stations/,
    });
    expect(earlier).toHaveTextContent("Earlier stations: Inbox, Input, Spec");
    expect(earlier).toHaveAttribute("aria-expanded", "false");
    await user.click(earlier);
    expect(earlier).toHaveAttribute("aria-expanded", "true");
    expect(
      within(aside)
        .getAllByRole("button")
        .map((button) => button.textContent)
        .filter((text) =>
          ["Inbox", "Input", "Spec", "Build (current)"].includes(text ?? ""),
        ),
    ).toEqual(["Inbox", "Input", "Spec", "Build (current)"]);
    await user.click(within(aside).getByRole("button", { name: "Input" }));
    expect(await within(aside).findByText("Earlier note")).toBeInTheDocument();
    expect(
      within(aside).queryByText("Current question"),
    ).not.toBeInTheDocument();
    expect(within(aside).queryByLabelText("Message")).not.toBeInTheDocument();
    expect(within(aside).queryByLabelText("Answer")).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: "Answer" }),
    ).not.toBeInTheDocument();
    expect(
      within(aside).getByText(/This is an earlier station/),
    ).toHaveTextContent(
      "This is an earlier station. Switch to Build to write.",
    );
    expect(urls.some((url) => url.includes(`stationId=${inputId}`))).toBe(true);
    server.events.removeListener("request:start", listener);
  });

  it("hides the station picker for an inbox item", async () => {
    seed(null);
    const urls: string[] = [];
    const listener = ({ request }: { request: Request }) => {
      const url = new URL(request.url);
      if (request.method === "GET" && url.pathname.endsWith("/messages")) {
        urls.push(request.url);
      }
    };
    server.events.on("request:start", listener);
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    expect(
      await within(aside).findByRole("heading", {
        name: "Conversation - Inbox",
      }),
    ).toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: /Earlier stations/ }),
    ).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("combobox", { name: "Station" }),
    ).not.toBeInTheDocument();
    await waitFor(() => {
      expect(urls.some((url) => url.includes("stationId=inbox"))).toBe(true);
    });
    server.events.removeListener("request:start", listener);
  });
});

describe("conversation layout", () => {
  beforeEach(() => {
    setViewportWidth(1280);
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "question",
          body: "What is the limit?",
          createdAt: minutesAgo(4),
        }),
      ],
    };
  });

  it("keeps the aside in the grid on a wide window", async () => {
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    const artifact = await screen.findByRole("region", { name: "Artifact" });
    expect(aside.closest("[data-slot='panes-row']")).toHaveClass(
      "grid",
      "grid-cols-[minmax(0,2fr)_minmax(340px,1fr)]",
    );
    expect(
      aside.compareDocumentPosition(artifact) &
        Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: /^Conversation/ }),
    ).not.toBeInTheDocument();
  });

  it("jumps to the conversation between the breakpoints", async () => {
    renderApp(`/items/${itemId}`);
    await screen.findByRole("complementary", { name: "Conversation" });
    setViewportWidth(800);
    const jump = await screen.findByRole("button", {
      name: "Conversation - 1 open question",
    });
    expect(jump).toHaveClass("lg:hidden");
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    const scroll = vi.fn();
    aside.scrollIntoView = scroll;
    const user = userEvent.setup();
    await user.click(jump);
    expect(scroll).toHaveBeenCalled();
    expect(
      screen.getByRole("heading", { name: "Conversation - Spec" }),
    ).toHaveFocus();
  });

  it("opens a phone sheet from the bar and closes it", async () => {
    setViewportWidth(390);
    const { router } = renderApp(`/items/${itemId}`);
    expect(
      screen.queryByRole("complementary", { name: "Conversation" }),
    ).not.toBeInTheDocument();
    const bar = await screen.findByRole("button", { name: /1 open/ });
    expect(bar).toHaveTextContent("Conversation");
    expect(bar).toHaveAttribute("aria-haspopup", "dialog");
    const user = userEvent.setup();
    await user.click(bar);
    const dialog = await screen.findByRole("dialog", { name: "Conversation" });
    expect(
      within(dialog).getByRole("heading", { name: "Conversation - Spec" }),
    ).toBeInTheDocument();
    expect(router.state.location.href).toContain("conversation=open");

    await user.keyboard("{Escape}");
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    expect(router.state.location.href).not.toContain("conversation=");

    await user.click(screen.getByRole("button", { name: /Conversation/ }));
    expect(
      await screen.findByRole("dialog", { name: "Conversation" }),
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "Close conversation" }),
    );
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    expect(router.state.location.href).not.toContain("conversation=");
  });

  it("opens on a swipe up and closes on a swipe down", async () => {
    setViewportWidth(390);
    renderApp(`/items/${itemId}`);
    const bar = await screen.findByRole("button", { name: /Conversation/ });
    const pointer = { pointerId: 1, pointerType: "touch" as const };
    fireEvent.pointerDown(bar, { ...pointer, clientX: 10, clientY: 200 });
    fireEvent.pointerMove(bar, { ...pointer, clientX: 10, clientY: 140 });
    fireEvent.pointerUp(bar, { ...pointer, clientX: 10, clientY: 140 });
    expect(
      await screen.findByRole("dialog", { name: "Conversation" }),
    ).toBeInTheDocument();

    const handle = document.querySelector("[data-slot=sheet-handle]");
    if (!handle) throw new Error("missing sheet handle");
    fireEvent.pointerDown(handle, { ...pointer, clientX: 10, clientY: 10 });
    fireEvent.pointerMove(handle, { ...pointer, clientX: 10, clientY: 120 });
    fireEvent.pointerUp(handle, { ...pointer, clientX: 10, clientY: 120 });
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
  });

  it("closes the sheet when the router goes back", async () => {
    setViewportWidth(390);
    const { router } = renderApp(`/items/${itemId}`);
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: /Conversation/ }),
    );
    expect(
      await screen.findByRole("dialog", { name: "Conversation" }),
    ).toBeInTheDocument();
    act(() => {
      router.history.back();
    });
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    expect(router.state.location.href).not.toContain("conversation=");
  });

  it("keeps the composer draft across the sheet and a resize", async () => {
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: /Conversation/ }),
    );
    const message = await screen.findByLabelText("Message");
    await user.type(message, "keep me");
    await user.keyboard("{Escape}");
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    await user.click(screen.getByRole("button", { name: /Conversation/ }));
    expect(await screen.findByLabelText("Message")).toHaveValue("keep me");
    setViewportWidth(1280);
    expect(await screen.findByLabelText("Message")).toHaveValue("keep me");
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeInTheDocument();
  });
});

describe("message mocks", () => {
  it("clears stored messages with the mock database", () => {
    db.messages = {
      [itemId]: [
        stored({
          id: questionId,
          kind: "comment",
          body: "secret",
          createdAt: created,
        }),
      ],
    };
    resetMockDb();
    expect(db.messages).toEqual({});
  });

  it("lists and rejects message writes the way the gateway does", async () => {
    const post = (body: unknown, headers?: HeadersInit) =>
      fetch(`/api/items/${itemId}/messages`, {
        method: "POST",
        headers: headers ?? {
          [CSRF_HEADER]: CSRF_VALUE,
          "content-type": "application/json",
        },
        body: typeof body === "string" ? body : JSON.stringify(body),
      });

    expect((await fetch(`/api/items/${itemId}/messages`)).status).toBe(401);
    expect((await post({ kind: "comment", body: "Hi" }, {})).status).toBe(403);
    expect((await post({ kind: "comment", body: "Hi" })).status).toBe(401);

    db.authenticated = true;
    expect((await fetch(`/api/items/${itemId}/messages`)).status).toBe(404);
    expect((await post("{")).status).toBe(400);
    expect((await post({ kind: "note", body: "Hi" })).status).toBe(400);
    expect((await post({ kind: "comment", body: "  " })).status).toBe(400);
    expect(
      (await (await post({ kind: "comment", body: "Hi", extra: true })).json())
        .error.message,
    ).toBe("invalid request");
    expect(
      (
        await (
          await post({ kind: "comment", body: "Hi", role: "builder" })
        ).json()
      ).error.message,
    ).toBe("role must be human for a browser session");
    expect(
      (await (await post({ kind: "comment", body: "x".repeat(10001) })).json())
        .error.message,
    ).toBe("body must be at most 10000 characters");
    expect(
      (await post({ kind: "comment", body: "Hi", replyTo: "x" })).status,
    ).toBe(400);
    expect((await post({ kind: "answer", body: "Hi" })).status).toBe(400);

    seed();
    const blank = await fetch(`/api/items/${itemId}/messages?stationId=`);
    expect(blank.status).toBe(400);
    expect((await blank.json()).error.message).toBe(
      "stationId must be a station id or inbox",
    );
    const empty = await fetch(
      `/api/items/${itemId}/messages?stationId=${specId}`,
    );
    expect(await empty.json()).toEqual({ messages: [] });

    const comment = await post({ kind: "comment", body: " Hello " });
    expect(comment.status).toBe(201);
    const storedComment = await comment.json();
    expect(storedComment.role).toBe("human");
    expect(storedComment.author).toBe("Ada Lovelace");
    expect(storedComment.stationId).toBe(specId);
    expect(storedComment.body).toBe(" Hello ");
    expect(storedComment.replyTo).toBeNull();

    const inbox = await fetch(`/api/items/${itemId}/messages?stationId=inbox`);
    expect(await inbox.json()).toEqual({ messages: [] });

    const question = await post({ kind: "question", body: "Why?" });
    const asked = await question.json();
    const missing = await post({
      kind: "answer",
      body: "Because",
      replyTo: "00000000-0000-4000-8000-000000000099",
    });
    expect(missing.status).toBe(400);
    const answer = await post({
      kind: "answer",
      body: "Because",
      replyTo: asked.id,
    });
    expect(answer.status).toBe(201);
    expect((await answer.json()).stationId).toBe(specId);
    const listed = await fetch(
      `/api/items/${itemId}/messages?stationId=${specId}`,
    );
    const messages = (await listed.json()).messages as MockMessage[];
    expect(messages.map((message) => message.kind)).toEqual([
      "comment",
      "question",
      "answer",
    ]);
    expect(messages[1]?.resolved).toBe(true);
  });
});
