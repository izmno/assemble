import type { QueryClient } from "@tanstack/react-query";
import { act, cleanup, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { db } from "@/mocks/db";
import { renderApp } from "./render-app";

const itemId = "11111111-1111-4111-8111-111111111111";
const otherId = "33333333-3333-4333-8333-333333333333";
const at = "2026-12-01T00:00:00.000Z";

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

  open() {
    this.readyState = FakeEventSource.OPEN;
    this.onopen?.(new Event("open"));
  }

  error() {
    this.readyState = FakeEventSource.CONNECTING;
    this.onerror?.(new Event("error"));
  }

  fail() {
    this.readyState = FakeEventSource.CLOSED;
    this.onerror?.(new Event("error"));
  }

  close() {
    this.readyState = FakeEventSource.CLOSED;
    this.closed = true;
  }
}

let installed: typeof EventSource;

beforeEach(() => {
  installed = globalThis.EventSource;
  FakeEventSource.reset();
  globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
});

afterEach(() => {
  cleanup();
  globalThis.EventSource = installed;
  vi.useRealTimers();
  vi.restoreAllMocks();
});

function itemData(id: string): string {
  return JSON.stringify({ itemId: id, stationId: null, at });
}

async function renderSignedIn(path = "/") {
  db.authenticated = true;
  const ui = renderApp(path);
  await screen.findByRole("navigation", { name: "Primary" });
  return ui;
}

function useTimers() {
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
}

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

function watch(queryClient: QueryClient) {
  return vi
    .spyOn(queryClient, "invalidateQueries")
    .mockResolvedValue(undefined);
}

function calls(spy: ReturnType<typeof watch>) {
  return spy.mock.calls.map((call) => {
    const filters = call[0] as { queryKey?: unknown; exact?: boolean };
    return { queryKey: filters.queryKey, exact: filters.exact };
  });
}

describe("live events", () => {
  it("opens one stream on /api/events and closes it on unmount", async () => {
    const signedOut = renderApp("/");
    await screen.findByRole("link", { name: "Sign in" });
    expect(FakeEventSource.instances).toHaveLength(0);
    signedOut.unmount();

    const signedIn = await renderSignedIn();
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.instances[0]?.url).toBe("/api/events");
    signedIn.unmount();
    expect(FakeEventSource.instances[0]?.closed).toBe(true);
    expect(FakeEventSource.instances).toHaveLength(1);
  });

  it("invalidates the item, the lists and the line, and not me", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    useTimers();
    FakeEventSource.current().emit("item.changed", itemData(itemId));
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["items", itemId], exact: false },
      { queryKey: ["items"], exact: true },
      { queryKey: ["items", "list"], exact: false },
      { queryKey: ["line"], exact: false },
    ]);
  });

  it("invalidates that item's conversations when a message is created", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    useTimers();
    FakeEventSource.current().emit("message.created", itemData(itemId));
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["items", itemId, "messages"], exact: false },
      { queryKey: ["items", itemId], exact: true },
    ]);
  });

  it("invalidates stations when a station changes", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    useTimers();
    FakeEventSource.current().emit(
      "station.changed",
      JSON.stringify({ stationId: otherId, at }),
    );
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["stations"], exact: false },
      { queryKey: ["agents"], exact: false },
      { queryKey: ["stations", otherId, "config"], exact: true },
    ]);
  });

  it("invalidates items, the line and stations on resync", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    useTimers();
    FakeEventSource.current().emit("resync", "{}");
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["items"], exact: false },
      { queryKey: ["line"], exact: false },
      { queryKey: ["stations"], exact: false },
      { queryKey: ["agents"], exact: false },
    ]);
  });

  it("runs each distinct invalidation once for a burst", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    const source = FakeEventSource.current();
    useTimers();
    source.emit("item.changed", itemData(itemId));
    source.emit("item.changed", itemData(itemId));
    source.emit("item.changed", itemData(otherId));
    source.emit("message.created", itemData(itemId));
    source.emit("message.created", itemData(itemId));
    source.emit("station.changed", JSON.stringify({ stationId: otherId, at }));
    source.emit("station.changed", JSON.stringify({ stationId: otherId, at }));
    await advance(249);
    expect(spy).not.toHaveBeenCalled();
    await advance(1);
    expect(calls(spy)).toEqual([
      { queryKey: ["items", itemId], exact: false },
      { queryKey: ["items"], exact: true },
      { queryKey: ["items", "list"], exact: false },
      { queryKey: ["line"], exact: false },
      { queryKey: ["items", otherId], exact: false },
      { queryKey: ["items", itemId, "messages"], exact: false },
      { queryKey: ["items", itemId], exact: true },
      { queryKey: ["stations"], exact: false },
      { queryKey: ["agents"], exact: false },
      { queryKey: ["stations", otherId, "config"], exact: true },
    ]);
  });

  it("ignores malformed data and unknown events", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    const source = FakeEventSource.current();
    useTimers();
    source.emit("item.changed", "not-json");
    source.emit("item.changed", JSON.stringify({ itemId: 4 }));
    source.emit("item.changed", "{}");
    source.emit("message.created", "[]");
    source.emit("station.changed", "not-json");
    source.emit("resync", "not-json");
    source.emit("board.changed", itemData(itemId));
    await advance(250);
    expect(spy).not.toHaveBeenCalled();
  });

  it("refreshes once after reconnect and shows Reconnecting...", async () => {
    const { queryClient } = await renderSignedIn();
    const spy = watch(queryClient);
    const source = FakeEventSource.current();
    useTimers();
    act(() => source.open());
    await advance(250);
    expect(spy).not.toHaveBeenCalled();

    act(() => source.error());
    expect(screen.queryByText("Reconnecting...")).not.toBeInTheDocument();
    await advance(9_999);
    expect(screen.queryByText("Reconnecting...")).not.toBeInTheDocument();
    await advance(1);
    expect(screen.getByText("Reconnecting...")).toBeInTheDocument();

    act(() => source.open());
    expect(screen.queryByText("Reconnecting...")).not.toBeInTheDocument();
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["items"], exact: false },
      { queryKey: ["line"], exact: false },
      { queryKey: ["stations"], exact: false },
      { queryKey: ["agents"], exact: false },
    ]);

    spy.mockClear();
    act(() => {
      source.error();
      source.open();
      source.emit("resync", "{}");
    });
    await advance(250);
    expect(calls(spy)).toEqual([
      { queryKey: ["items"], exact: false },
      { queryKey: ["line"], exact: false },
      { queryKey: ["stations"], exact: false },
      { queryKey: ["agents"], exact: false },
    ]);
  });

  it("does not reopen a closed stream", async () => {
    await renderSignedIn();
    const source = FakeEventSource.current();
    useTimers();
    act(() => source.fail());
    await advance(30_000);
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(source.closed).toBe(true);
    expect(screen.queryByText("Reconnecting...")).not.toBeInTheDocument();
  });

  it("shows a new board item after item.changed without reloading", async () => {
    await renderSignedIn("/board");
    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    db.items = [
      {
        id: itemId,
        title: "Hold the next batch",
        description: null,
        source: "https://example.com/batch",
        createdAt: at,
      },
    ];
    FakeEventSource.current().emit("item.changed", itemData(itemId));
    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Hold the next batch")).toBeInTheDocument();
  });
});
