import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { ItemDecision } from "@/lib/api/types";
import { db, type MockDecision } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const proposalId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-14T10:00:00.000Z";

function minutesAfter(minutes: number) {
  return new Date(Date.parse(created) + minutes * 60_000).toISOString();
}

// biome-ignore format: the fixture is one record per line
function seed() {
  setViewportWidth(1280);
  db.authenticated = true;
  db.stations = [{ id: proposalId, name: "Change proposal", artifact: "Change proposal", position: 1, createdAt: created }, { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt: created }];
  db.items = [{ id: itemId, title: "Rate-limit login", description: null, source: null, createdAt: created, stationId: specId, status: "in_progress", statusChangedAt: created }];
  db.artifacts = { [itemId]: [{ version: 1, stationId: proposalId, type: "text", status: "current", content: "Draft", note: null, createdBy: "Grace Hopper", createdAt: minutesAfter(10) }] };
}

function decision(minutes: number, extra: Partial<ItemDecision> = {}) {
  return {
    itemId,
    decision: "approve",
    stationId: proposalId,
    targetStationId: null,
    artifactVersion: 1,
    comment: null,
    decidedBy: "Ada Lovelace",
    at: minutesAfter(minutes),
    ...extra,
  } satisfies MockDecision;
}

async function historyList() {
  await screen.findByRole("heading", { level: 1 });
  await openDetailsTab();
  const section = await screen.findByRole("region", { name: "History" });
  const list = await within(section).findByRole("list", { name: "History" });
  return { section, list };
}

async function entries() {
  const { list } = await historyList();
  return within(list)
    .getAllByRole("listitem")
    .map((row) => row.textContent ?? "");
}

class FakeEventSource {
  static current: FakeEventSource | null = null;
  readonly url: string;
  readyState = 1;
  onopen: ((event: Event) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  private listeners = new Map<string, (event: Event) => void>();

  constructor(url: string | URL) {
    this.url = String(url);
    FakeEventSource.current = this;
  }

  addEventListener(type: string, listener: (event: Event) => void) {
    this.listeners.set(type, listener);
  }

  removeEventListener() {}

  emit(type: string, data: string) {
    this.listeners.get(type)?.(new MessageEvent(type, { data }));
  }

  close() {
    this.readyState = 2;
  }
}

describe("item history", () => {
  let installed: typeof EventSource;
  beforeEach(() => {
    installed = globalThis.EventSource;
  });
  afterEach(() => {
    globalThis.EventSource = installed;
    FakeEventSource.current = null;
  });

  it("lists the creation, a version and an approval, newest first", async () => {
    seed();
    db.decisions = [decision(20, { comment: "Looks right." })];
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(3), {
      timeout: 5000,
    });
    const rows = await entries();
    expect(rows[0]).toContain(
      'Ada Lovelace approved v1 at Change proposal: "Looks right."',
    );
    expect(rows[1]).toContain("Grace Hopper submitted v1 at Change proposal");
    expect(rows[2]).toContain("Ada Lovelace created the item");
    const { list } = await historyList();
    const times = list.querySelectorAll("time");
    expect(times[0]?.getAttribute("dateTime")).toBe(minutesAfter(20));
    expect(times[0]?.textContent).toMatch(/^\d{1,2} Dec \d{2}:\d{2}$/);
  });

  it("shows no reason for a decision without a comment", async () => {
    seed();
    db.decisions = [
      decision(30),
      decision(20, {
        decision: "request_changes",
        comment: "Split the web part out.",
      }),
      decision(40, {
        decision: "send_back",
        stationId: specId,
        targetStationId: proposalId,
        comment: "Scope changed.",
      }),
    ];
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(5), {
      timeout: 5000,
    });
    const rows = await entries();
    expect(rows[0]).toContain(
      'Ada Lovelace sent back v1 from Spec to Change proposal: "Scope changed."',
    );
    expect(rows[1]).toContain("Ada Lovelace approved v1 at Change proposal");
    expect(rows[1]).not.toContain('"');
    expect(rows[2]).toContain(
      'Ada Lovelace requested changes on v1 at Change proposal: "Split the web part out."',
    );
  });

  it("names an unknown decider and a removed station plainly", async () => {
    seed();
    db.decisions = [decision(20, { decidedBy: "", stationId: "gone" })];
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(3), {
      timeout: 5000,
    });
    expect((await entries())[0]).toContain(
      "Someone approved v1 at an unknown station",
    );
  });

  it("shows 20 entries and Show more, then all 25", async () => {
    seed();
    db.decisions = Array.from({ length: 23 }, (_, index) =>
      decision(20 + index),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(20), {
      timeout: 5000,
    });
    const { section } = await historyList();
    await user.click(
      within(section).getByRole("button", { name: "Show more" }),
    );

    await waitFor(async () => expect(await entries()).toHaveLength(25), {
      timeout: 5000,
    });
    expect((await entries())[24]).toContain("created the item");
    expect(
      within(section).queryByRole("button", { name: "Show more" }),
    ).not.toBeInTheDocument();
  });

  it("reads the next page of decisions before showing older entries", async () => {
    seed();
    const cursors: (string | null)[] = [];
    server.use(
      http.get("/api/items/:itemId/decisions", ({ request }) => {
        const cursor = new URL(request.url).searchParams.get("cursor");
        cursors.push(cursor);
        const { itemId: _, ...row } = decision(0);
        if (cursor === "page-2") {
          return HttpResponse.json({
            decisions: [{ ...row, at: minutesAfter(5), artifactVersion: 9 }],
            nextCursor: null,
          });
        }
        return HttpResponse.json({
          decisions: Array.from({ length: 20 }, (_, index) => ({
            ...row,
            at: minutesAfter(100 - index),
          })),
          nextCursor: "page-2",
        });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(20), {
      timeout: 5000,
    });
    expect(cursors).toEqual([null]);
    expect((await entries()).join("\n")).not.toContain("submitted v1");
    const { section } = await historyList();
    await user.click(
      within(section).getByRole("button", { name: "Show more" }),
    );

    await waitFor(async () => expect(await entries()).toHaveLength(23), {
      timeout: 5000,
    });
    expect(cursors).toEqual([null, "page-2"]);
    const rows = await entries();
    expect(rows[20]).toContain("submitted v1");
    expect(rows[21]).toContain("approved v9");
    expect(rows[22]).toContain("created the item");
  });

  it("shows a new decision without a reload", async () => {
    globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
    seed();
    renderApp(`/items/${itemId}`);

    await waitFor(async () => expect(await entries()).toHaveLength(2), {
      timeout: 5000,
    });
    db.decisions = [decision(20, { decidedBy: "Grace Hopper" })];
    act(() => {
      FakeEventSource.current?.emit(
        "item.changed",
        JSON.stringify({ itemId, at: minutesAfter(20) }),
      );
    });

    await waitFor(async () => expect(await entries()).toHaveLength(3), {
      timeout: 5000,
    });
    expect((await entries())[0]).toContain(
      "Grace Hopper approved v1 at Change proposal",
    );
  });

  it("offers Retry when the history cannot be read", async () => {
    seed();
    let fail = true;
    server.use(
      http.get("/api/items/:itemId/decisions", () => {
        if (!fail)
          return HttpResponse.json({ decisions: [], nextCursor: null });
        return HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();
    const section = await screen.findByRole("region", { name: "History" });
    expect(
      await within(section).findByText("Could not load the history."),
    ).toBeInTheDocument();
    fail = false;
    await user.click(
      within(section).getByRole("button", { name: "Retry history" }),
    );
    await waitFor(async () => expect(await entries()).toHaveLength(2), {
      timeout: 5000,
    });
  });
});
