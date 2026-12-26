import { screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { StationConfig } from "@/lib/api/types";
import { formatExactTime } from "@/lib/format";
import {
  db,
  type MockArtifact,
  type MockSendBack,
  resetMockDb,
} from "@/mocks/db";
import { holdReview } from "@/mocks/handlers";
import { server } from "@/mocks/node";
import { openItemMenu } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const created = "2026-12-01T00:00:00.000Z";
const morning = "2026-12-11T08:00:00.000Z";
const noon = "2026-12-11T12:00:00.000Z";
const back = "Send back...";
const dialogName = "Send back to an earlier station";
const why = "Why?";
async function reviewReady() {
  await screen.findByRole("button", { name: "Request changes" });
}
const note = "The artifacts at Spec and later become outdated.";
const csrf = { [CSRF_HEADER]: CSRF_VALUE, "content-type": "application/json" };
let unlock = () => {};

function hold() {
  let go = () => {};
  const gate = new Promise<void>((resolve) => {
    go = resolve;
  });
  unlock = go;
  return gate;
}

// biome-ignore format: the config record stays on one line
function rule(sendBack: StationConfig["sendBack"]): StationConfig {
  return { guidelines: "", builder: { instructions: "" }, inspector: { enabled: false, instructions: "", blocksApproval: false }, sendBack, revision: 1, updatedAt: created };
}

// biome-ignore format: the record stays on one line
function returned(from: string, target: string, at: string, id = itemId): MockSendBack {
  return { itemId: id, title: "Rate-limit login", status: "changes_requested", fromStationId: from, toStationId: target, at };
}

// biome-ignore format: the record stays on one line
function version(n: number, status: string, at: string, stationId = buildId): MockArtifact {
  return { version: n, stationId, type: "text", status, content: `v${n}`, note: null, createdBy: "Ada Lovelace", createdAt: at };
}

// biome-ignore format: the fixture is one record per line
function seed(stationId: string, sendBack: StationConfig["sendBack"] = "any_earlier") {
  db.authenticated = true;
  db.stations = [{ id: inputId, name: "Input", artifact: "Input", position: 1, createdAt: created }, { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt: created }, { id: buildId, name: "Build", artifact: "Build", position: 3, createdAt: created }];
  db.configs = { [stationId]: rule(sendBack) };
  db.items = [{ id: itemId, title: "Rate-limit login", description: null, source: null, createdAt: created, stationId, status: "awaiting_review", statusChangedAt: created }];
  db.artifacts = { [itemId]: [version(2, "current", created, stationId)] };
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

function post(body: unknown, id = itemId) {
  return fetch(`/api/items/${id}/review`, {
    method: "POST",
    headers: csrf,
    body: JSON.stringify(body),
  });
}

async function errorCode(body: unknown) {
  const payload = (await (await post(body)).json()) as {
    error: { code: string };
  };
  return payload.error.code;
}

async function openSend(user: UserEvent) {
  await openItemMenu(user);
  await user.click(await screen.findByRole("menuitem", { name: back }));
  return screen.findByRole("dialog", { name: dialogName });
}

async function sendBackVisible(user: UserEvent) {
  await openItemMenu(user);
  const item = screen.queryByRole("menuitem", { name: back });
  await user.keyboard("{Escape}");
  return item;
}

// biome-ignore format: tables and fixtures stay one case per line
describe("send back", () => {
  beforeEach(() => setViewportWidth(1280));
  afterEach(() => {
    unlock();
    unlock = () => {};
    server.events.removeAllListeners();
    holdReview(null);
    toast.dismiss();
  });

  it("shows Send back only when an earlier station is allowed", async () => {
    for (const row of [`${buildId}|any_earlier|yes`, `${buildId}|previous_only|yes`, `${buildId}|none|no`, `${inputId}|any_earlier|no`]) {
      const [stationId, sendBack, expectShown] = row.split("|");
      seed(stationId ?? "", (sendBack ?? "none") as StationConfig["sendBack"]);
      const view = renderApp(`/items/${itemId}`);
      const user = userEvent.setup();
      await reviewReady();
      if (expectShown === "yes") {
        expect(await sendBackVisible(user)).toBeEnabled();
      } else {
        await screen.findByRole("button", { name: /Approve/ });
        expect(await sendBackVisible(user)).not.toBeInTheDocument();
      }
      view.unmount();
      resetMockDb();
    }
    seed(buildId);
    let failed = 0;
    server.use(http.get("/api/stations/:stationId/config", () => {
      failed += 1;
      return HttpResponse.json({ error: { code: "internal", message: "nope" } }, { status: 500 });
    }));
    const broken = renderApp(`/items/${itemId}`);
    const brokenUser = userEvent.setup();
    await screen.findByRole("button", { name: "Approve and finish" });
    await waitFor(() => expect(failed).toBeGreaterThan(0));
    expect(await sendBackVisible(brokenUser)).not.toBeInTheDocument();
    broken.unmount();
    resetMockDb();
    server.resetHandlers();
    seed(buildId);
    db.messages = { [itemId]: [{ id: "55555555-5555-4555-8555-555555555555", stationId: buildId, kind: "question", role: "human", author: "Ada Lovelace", body: "Which limit?", replyTo: null, resolved: false, createdAt: created }] };
    renderApp(`/items/${itemId}`);
    const questionUser = userEvent.setup();
    expect(await screen.findByText("Answer 1 question to approve")).toBeInTheDocument();
    expect(await sendBackVisible(questionUser)).toBeEnabled();
    expect(screen.getByRole("button", { name: "Approve and finish" })).toBeDisabled();
  });

  it("lists earlier stations nearest first and names the target", async () => {
    const user = userEvent.setup();
    for (const [sendBack, names] of [["any_earlier", ["Spec", "Input"]], ["previous_only", ["Spec"]]] as const) {
      seed(buildId, sendBack);
      const view = renderApp(`/items/${itemId}`);
      const dialog = await openSend(user);
      const select = within(dialog).getByRole("combobox", { name: "Return to" });
      expect(within(select).getAllByRole("option").map((option) => option.textContent)).toEqual(names);
      expect(select).toHaveValue(specId);
      expect(within(dialog).getByText(note)).toBeInTheDocument();
      if (names.length > 1) {
        await user.selectOptions(select, inputId);
        expect(within(dialog).getByText("The artifacts at Input and later become outdated.")).toBeInTheDocument();
      }
      view.unmount();
      resetMockDb();
    }
  });

  it("sends the item back with a trimmed reason", async () => {
    seed(buildId);
    holdReview(hold());
    const seen = watchReview();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const dialog = await openSend(user);
    const field = within(dialog).getByLabelText(why);
    const submit = within(dialog).getByRole("button", { name: "Send back" });
    expect(submit).toBeDisabled();
    await user.type(field, "   ");
    expect(submit).toBeDisabled();
    await user.type(field, "return to spec  ");
    await user.click(submit);
    expect(screen.getByRole("button", { name: "Sending back..." })).toBeDisabled();
    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0]).toEqual({ header: CSRF_VALUE, body: { decision: "send_back", targetStationId: specId, comment: "return to spec" } });
    unlock();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(await screen.findByText("Sent back to Spec.")).toBeInTheDocument();
    const header = screen.getByRole("heading", { level: 1 }).closest("header");
    expect(header).toHaveTextContent("Spec");
    expect(header).toHaveTextContent("Changes requested");
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
  });

  it("clears a cancelled send-back dialog", async () => {
    seed(buildId);
    const seen = watchReview();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    let dialog = await openSend(user);
    await user.type(within(dialog).getByLabelText(why), "nope");
    await user.selectOptions(within(dialog).getByRole("combobox", { name: "Return to" }), inputId);
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    dialog = await openSend(user);
    expect(within(dialog).getByLabelText(why)).toHaveValue("");
    expect(within(dialog).getByRole("combobox", { name: "Return to" })).toHaveValue(specId);
    await user.type(within(dialog).getByLabelText(why), "still no");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    dialog = await openSend(user);
    expect(within(dialog).getByLabelText(why)).toHaveValue("");
    expect(seen).toHaveLength(0);
  });

  it("reports send-back errors and drops a review that has ended", async () => {
    const user = userEvent.setup();
    const rows = [
      "409|send_back_not_allowed|nope|This station does not allow sending back there.",
      "500|internal|internal error|internal error",
      "0|network||Could not record your decision. Check your connection and try again.",
    ];
    for (const row of rows) {
      const [status, code, message, text] = row.split("|");
      seed(buildId);
      let configs = 0;
      let stationReads = 0;
      server.events.on("request:start", ({ request }: { request: Request }) => {
        if (request.method !== "GET") return;
        const path = new URL(request.url).pathname;
        if (path === "/api/stations") stationReads += 1;
        else if (path.endsWith("/config")) configs += 1;
      });
      server.use(http.post("/api/items/:itemId/review", () => status === "0" ? HttpResponse.error() : HttpResponse.json({ error: { code, message } }, { status: Number(status) })));
      const view = renderApp(`/items/${itemId}`);
      const dialog = await openSend(user);
      const field = within(dialog).getByLabelText(why);
      await user.type(field, "Keep this");
      const seenConfig = configs;
      const seenStations = stationReads;
      await user.click(within(dialog).getByRole("button", { name: "Send back" }));
      expect(await within(dialog).findByRole("alert")).toHaveTextContent(text ?? "");
      expect(field).toHaveValue("Keep this");
      if (code === "send_back_not_allowed") {
        await waitFor(() => {
          expect(configs).toBeGreaterThan(seenConfig);
          expect(stationReads).toBeGreaterThan(seenStations);
        });
      }
      view.unmount();
      resetMockDb();
      server.resetHandlers();
      server.events.removeAllListeners();
    }
    seed(buildId);
    server.use(http.post("/api/items/:itemId/review", () => {
      const item = db.items[0];
      if (item) item.status = "in_progress";
      return HttpResponse.json({ error: { code: "not_reviewable", message: "not awaiting" } }, { status: 409 });
    }));
    renderApp(`/items/${itemId}`);
    const dialog = await openSend(user);
    await user.type(within(dialog).getByLabelText(why), "too late");
    await user.click(within(dialog).getByRole("button", { name: "Send back" }));
    expect(await screen.findByText("This item is no longer awaiting review.")).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Request changes" }),
      ).not.toBeInTheDocument(),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("names the send-back that made a version outdated", async () => {
    const user = userEvent.setup();
    seed(buildId);
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.status = "in_progress";
    db.artifacts = { [itemId]: [version(1, "superseded", morning), version(2, "outdated", morning), version(3, "current", "2026-12-12T12:00:00.000Z")] };
    db.sendBacks = [returned(buildId, specId, "2026-12-10T12:00:00.000Z"), returned(specId, inputId, noon), returned(inputId, specId, "2026-12-12T12:00:00.000Z")];
    const matched = renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { name: "Artifact v3 (current)" });
    await user.selectOptions(screen.getByRole("combobox", { name: "Version" }), "2");
    await waitFor(() => {
      expect(screen.getByRole("region", { name: "Artifact" })).toHaveTextContent(
        "sent back from Spec on 11 Dec",
      );
    });
    expect(screen.getByText("Outdated")).toBeInTheDocument();
    await user.selectOptions(screen.getByRole("combobox", { name: "Version" }), "1");
    expect(await screen.findByText("Superseded")).toBeInTheDocument();
    expect(screen.queryByText(/sent back from/)).not.toBeInTheDocument();
    matched.unmount();
    for (const fail of [false, true]) {
      resetMockDb();
      seed(buildId);
      const row = db.items[0];
      if (!row) throw new Error("missing item");
      row.status = "in_progress";
      db.artifacts = { [itemId]: [version(1, "outdated", morning)] };
      db.sendBacks = fail ? [returned(specId, inputId, noon)] : [];
      if (fail) {
        server.use(http.get("/api/items/:itemId/send-backs", () => HttpResponse.json({ error: { code: "internal", message: "nope" } }, { status: 500 })));
      }
      const view = renderApp(`/items/${itemId}`);
      expect(await screen.findByRole("heading", { name: "Artifact v1" })).toBeInTheDocument();
      expect(screen.getByText("Outdated")).toBeInTheDocument();
      expect(screen.queryByText(/sent back from/)).not.toBeInTheDocument();
      view.unmount();
      server.resetHandlers();
    }
  });

  it("toggles the outdated date to the exact time and back", async () => {
    const user = userEvent.setup();
    const at = new Date(2026, 11, 12, 15, 0, 0).toISOString();
    seed(buildId);
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.status = "in_progress";
    db.artifacts = { [itemId]: [version(1, "outdated", morning)] };
    db.sendBacks = [returned(specId, inputId, at)];
    renderApp(`/items/${itemId}`);
    await waitFor(() => {
      expect(screen.getByRole("region", { name: "Artifact" })).toHaveTextContent(
        "sent back from Spec on 12 Dec",
      );
    });
    const artifact = screen.getByRole("region", { name: "Artifact" });
    const time = artifact.querySelector("time");
    if (!(time instanceof HTMLElement)) throw new Error("missing date");
    expect(time).toHaveTextContent("12 Dec");
    expect(time.parentElement?.previousSibling?.textContent?.endsWith("on ")).toBe(
      true,
    );
    await user.click(time);
    expect(time.textContent).toBe(formatExactTime(at));
    await user.click(time);
    expect(time.textContent).toBe("12 Dec");
  });

  it("shows both send-back dates as time elements", async () => {
    const at = "2026-12-11T23:30:00Z";
    seed(buildId);
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.status = "in_progress";
    db.artifacts = { [itemId]: [version(1, "outdated", morning)] };
    db.sendBacks = [returned(specId, inputId, at)];
    renderApp(`/items/${itemId}`);
    await waitFor(() => {
      expect(screen.getByRole("region", { name: "Artifact" })).toHaveTextContent(
        /sent back from Spec on/,
      );
    });
    const nav = await screen.findByRole("navigation", { name: "Lineage" });
    const artifact = screen.getByRole("region", { name: "Artifact" });
    const exact = formatExactTime(at) ?? "";
    for (const time of [
      nav.querySelector("time"),
      artifact.querySelector("time"),
    ]) {
      if (!(time instanceof HTMLElement)) throw new Error("missing date");
      expect(time).toHaveAttribute("dateTime", "2026-12-11T23:30:00.000Z");
      const tip = document.getElementById(
        time.getAttribute("aria-describedby") ?? "",
      );
      expect(tip).toHaveAttribute("role", "tooltip");
      expect(tip).toHaveTextContent(exact);
    }
  });

  it("marks a board card sent back to its current station", async () => {
    const working = "66666666-6666-4666-8666-666666666666";
    const elsewhere = "77777777-7777-4777-8777-777777777777";
    db.authenticated = true;
    db.stations = [{ id: inputId, name: "Input", artifact: "Input", position: 1, createdAt: created }, { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt: created }];
    db.items = [
      { id: itemId, title: "Returned draft", description: null, source: null, createdAt: created, stationId: inputId, status: "changes_requested" },
      { id: working, title: "Still working", description: null, source: null, createdAt: created, stationId: inputId, status: "in_progress" },
      { id: elsewhere, title: "Wrong station", description: null, source: null, createdAt: created, stationId: specId, status: "changes_requested" },
    ];
    db.sendBacks = [returned(specId, specId, morning), returned(specId, inputId, noon), returned(specId, inputId, noon, elsewhere)];
    const view = renderApp("/board");
    const card = await screen.findByRole("link", { name: /Returned draft/ });
    expect(await within(card).findByText("Sent back to")).toHaveClass("sr-only");
    expect(card.querySelector("[aria-hidden='true']")).toHaveTextContent("↩");
    expect(card).toHaveTextContent("Input");
    for (const title of [/Still working/, /Wrong station/]) {
      expect(within(screen.getByRole("link", { name: title })).queryByText("Sent back to")).not.toBeInTheDocument();
    }
    view.unmount();
    resetMockDb();
    db.authenticated = true;
    db.stations = [{ id: inputId, name: "Input", artifact: "Input", position: 1, createdAt: created }];
    db.items = [{ id: itemId, title: "Broken card", description: null, source: null, createdAt: created, stationId: inputId, status: "changes_requested" }];
    server.use(http.get("/api/items/:itemId/send-backs", () => HttpResponse.json({ error: { code: "internal", message: "nope" } }, { status: 500 })));
    renderApp("/board");
    const broken = await screen.findByRole("link", { name: /Broken card/ });
    await screen.findByText("Changes requested", { selector: "span" });
    expect(within(broken).queryByText("Sent back to")).not.toBeInTheDocument();
  });

  it("rejects a send-back the station does not allow and lists the rest", async () => {
    expect((await fetch(`/api/items/${itemId}/send-backs`)).status).toBe(401);
    seed(buildId);
    expect((await fetch(`/api/items/99999999-9999-4999-8999-999999999999/send-backs`)).status).toBe(404);
    expect(await (await fetch(`/api/items/${itemId}/send-backs`)).json()).toEqual({ sendBacks: [] });
    for (const body of [
      { decision: "send_back", targetStationId: specId },
      { decision: "send_back", comment: "back" },
      { decision: "send_back", comment: "   ", targetStationId: specId },
    ]) {
      expect((await post(body)).status).toBe(400);
    }
    db.configs = { [buildId]: rule("none") };
    expect(await errorCode({ decision: "send_back", comment: "back", targetStationId: specId })).toBe("send_back_not_allowed");
    db.configs = { [buildId]: rule("any_earlier") };
    expect((await post({ decision: "send_back", comment: "back", targetStationId: buildId })).status).toBe(400);
    db.configs = { [buildId]: rule("previous_only") };
    expect(await errorCode({ decision: "send_back", comment: "back", targetStationId: inputId })).toBe("send_back_not_allowed");
    const stored = db.items[0];
    if (!stored) throw new Error("missing item");
    stored.status = "in_progress";
    expect(await errorCode({ decision: "send_back", comment: "back", targetStationId: specId })).toBe("not_reviewable");
    stored.status = "awaiting_review";
    db.configs = { [buildId]: rule("any_earlier") };
    db.artifacts = { [itemId]: [version(1, "current", created, inputId), version(1, "current", created, specId), version(2, "current", created, buildId)] };
    const response = await post({ decision: "send_back", comment: "too vague", targetStationId: inputId });
    expect(response.status).toBe(200);
    expect(await response.json()).toMatchObject({ stationId: inputId, status: "changes_requested" });
    expect(await (await fetch(`/api/items/${itemId}/send-backs`)).json()).toEqual({
      sendBacks: [{ fromStationId: buildId, targetStationId: inputId, at: expect.any(String) }],
    });
    expect((db.artifacts[itemId] ?? []).map((row) => `${row.stationId}:${row.status}`)).toEqual([
      `${inputId}:current`, `${specId}:outdated`, `${buildId}:outdated`,
    ]);
    expect(db.messages[itemId]?.some((row) => row.stationId === inputId && row.body === `Sent back from station ${buildId} after v2.\n\ntoo vague`)).toBe(true);
  });
});
