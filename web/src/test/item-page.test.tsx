import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact, resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import {
  findVersionMenu,
  itemBoardLink,
  openDocumentMenu,
  selectedVersionText,
} from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";

const csrf = {
  [CSRF_HEADER]: CSRF_VALUE,
  "content-type": "application/json",
};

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

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(
  version: number,
  stationId: string,
  status: string,
  content: string,
  extra: Partial<MockArtifact> = {},
): MockArtifact {
  return {
    version,
    stationId,
    type: "text",
    status,
    content,
    note: null,
    createdBy: "Ada Lovelace",
    createdAt: minutesAgo(version),
    inspections: [],
    ...extra,
  };
}

function seedItem(
  extra: {
    id?: string;
    stationId?: string | null;
    status?: string;
    description?: string | null;
    source?: string | null;
    title?: string;
  } = {},
) {
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: extra.id ?? itemId,
      title: extra.title ?? "Rate-limit login",
      description:
        extra.description === undefined
          ? "Too many tries\non the login form."
          : extra.description,
      source:
        extra.source === undefined ? "https://example.com/x" : extra.source,
      createdAt: minutesAgo(5),
      stationId: extra.stationId === undefined ? specId : extra.stationId,
      status: extra.status ?? "in_progress",
      statusChangedAt: minutesAgo(5),
    },
  ];
}

describe("item page", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("opens from a board card and shows the header", async () => {
    seedItem();
    const user = userEvent.setup();
    const { router } = renderApp("/board");

    const card = await screen.findByRole("link", { name: /Rate-limit login/ });
    expect(card).toHaveAttribute("href", `/items/${itemId}`);
    await user.click(card);

    expect(router.state.location.pathname).toBe(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Rate-limit login",
      }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe("Rate-limit login · Assemble"),
    );
    await openDetailsTab();
    const description = screen.getByText(/Too many tries/).closest("p");
    expect(description?.innerHTML).toMatch(
      /Too many tries<br\s*\/?>\s*on the login form\./,
    );
    const source = screen.getByRole("link", { name: "example.com" });
    expect(source).toHaveAttribute("href", "https://example.com/x");
    expect(source).toHaveAttribute("target", "_blank");
    expect(source).toHaveAttribute("rel", "noopener noreferrer");
    expect(
      await screen.findByRole("button", { name: "Spec, In progress" }),
    ).toBeInTheDocument();
    expect(screen.getByText("In progress")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Open link" }),
    ).not.toBeInTheDocument();
    const back = itemBoardLink();
    expect(back).toHaveTextContent("Board");
    await user.click(back);
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
  });

  it("shows the current artifact and filters older stations", async () => {
    seedItem();
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "superseded", "First draft", {
          createdBy: "Grace Hopper",
          createdAt: minutesAgo(60),
        }),
        artifact(2, specId, "outdated", "Sent back", {
          note: "Needs work",
          createdAt: minutesAgo(30),
        }),
        artifact(3, specId, "archived", "Mystery draft", {
          createdAt: minutesAgo(15),
        }),
        artifact(4, specId, "current", "Current draft", {
          note: "Ship it",
          createdAt: minutesAgo(2),
        }),
        artifact(9, inputId, "current", "Earlier station secret", {
          createdAt: minutesAgo(1),
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v4 current");
    expect(await screen.findByText("Current draft")).toBeInTheDocument();
    expect(screen.getByText('"Ship it"')).toBeInTheDocument();
    const submitted = screen.getByRole("button", {
      name: "Submitted 2 min ago",
    });
    expect(submitted).toBeInTheDocument();
    const versionRow = submitted.closest("[data-slot='version-row']");
    if (!(versionRow instanceof HTMLElement)) {
      throw new Error("missing version row");
    }
    expect(within(versionRow).getByText("Ada Lovelace")).toHaveClass("sr-only");
    expect(
      screen.queryByText("Earlier station secret"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Back to current" }),
    ).not.toBeInTheDocument();

    const select = screen.getByRole("combobox", { name: "Version" });
    expect(
      within(select)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["v4 current", "v3 superseded", "v2 outdated", "v1 superseded"]);

    await user.selectOptions(select, "1");
    expect(selectedVersionText()).toBe("v1 superseded");
    expect(await screen.findByText("First draft")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Submitted 1 hr ago" }),
    ).toBeInTheDocument();
    expect(screen.queryByText('"Ship it"')).not.toBeInTheDocument();

    await user.selectOptions(select, "2");
    expect(await screen.findByText("Sent back")).toBeInTheDocument();
    expect(screen.getByText("Outdated")).toBeInTheDocument();
    expect(screen.getByText('"Needs work"')).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v2 outdated");

    await user.selectOptions(select, "3");
    expect(await screen.findByText("Mystery draft")).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v3 superseded");
    expect(screen.queryByText("Outdated")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Back to current" }));
    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v4 current");
    expect(
      screen.queryByRole("button", { name: "Back to current" }),
    ).not.toBeInTheDocument();
  });

  it("renders the conversation aside in the right grid column", async () => {
    seedItem();
    renderApp(`/items/${itemId}`);
    await screen.findByText(
      "No artifact yet. The builder of this station has not submitted one.",
    );
    const aside = screen.getByRole("complementary", {
      name: "Conversation",
    });
    expect(aside).toHaveAttribute("data-slot", "conversation");
    expect(aside.closest("[data-slot='panes-row']")).toHaveClass(
      "grid",
      "grid-cols-[minmax(0,2fr)_minmax(340px,1fr)]",
    );
    const artifactPane = screen.getByRole("region", { name: "Artifact" });
    expect(
      aside.compareDocumentPosition(artifactPane) &
        Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: /^Conversation/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /^Conversation/ }),
    ).not.toBeInTheDocument();
  });

  it("shows the empty state for a station and for the inbox", async () => {
    seedItem({ stationId: specId });
    const stationPage = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText(
        "No artifact yet. The builder of this station has not submitted one.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Submit artifact" }),
    ).toBeEnabled();
    stationPage.unmount();

    seedItem({ stationId: null, status: "in_progress" });
    db.stations = [];
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("No artifact yet. This item is in the Inbox."),
    ).toBeInTheDocument();
    const submit = await screen.findByRole("button", {
      name: "Submit artifact",
    });
    expect(submit).toBeDisabled();
    expect(submit.parentElement).toHaveAttribute(
      "title",
      "This item is in the Inbox.",
    );
    expect(
      document.getElementById(submit.getAttribute("aria-describedby") ?? ""),
    ).toHaveTextContent("This item is in the Inbox.");
    expect(
      document.getElementById(submit.getAttribute("aria-describedby") ?? ""),
    ).toHaveClass("sr-only");
  });

  it("explains why submit is disabled", async () => {
    seedItem({ status: "awaiting_review" });
    const review = renderApp(`/items/${itemId}`);
    const waiting = await screen.findByRole("button", {
      name: "Submit artifact",
    });
    expect(waiting).toBeDisabled();
    expect(waiting.parentElement).toHaveAttribute(
      "title",
      "This item is awaiting review.",
    );
    expect(
      document.getElementById(waiting.getAttribute("aria-describedby") ?? ""),
    ).toHaveTextContent("This item is awaiting review.");
    review.unmount();

    seedItem({ status: "done" });
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Shipped")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    await openDocumentMenu(userEvent.setup());
    const done = await screen.findByRole("menuitem", {
      name: "Submit new version",
    });
    expect(done).toHaveAttribute("aria-disabled", "true");
    expect(done).toHaveAttribute("title", "This item is done.");
  });

  it("submits a version and shows it as current", async () => {
    seedItem({ status: "in_progress" });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Submit artifact" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    const submit = within(dialog).getByRole("button", { name: /^Submit$/ });
    expect(submit).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Content"), "   ");
    expect(submit).toBeDisabled();
    await user.clear(within(dialog).getByLabelText("Content"));
    await user.type(within(dialog).getByLabelText("Content"), "Hello **team**");
    await user.type(within(dialog).getByLabelText("Note"), "first pass");
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v1 current");
    expect((await screen.findByText("team")).tagName).toBe("STRONG");
    expect(screen.getByText('"first pass"')).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Spec, Awaiting review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Submit new version" }),
    ).not.toBeInTheDocument();
    await openDocumentMenu(user);
    const again = await screen.findByRole("menuitem", {
      name: "Submit new version",
    });
    expect(again).toHaveAttribute("aria-disabled", "true");
    expect(again).toHaveAttribute("title", "This item is awaiting review.");
    expect(db.items[0]?.status).toBe("awaiting_review");
    expect(db.artifacts[itemId]?.[0]?.status).toBe("current");
    expect(db.artifacts[itemId]?.[0]?.content).toBe("Hello **team**");
  });

  it("keeps the dialog open when submit is rejected", async () => {
    seedItem();
    server.use(
      http.post("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "invalid_request",
              message: "note must be at most 2000 characters",
            },
          },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Submit artifact" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    await user.type(within(dialog).getByLabelText("Content"), "Hello");
    await user.type(within(dialog).getByLabelText("Note"), "keep me");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "note must be at most 2000 characters",
    );
    expect(within(dialog).getByLabelText("Content")).toHaveValue("Hello");
    expect(within(dialog).getByLabelText("Note")).toHaveValue("keep me");
    expect(
      screen.getByRole("dialog", { name: "Submit artifact" }),
    ).toBeInTheDocument();
    expect(db.artifacts[itemId]).toBeUndefined();
  });

  it("keeps the dialog open when the item is not accepting an artifact", async () => {
    seedItem();
    server.use(
      http.post("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "not_accepting_artifact",
              message: "item is not accepting an artifact",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Submit artifact" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    await user.type(within(dialog).getByLabelText("Content"), "Hello");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "item is not accepting an artifact",
    );
    expect(within(dialog).getByLabelText("Content")).toHaveValue("Hello");
  });

  it("reports a network failure without clearing the form", async () => {
    seedItem();
    server.use(
      http.post("/api/items/:itemId/artifacts", () => HttpResponse.error()),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Submit artifact" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    await user.type(within(dialog).getByLabelText("Content"), "Hello");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not submit the artifact. Check your connection and try again.",
    );
    expect(within(dialog).getByLabelText("Content")).toHaveValue("Hello");
  });

  it("shows a missing item and returns to the board", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/items/00000000-0000-4000-8000-000000000099");

    expect(
      await screen.findByRole("heading", { name: "Item not found" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: "Back to Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
  });

  it("retries a failed item load", async () => {
    seedItem();
    let calls = 0;
    server.use(
      http.get("/api/items/:itemId", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        const item = db.items[0];
        return HttpResponse.json({
          ...item,
          createdBy: db.user.displayName,
        });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the item.",
    );
    expect(
      screen.queryByRole("heading", { name: "Rate-limit login" }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
  });

  it("retries a failed artifact list and keeps the header", async () => {
    seedItem();
    let calls = 0;
    server.use(
      http.get("/api/items/:itemId/artifacts", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ artifacts: [] });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the artifact.",
    );
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByText(
        "No artifact yet. The builder of this station has not submitted one.",
      ),
    ).toBeInTheDocument();
  });

  it("retries a failed artifact version and keeps the header", async () => {
    seedItem();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    let calls = 0;
    server.use(
      http.get("/api/items/:itemId/artifacts/:version", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        const row = db.artifacts[itemId]?.[0];
        return HttpResponse.json({
          ...row,
          inspections: row?.inspections ?? [],
        });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the artifact.",
    );
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Current draft")).toBeInTheDocument();
  });

  it("sends a signed-out item read to the sign-in page", async () => {
    seedItem();
    server.use(
      http.get("/api/items/:itemId", () =>
        HttpResponse.json(
          { error: { code: "unauthenticated", message: "Sign in required" } },
          { status: 401 },
        ),
      ),
    );
    renderApp(`/items/${itemId}`);

    expect(
      await screen.findByRole("link", { name: "Sign in" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Item not found" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Could not load the item."),
    ).not.toBeInTheDocument();
  });

  it("shows a loading status until the item arrives", async () => {
    seedItem();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items/:itemId", async () => {
        await gate;
        const item = db.items[0];
        return HttpResponse.json({ ...item, createdBy: db.user.displayName });
      }),
    );
    renderApp(`/items/${itemId}`);
    try {
      expect(await screen.findByRole("status")).toHaveTextContent(
        "Loading item…",
      );
      release();
      expect(
        await screen.findByRole("heading", { name: "Rate-limit login" }),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });
});

describe("artifact mocks", () => {
  it("clears stored versions with the rest of the mock database", () => {
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "SECRET-CONTENT")],
    };
    resetMockDb();
    expect(db.artifacts).toEqual({});
    expect(db.authenticated).toBe(false);
  });

  it("reads one item and lists versions without content", async () => {
    expect((await fetch(`/api/items/${itemId}`)).status).toBe(401);
    expect((await fetch(`/api/items/${itemId}/artifacts`)).status).toBe(401);
    db.authenticated = true;
    expect((await fetch(`/api/items/${itemId}`)).status).toBe(404);
    expect((await fetch(`/api/items/${itemId}/artifacts`)).status).toBe(404);

    seedItem();
    db.artifacts = {
      [itemId]: [
        artifact(1, inputId, "current", "SECRET-CONTENT", {
          createdAt: "2026-12-01T00:00:00.000Z",
          note: "older",
        }),
        artifact(2, specId, "current", "newer secret", {
          createdAt: "2026-12-02T00:00:00.000Z",
          note: "newer",
        }),
      ],
    };

    const item = await (await fetch(`/api/items/${itemId}`)).json();
    expect(item.title).toBe("Rate-limit login");
    expect(item.createdBy).toBe("Ada Lovelace");

    const list = await (await fetch(`/api/items/${itemId}/artifacts`)).json();
    expect(
      list.artifacts.map((row: { version: number }) => row.version),
    ).toEqual([2, 1]);
    expect(list.artifacts[0]).not.toHaveProperty("content");
    expect(JSON.stringify(list)).not.toContain("SECRET-CONTENT");
    expect(JSON.stringify(list)).not.toContain("newer secret");
    expect(list.artifacts[0].note).toBe("newer");

    const missingStation = await fetch(`/api/items/${itemId}/artifacts/2`);
    expect(missingStation.status).toBe(400);
    expect((await missingStation.json()).error.message).toBe(
      "stationId must be a station id",
    );
    const blankStation = await fetch(
      `/api/items/${itemId}/artifacts/2?stationId=`,
    );
    expect(blankStation.status).toBe(400);
    const unknown = await fetch(
      `/api/items/${itemId}/artifacts/9?stationId=${specId}`,
    );
    expect(unknown.status).toBe(404);
    expect((await unknown.json()).error.message).toBe("artifact not found");

    const found = await fetch(
      `/api/items/${itemId}/artifacts/2?stationId=${specId}`,
    );
    expect(found.status).toBe(200);
    const body = await found.json();
    expect(body.content).toBe("newer secret");
    expect(body.inspections).toEqual([]);
    expect(body.stationId).toBe(specId);
  });

  it("rejects a bad submit and stores the next version", async () => {
    const post = (body: unknown, headers: HeadersInit = csrf) =>
      fetch(`/api/items/${itemId}/artifacts`, {
        method: "POST",
        headers,
        body: typeof body === "string" ? body : JSON.stringify(body),
      });

    expect(
      (await post({ content: "Hello" }, { "content-type": "application/json" }))
        .status,
    ).toBe(403);
    expect((await post({ content: "Hello" })).status).toBe(401);
    db.authenticated = true;
    expect((await post("{")).status).toBe(400);
    expect((await post({ content: "  " })).status).toBe(400);
    expect((await post({ content: 1 })).status).toBe(400);
    expect((await post({ content: "Hello", note: 1 })).status).toBe(400);
    expect((await post({ content: "Hello", type: "html" })).status).toBe(400);
    expect(
      (await (await post({ content: "á".repeat(100001) })).json()).error
        .message,
    ).toBe("content must be at most 100000 characters");
    expect(
      (await (await post({ content: "Hello", note: "n".repeat(2001) })).json())
        .error.message,
    ).toBe("note must be at most 2000 characters");

    seedItem({ stationId: null });
    db.stations = [];
    expect((await post({ content: "Hello" })).status).toBe(409);
    seedItem({ status: "awaiting_review" });
    expect((await (await post({ content: "Hello" })).json()).error.code).toBe(
      "not_accepting_artifact",
    );
    seedItem({ status: "done" });
    expect((await post({ content: "Hello" })).status).toBe(409);

    seedItem({ status: "changes_requested" });
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "current", "previous", {
          createdAt: "2026-12-01T00:00:00.000Z",
        }),
        artifact(3, inputId, "current", "other station", {
          createdAt: "2026-12-01T00:00:00.000Z",
        }),
      ],
    };
    const created = await post({
      content: " hello ",
      note: "  keep  ",
    });
    expect(created.status).toBe(201);
    const stored = await created.json();
    expect(stored.version).toBe(2);
    expect(stored.status).toBe("current");
    expect(stored.type).toBe("text");
    expect(stored.content).toBe(" hello ");
    expect(stored.note).toBe("keep");
    expect(stored.stationId).toBe(specId);
    expect(stored.createdBy).toBe("Ada Lovelace");
    expect(stored.inspections).toEqual([]);
    const rows = db.artifacts[itemId] ?? [];
    expect(
      rows.find((row) => row.stationId === specId && row.version === 1)?.status,
    ).toBe("superseded");
    expect(rows.find((row) => row.stationId === inputId)?.status).toBe(
      "current",
    );
    expect(db.items[0]?.status).toBe("awaiting_review");
  });
});
