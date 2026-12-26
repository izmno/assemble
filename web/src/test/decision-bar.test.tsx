import { screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import { db, resetMockDb } from "@/mocks/db";
import { holdReview } from "@/mocks/handlers";
import { server } from "@/mocks/node";
import { itemBoardLink } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const moveTo = "Approve and move to Spec";
const changes = "Request changes";
const noteLabel = "What should the builder change?";
const hint = "Answer 1 question to approve";
const csrf = {
  [CSRF_HEADER]: CSRF_VALUE,
  "content-type": "application/json",
};
let unlock = () => {};

function hold() {
  let go = () => {};
  const gate = new Promise<void>((resolve) => {
    go = resolve;
  });
  unlock = go;
  return gate;
}

// biome-ignore format: the fixture is one record per line
function seed(extra: { stationId?: string | null; status?: string } = {}) {
  const stationId = extra.stationId === undefined ? inputId : extra.stationId;
  db.authenticated = true;
  db.stations = [{ id: inputId, name: "Input", artifact: "Input", position: 1, createdAt: created }, { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt: created }];
  db.items = [{ id: itemId, title: "Rate-limit login", description: null, source: null, createdAt: created, stationId, status: extra.status ?? "awaiting_review", statusChangedAt: created }];
  db.artifacts = stationId
    ? { [itemId]: [{ version: 2, stationId, type: "text", status: "current", content: "Draft", note: null, createdBy: "Ada Lovelace", createdAt: created }] }
    : {};
}

// biome-ignore format: the fixture is one record per line
function ask(resolved: boolean) {
  db.messages = { [itemId]: [{ id: "44444444-4444-4444-8444-444444444444", stationId: inputId, kind: "question", role: "human", author: "Ada Lovelace", body: "Which limit?", replyTo: null, resolved, createdAt: created }] };
}

function watchReview() {
  const calls: { header: string | null; body: unknown }[] = [];
  server.events.on("request:start", ({ request }: { request: Request }) => {
    if (request.method !== "POST" || !request.url.endsWith("/review")) return;
    void request
      .clone()
      .json()
      .then((body) => {
        calls.push({ header: request.headers.get(CSRF_HEADER), body });
      });
  });
  return calls;
}
function noBar() {
  expect(
    screen.queryByRole("button", { name: "Request changes" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: /^Approve/ }),
  ).not.toBeInTheDocument();
}

function reviewError(status: number, code: string, message: string) {
  server.use(
    http.post("/api/items/:itemId/review", () =>
      status === 0
        ? HttpResponse.error()
        : HttpResponse.json({ error: { code, message } }, { status }),
    ),
  );
}

async function clickButton(user: UserEvent, name: string) {
  await user.click(await screen.findByRole("button", { name }));
}

describe("decision bar", () => {
  beforeEach(() => setViewportWidth(1280));
  afterEach(() => {
    unlock();
    unlock = () => {};
    server.events.removeAllListeners();
    holdReview(null);
    toast.dismiss();
  });

  it("hides the bar except while an item is awaiting review", async () => {
    for (const row of [
      { status: "in_progress" },
      { status: "changes_requested" },
      { status: "done" },
      { status: "in_progress", stationId: null },
    ] as const) {
      seed(row);
      const view = renderApp(`/items/${itemId}`);
      if (row.stationId === null) {
        await screen.findByText("No artifact yet. This item is in the Inbox.");
      } else {
        await screen.findByRole("heading", { name: "Artifact v2 (current)" });
      }
      noBar();
      view.unmount();
      resetMockDb();
    }
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const place = await screen.findByRole("button", { name: changes });
    expect(place.textContent ?? "").not.toMatch(/agent|human|oauth|api key/i);
    await user.click(place);
    const dialog = await screen.findByRole("dialog", { name: changes });
    expect(dialog.textContent ?? "").not.toMatch(/agent|human|oauth|api key/i);
  });

  it("names approve from the next station", async () => {
    const user = userEvent.setup();
    seed();
    const middle = renderApp(`/items/${itemId}`);
    expect(await screen.findByRole("button", { name: moveTo })).toBeEnabled();
    middle.unmount();
    resetMockDb();
    seed({ stationId: specId });
    const last = renderApp(`/items/${itemId}`);
    await clickButton(user, "Approve and finish");
    await waitFor(() => noBar());
    expect(screen.getByText("Done")).toBeInTheDocument();
    expect(await screen.findByText("Approved. Item done.")).toBeInTheDocument();
    last.unmount();
    resetMockDb();
    seed();
    server.use(
      http.get("/api/stations", () => new HttpResponse(null, { status: 500 })),
    );
    renderApp(`/items/${itemId}`);
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
    });
  });

  it("blocks approve while a question is open or messages are loading", async () => {
    const gate = hold();
    server.use(
      http.get("/api/items/:itemId/messages", async () => {
        await gate;
        return HttpResponse.json({ messages: [] });
      }),
    );
    seed();
    const loading = renderApp(`/items/${itemId}`);
    const approve = await screen.findByRole("button", { name: moveTo });
    expect(approve).toBeDisabled();
    expect(screen.queryByText(hint)).not.toBeInTheDocument();
    unlock();
    await waitFor(() => expect(approve).toBeEnabled());
    loading.unmount();
    server.resetHandlers();
    resetMockDb();
    seed();
    ask(false);
    renderApp(`/items/${itemId}`);
    const blocked = await screen.findByRole("button", { name: moveTo });
    const reason = screen.getByText(hint);
    expect(blocked).toBeDisabled();
    expect(blocked).toHaveAttribute("aria-describedby", reason.id);
    expect(screen.getByRole("button", { name: changes })).toBeEnabled();
  });

  it("approves and moves the item to the next station", async () => {
    seed();
    holdReview(hold());
    const seen = watchReview();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await clickButton(user, moveTo);
    expect(screen.getByRole("button", { name: "Approving…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: changes })).toBeDisabled();
    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0]).toEqual({
      header: CSRF_VALUE,
      body: { decision: "approve" },
    });
    unlock();
    await waitFor(() => noBar());
    const header = screen
      .getByRole("heading", { level: 1, name: "Rate-limit login" })
      .closest("header");
    if (!(header instanceof HTMLElement)) throw new Error("missing header");
    expect(
      within(header).getByText("Spec", { exact: true }),
    ).toBeInTheDocument();
    expect(screen.getByText("In progress")).toBeInTheDocument();
    expect(
      await screen.findByText("Approved. Moved to Spec."),
    ).toBeInTheDocument();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Station" }),
      inputId,
    );
    expect(await screen.findByText("Approved v2.")).toBeInTheDocument();
    await user.click(itemBoardLink());
    const card = await screen.findByRole("link", { name: /Rate-limit login/ });
    expect(within(card).getByText("In progress")).toBeInTheDocument();
  });

  it("requests changes with the trimmed comment", async () => {
    seed();
    const seen = watchReview();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await clickButton(user, changes);
    const dialog = await screen.findByRole("dialog", { name: changes });
    const field = within(dialog).getByLabelText(noteLabel);
    const submit = within(dialog).getByRole("button", { name: changes });
    expect(submit).toBeDisabled();
    await user.type(field, "   ");
    expect(submit).toBeDisabled();
    await user.type(field, "narrow the limit  ");
    await user.click(submit);
    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0]?.body).toEqual({
      decision: "request_changes",
      comment: "narrow the limit",
    });
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    noBar();
    expect(screen.getByText("Changes requested")).toBeInTheDocument();
    expect(await screen.findByText("Changes requested.")).toBeInTheDocument();
    expect(
      await screen.findByText("Requested changes on v2."),
    ).toBeInTheDocument();
  });

  it("clears a cancelled request-changes dialog", async () => {
    seed();
    const seen = watchReview();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await clickButton(user, changes);
    const dialog = await screen.findByRole("dialog", { name: changes });
    await user.type(within(dialog).getByLabelText(noteLabel), "nope");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await clickButton(user, changes);
    expect(await screen.findByLabelText(noteLabel)).toHaveValue("");
    await user.type(screen.getByLabelText(noteLabel), "still no");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await clickButton(user, changes);
    expect(await screen.findByLabelText(noteLabel)).toHaveValue("");
    expect(seen).toHaveLength(0);
  });

  it("shows decision errors", async () => {
    const user = userEvent.setup();
    const rows = [
      "409|open_questions|answer the open question first|Answer the open question first.",
      "409|inspection_blocking|Major finding on the draft.|Major finding on the draft.",
      "409|inspection_blocking||A blocking inspector finding stops approval. Request changes instead.",
      "500|internal|internal error|internal error",
      "0|network||Could not record your decision. Check your connection and try again.",
    ];
    for (const row of rows) {
      const [status, code, message, text] = row.split("|");
      seed();
      reviewError(Number(status), code ?? "", message ?? "");
      const view = renderApp(`/items/${itemId}`);
      await clickButton(user, moveTo);
      expect(await screen.findByRole("alert")).toHaveTextContent(text ?? "");
      expect(screen.getByRole("button", { name: changes })).toBeInTheDocument();
      view.unmount();
      resetMockDb();
      server.resetHandlers();
    }
    seed();
    reviewError(400, "invalid_request", "comment is too long");
    const rejected = renderApp(`/items/${itemId}`);
    await clickButton(user, changes);
    const dialog = await screen.findByRole("dialog", { name: changes });
    const field = within(dialog).getByLabelText(noteLabel);
    await user.type(field, "Keep this");
    await user.click(within(dialog).getByRole("button", { name: changes }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "comment is too long",
    );
    expect(field).toHaveValue("Keep this");
    rejected.unmount();
    resetMockDb();
    server.resetHandlers();
    seed();
    server.use(
      http.post("/api/items/:itemId/review", () => {
        const item = db.items[0];
        if (item) item.status = "in_progress";
        return HttpResponse.json(
          { error: { code: "not_reviewable", message: "not awaiting" } },
          { status: 409 },
        );
      }),
    );
    renderApp(`/items/${itemId}`);
    await clickButton(user, moveTo);
    expect(
      await screen.findByText("This item is no longer awaiting review."),
    ).toBeInTheDocument();
    await waitFor(() => noBar());
  });

  it("rejects review calls the way the gateway does", async () => {
    const post = (body: unknown, id = itemId, headers: HeadersInit = csrf) =>
      fetch(`/api/items/${id}/review`, {
        method: "POST",
        headers,
        body: typeof body === "string" ? body : JSON.stringify(body),
      });
    const detail = async (body: unknown, id = itemId) =>
      (
        (await (await post(body, id)).json()) as {
          error: { code: string; message: string };
        }
      ).error;
    expect((await post({ decision: "approve" })).status).toBe(401);
    db.authenticated = true;
    expect(
      (
        await post({ decision: "approve" }, itemId, {
          "content-type": "application/json",
        })
      ).status,
    ).toBe(403);
    seed();
    expect((await post("{")).status).toBe(400);
    expect((await post({ decision: "nope" })).status).toBe(400);
    expect(
      (await detail({ decision: "send_back", comment: "back" })).message,
    ).toBe("targetStationId is required for send_back");
    const missing = "99999999-9999-4999-8999-999999999999";
    expect((await post({ decision: "approve" }, missing)).status).toBe(404);
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.status = "in_progress";
    expect((await detail({ decision: "approve" })).code).toBe("not_reviewable");
    item.status = "awaiting_review";
    ask(false);
    expect((await detail({ decision: "approve" })).code).toBe("open_questions");
  });
});
