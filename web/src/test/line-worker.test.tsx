import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-11T21:00:00.000Z";
const longName = "W".repeat(80);

class FakeEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];

  readonly url: string;
  readyState = FakeEventSource.CONNECTING;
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
    const source = FakeEventSource.instances[0];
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
  }
}

let installed: typeof EventSource;

beforeEach(() => {
  installed = globalThis.EventSource;
  FakeEventSource.reset();
  globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
  setViewportWidth(1280);
});

afterEach(() => {
  cleanup();
  globalThis.EventSource = installed;
});

function station(
  position: number,
  name: string,
  artifact: string,
  worker: Station["worker"] = null,
): Station {
  return {
    id: `station-${position}`,
    name,
    artifact,
    position,
    createdAt,
    wipLimit: null,
    worker,
  };
}

function column(card: HTMLElement, label: string) {
  return within(card).getByRole("heading", { name: label })
    .parentElement as HTMLElement;
}

function workerName(card: HTMLElement) {
  const worker = column(card, "WORKER");
  const heading = within(worker).getByRole("heading", { name: "WORKER" });
  const name = heading.nextElementSibling;
  if (!(name instanceof HTMLElement)) {
    throw new Error("expected the worker name under WORKER");
  }
  return name;
}

function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

describe("line worker name", () => {
  it("WB-LIN-01 shows each station worker name above counts as plain text", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Proposal writer",
      }),
      station(2, "Spec", "Spec document"),
    ];
    renderApp("/line");

    const proposal = await screen.findByRole("article", { name: "Proposal" });
    const spec = screen.getByRole("article", { name: "Spec" });
    const proposalName = workerName(proposal);
    const specName = workerName(spec);

    expect(proposalName).toHaveTextContent("Proposal writer");
    expect(proposalName.tagName).toBe("P");
    expect(proposalName.closest("a")).toBeNull();
    expect(
      within(column(proposal, "WORKER")).queryByRole("link", {
        name: "Proposal writer",
      }),
    ).not.toBeInTheDocument();
    expect(specName).toHaveTextContent("No agent yet");
    expect(specName).toHaveClass("text-muted-foreground");
    expect(specName.closest("a")).toBeNull();

    const building = await within(column(proposal, "WORKER")).findByRole(
      "link",
      { name: "0 building at Proposal" },
    );
    expect(
      proposalName.compareDocumentPosition(building) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("WB-LIN-01 treats an omitted worker as No agent yet", async () => {
    db.authenticated = true;
    db.stations = [
      {
        id: "station-1",
        name: "Proposal",
        artifact: "Change proposal",
        position: 1,
        createdAt,
      },
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(workerName(card)).toHaveTextContent("No agent yet");
    expect(workerName(card)).toHaveClass("text-muted-foreground");
  });

  it("WB-LIN-02 shows the worker name while line counts are loading", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Proposal writer",
      }),
    ];
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json({
          inbox: { waiting: 0 },
          stations: [],
          sendBacks: [],
        });
      }),
    );
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(workerName(card)).toHaveTextContent("Proposal writer");
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    release();
    expect(
      await screen.findByRole("link", { name: "0 building at Proposal" }),
    ).toBeInTheDocument();
    expect(workerName(card)).toHaveTextContent("Proposal writer");
  });

  it("WB-LIN-02 shows the worker name when line counts fail", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Proposal writer",
      }),
      station(2, "Spec", "Spec document"),
    ];
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    renderApp("/line");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    const proposal = screen.getByRole("article", { name: "Proposal" });
    const spec = screen.getByRole("article", { name: "Spec" });
    expect(workerName(proposal)).toHaveTextContent("Proposal writer");
    expect(workerName(spec)).toHaveTextContent("No agent yet");
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
  });

  it("WB-LIN-03 updates the worker name after station.changed without reload", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Proposal writer",
      }),
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(workerName(card)).toHaveTextContent("Proposal writer");

    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Lead writer",
      }),
    ];
    act(() => {
      FakeEventSource.current().emit(
        "station.changed",
        JSON.stringify({ stationId: "station-1", at: createdAt }),
      );
    });
    await waitFor(() =>
      expect(workerName(card)).toHaveTextContent("Lead writer"),
    );
    expect(screen.queryByText("Proposal writer")).not.toBeInTheDocument();
  });

  it("WB-LIN-04 wraps an 80-character worker name and stays stacked on a narrow screen", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-long",
        name: longName,
      }),
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const name = workerName(card);
    const worker = column(card, "WORKER");
    expect(name).toHaveTextContent(longName);
    expect(name).toHaveClass("break-words");
    expect(name).toHaveClass("min-w-0");
    expect(worker).toHaveClass("min-w-0");

    const body = within(card).getByRole("heading", { name: "TAKES" })
      .parentElement?.parentElement;
    expect(body?.className).toContain("md:grid-cols-4");

    setViewportWidth(375);
    expect(body?.className).toContain("grid-cols-1");
    expect(workerName(card)).toHaveTextContent(longName);
  });

  it("WB-LIN-05 leaves takes, makes, review, counts, people, inbox, and buttons unchanged", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal", {
        id: "agent-writer",
        name: "Proposal writer",
      }),
      station(2, "Spec", "Spec document"),
    ];
    renderApp("/line");

    const inbox = await screen.findByRole("region", { name: "Inbox" });
    const proposal = await screen.findByRole("article", { name: "Proposal" });
    const spec = screen.getByRole("article", { name: "Spec" });

    expect(column(proposal, "TAKES")).toHaveTextContent("Inbox item");
    expect(column(spec, "TAKES")).toHaveTextContent("Change proposal");
    expect(column(proposal, "MAKES")).toHaveTextContent("Change proposal");
    expect(column(spec, "MAKES")).toHaveTextContent("Spec document");
    expect(
      await within(column(proposal, "WORKER")).findByRole("link", {
        name: "0 building at Proposal",
      }),
    ).toBeInTheDocument();
    expect(
      await within(column(proposal, "REVIEWED BY")).findByRole("link", {
        name: "0 to review at Proposal",
      }),
    ).toBeInTheDocument();
    expect(within(inbox).getByRole("heading", { name: "Inbox" })).toBeVisible();
    expect(
      within(inbox).getByRole("link", { name: "Open Inbox" }),
    ).toBeInTheDocument();
    expect(
      within(proposal).getByRole("button", { name: "Configure" }),
    ).toBeInTheDocument();
    expect(
      within(proposal).getByRole("button", { name: "Actions for Proposal" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /^Add station$/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 2" }),
    ).toBeInTheDocument();
    expect(workerName(proposal)).toHaveTextContent("Proposal writer");
    expect(workerName(spec)).toHaveTextContent("No agent yet");
  });
});
