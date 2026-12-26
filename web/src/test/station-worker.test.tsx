import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Agent, Station, StationConfig } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const savedAt = "2026-12-11T20:00:00.000Z";
const conflictText =
  "This station was changed by someone else. Reload to see their version.";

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
const aborts: AbortController[] = [];

beforeEach(() => {
  installed = globalThis.EventSource;
  FakeEventSource.reset();
  globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
});

afterEach(() => {
  cleanup();
  globalThis.EventSource = installed;
  for (const controller of aborts) controller.abort();
  aborts.length = 0;
});

function agent(id: string, name: string, instructions: string): Agent {
  return {
    id,
    name,
    instructions,
    revision: 1,
    updatedAt: savedAt,
  };
}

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

function defaultConfig(overrides: Partial<StationConfig> = {}): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: 1,
    updatedAt: savedAt,
    ...overrides,
  };
}

function seed(options: {
  stations: Station[];
  agents?: Agent[];
  configs?: Record<string, StationConfig>;
}) {
  db.authenticated = true;
  db.stations = options.stations;
  db.agents = options.agents ?? [];
  db.configs = options.configs ?? {};
}

async function openStationPage(path = "/line/station-1") {
  const user = userEvent.setup();
  const app = renderApp(path);
  await screen.findByRole("heading", { level: 1 });
  await screen.findByRole("button", { name: "Change agent" });
  return { user, ...app };
}

function workerSection() {
  return screen.getByRole("region", { name: "1 Worker", hidden: true });
}

function instructions() {
  return within(workerSection()).getByLabelText("Instructions");
}

describe("station worker", () => {
  it("WB-WKR-01 shows No agent yet when the station has no worker", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: { "station-1": defaultConfig() },
    });
    await openStationPage();
    const worker = workerSection();
    expect(within(worker).getByText("No agent yet")).toBeInTheDocument();
    expect(within(worker).queryByText(/Also works at/)).not.toBeInTheDocument();
  });

  it("WB-WKR-01 shows the worker name when the agent works only here", async () => {
    const writer = agent("agent-writer", "Writer", "Draft the proposal");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    await openStationPage();
    const worker = workerSection();
    expect(within(worker).getByText("Writer")).toBeInTheDocument();
    expect(within(worker).queryByText(/Also works at/)).not.toBeInTheDocument();
    expect(instructions()).toHaveValue("Draft the proposal");
  });

  it("WB-WKR-01 shows the shared-station notice when the worker also works at Spec", async () => {
    const writer = agent("agent-writer", "Writer", "Shared text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
        station(2, "Spec", "spec", { id: writer.id, name: writer.name }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
        "station-2": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    await openStationPage();
    expect(
      within(workerSection()).getByText(
        "Also works at Spec. Changes to the instructions apply there too.",
      ),
    ).toBeInTheDocument();
  });

  it("WB-WKR-03 disables Change agent while the page has unsaved edits", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: { "station-1": defaultConfig() },
    });
    const { user } = await openStationPage();
    await user.type(instructions(), "Unsaved");
    expect(screen.getByRole("button", { name: "Change agent" })).toBeDisabled();
    expect(
      screen.getByText("Save or discard your changes first."),
    ).toBeInTheDocument();
  });

  it("WB-WKR-02 assigns another agent immediately and updates instructions", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    const reader = agent("agent-reader", "Reader", "Reader text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
        station(2, "Spec", "spec"),
      ],
      agents: [reader, writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const patches: unknown[] = [];
    const controller = new AbortController();
    aborts.push(controller);
    server.events.on(
      "request:start",
      ({ request }) => {
        if (
          request.method === "PATCH" &&
          new URL(request.url).pathname === "/api/stations/station-1"
        ) {
          void request
            .clone()
            .json()
            .then((body) => {
              patches.push(body);
            });
        }
      },
      { signal: controller.signal },
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    expect(
      await within(dialog).findByRole("radio", { name: /Writer/ }),
    ).toBeChecked();
    expect(within(dialog).getByText("works here")).toBeInTheDocument();
    expect(within(dialog).getByText("works at no station")).toBeInTheDocument();
    await user.click(within(dialog).getByRole("radio", { name: /Reader/ }));
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Change agent" })).toBeNull(),
    );
    expect(within(workerSection()).getByText("Reader")).toBeInTheDocument();
    await waitFor(() => expect(instructions()).toHaveValue("Reader text"));
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await waitFor(() => expect(patches).toEqual([{ workerId: reader.id }]));
    expect(db.agents.find((row) => row.id === writer.id)?.instructions).toBe(
      "Writer text",
    );
  });

  it("WB-WKR-02 clears the worker with No agent and leaves the old agent text", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const patches: unknown[] = [];
    const controller = new AbortController();
    aborts.push(controller);
    server.events.on(
      "request:start",
      ({ request }) => {
        if (
          request.method === "PATCH" &&
          new URL(request.url).pathname === "/api/stations/station-1"
        ) {
          void request
            .clone()
            .json()
            .then((body) => {
              patches.push(body);
            });
        }
      },
      { signal: controller.signal },
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await within(dialog).findByRole("radio", { name: "No agent" });
    await user.click(within(dialog).getByRole("radio", { name: "No agent" }));
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Change agent" })).toBeNull(),
    );
    expect(
      within(workerSection()).getByText("No agent yet"),
    ).toBeInTheDocument();
    await waitFor(() => expect(instructions()).toHaveValue(""));
    await waitFor(() => expect(patches).toEqual([{ workerId: null }]));
    expect(db.agents.find((row) => row.id === writer.id)?.instructions).toBe(
      "Writer text",
    );
  });

  it("WB-WKR-04 keeps the dialog open and the previous worker when PATCH fails", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    const reader = agent("agent-reader", "Reader", "Reader text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer, reader],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    server.use(
      http.patch("/api/stations/:stationId", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "station is unavailable" } },
          { status: 500 },
        ),
      ),
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: /Reader/ }),
    );
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "station is unavailable",
    );
    expect(dialog).toBeInTheDocument();
    expect(within(workerSection()).getByText("Writer")).toBeInTheDocument();
    expect(instructions()).toHaveValue("Writer text");
  });

  it("WB-WKR-05 refreshes worker and instructions after station.changed when clean", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    const reader = agent("agent-reader", "Reader", "Reader text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer, reader],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    await openStationPage();
    expect(instructions()).toHaveValue("Writer text");
    db.stations = [
      station(1, "Proposal", "proposal", { id: reader.id, name: reader.name }),
    ];
    db.configs = {
      "station-1": defaultConfig({
        builder: { instructions: reader.instructions },
        revision: 2,
      }),
    };
    act(() => {
      FakeEventSource.current().emit(
        "station.changed",
        JSON.stringify({ stationId: "station-1", at: savedAt }),
      );
    });
    await waitFor(() =>
      expect(within(workerSection()).getByText("Reader")).toBeInTheDocument(),
    );
    await waitFor(() => expect(instructions()).toHaveValue("Reader text"));
  });

  it("WB-WKR-05 keeps dirty edits after station.changed and Save shows the conflict", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const { user } = await openStationPage();
    await user.clear(instructions());
    await user.type(instructions(), "Local draft");
    db.agents = [{ ...writer, instructions: "Remote text", revision: 2 }];
    db.configs = {
      "station-1": defaultConfig({
        builder: { instructions: "Remote text" },
        revision: 2,
      }),
    };
    act(() => {
      FakeEventSource.current().emit(
        "station.changed",
        JSON.stringify({ stationId: "station-1", at: savedAt }),
      );
    });
    await waitFor(() => expect(instructions()).toHaveValue("Local draft"));
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(conflictText);
    expect(instructions()).toHaveValue("Local draft");
  });

  it("WB-WKR-06 shows the 100-agent limit when saving instructions without a worker", async () => {
    const agents = Array.from({ length: 100 }, (_, index) =>
      agent(`agent-${index}`, `Agent ${String(index).padStart(3, "0")}`, ""),
    );
    seed({
      stations: [station(1, "Proposal", "proposal")],
      agents,
      configs: { "station-1": defaultConfig({ revision: 0, updatedAt: null }) },
    });
    const { user } = await openStationPage();
    await user.type(instructions(), "Need a worker");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "No more agents can be added. Choose an existing one.",
    );
    expect(
      within(workerSection()).getByText("No agent yet"),
    ).toBeInTheDocument();
    expect(instructions()).toHaveValue("Need a worker");
  });

  it("WB-WKR-02 lists where each agent works and closes on Escape", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    const reader = agent("agent-reader", "Reader", "Reader text");
    const idle = agent("agent-idle", "Idle", "");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
        station(2, "Spec", "spec", { id: reader.id, name: reader.name }),
      ],
      agents: [idle, reader, writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await within(dialog).findByRole("radio", { name: /Writer/ });
    const radios = within(dialog).getAllByRole("radio");
    expect(radios.map((radio) => radio.closest("label")?.textContent)).toEqual([
      "Idleworks at no station",
      "Readerworks at Spec",
      "Writerworks here",
      "No agent",
      "New agent",
    ]);
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Change agent" })).toBeNull(),
    );
  });

  it("WB-WKR-07 still saves guidelines after the Agent block is shown", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: { "station-1": defaultConfig() },
    });
    const { user } = await openStationPage();
    await user.type(
      within(screen.getByRole("region", { name: "2 Output" })).getByLabelText(
        "Guidelines",
      ),
      "A proposal has a goal",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("WB-ADD-01 creates a named agent from the page instructions and assigns it", async () => {
    const writer = agent("agent-writer", "Writer", "Do X");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const posts: unknown[] = [];
    const patches: unknown[] = [];
    const controller = new AbortController();
    aborts.push(controller);
    server.events.on(
      "request:start",
      ({ request }) => {
        const path = new URL(request.url).pathname;
        if (request.method === "POST" && path === "/api/agents") {
          void request
            .clone()
            .json()
            .then((body) => {
              posts.push(body);
            });
        }
        if (request.method === "PATCH" && path === "/api/stations/station-1") {
          void request
            .clone()
            .json()
            .then((body) => {
              patches.push(body);
            });
        }
      },
      { signal: controller.signal },
    );
    const { user } = await openStationPage();
    expect(instructions()).toHaveValue("Do X");
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    const nameField = within(dialog).getByLabelText("Name");
    expect(nameField).toHaveFocus();
    expect(
      within(dialog).getByText("Starts with the instructions on this page."),
    ).toBeInTheDocument();
    await user.type(nameField, "Spec writer");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Change agent" })).toBeNull(),
    );
    await waitFor(() =>
      expect(posts).toEqual([{ name: "Spec writer", instructions: "Do X" }]),
    );
    const created = db.agents.find((row) => row.name === "Spec writer");
    expect(created?.instructions).toBe("Do X");
    await waitFor(() => expect(patches).toEqual([{ workerId: created?.id }]));
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Spec writer"),
      ).toBeInTheDocument(),
    );
    await waitFor(() => expect(instructions()).toHaveValue("Do X"));
    expect(db.agents.find((row) => row.id === writer.id)?.instructions).toBe(
      "Do X",
    );
  });

  it("WB-ADD-02 rejects an empty or 81-character name without sending a request", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: "Do X" },
        }),
      },
    });
    const posts: unknown[] = [];
    const controller = new AbortController();
    aborts.push(controller);
    server.events.on(
      "request:start",
      ({ request }) => {
        if (
          request.method === "POST" &&
          new URL(request.url).pathname === "/api/agents"
        ) {
          void request
            .clone()
            .json()
            .then((body) => {
              posts.push(body);
            });
        }
      },
      { signal: controller.signal },
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    const nameField = within(dialog).getByLabelText("Name");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    expect(nameField).toHaveAttribute("aria-invalid", "true");
    expect(nameField.getAttribute("aria-describedby")).toContain(
      within(dialog).getByRole("alert").id,
    );
    expect(dialog).toBeInTheDocument();
    await user.type(nameField, "   ");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    await user.clear(nameField);
    await user.type(nameField, "a".repeat(81));
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    expect(posts).toEqual([]);
    expect(db.agents).toEqual([]);
  });

  it("WB-ADD-02 keeps the dialog open when the agent name is already taken", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    await user.type(within(dialog).getByLabelText("Name"), "Writer");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "An agent with this name already exists.",
    );
    expect(dialog).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Name")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(within(workerSection()).getByText("Writer")).toBeInTheDocument();
    expect(db.agents).toHaveLength(1);
  });

  it("WB-ADD-03 disables New agent when 100 agents already exist", async () => {
    const agents = Array.from({ length: 100 }, (_, index) =>
      agent(`agent-${index}`, `Agent ${String(index).padStart(3, "0")}`, ""),
    );
    seed({
      stations: [station(1, "Proposal", "proposal")],
      agents,
      configs: { "station-1": defaultConfig() },
    });
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    const create = await within(dialog).findByRole("radio", {
      name: /New agent/,
    });
    expect(create).toBeDisabled();
    expect(
      within(dialog).getByText("No more agents can be added."),
    ).toBeInTheDocument();
    expect(within(dialog).queryByLabelText("Name")).not.toBeInTheDocument();
  });

  it("WB-ADD-04 keeps the new agent selected when assigning it fails", async () => {
    const writer = agent("agent-writer", "Writer", "Writer text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    let posts = 0;
    let patches = 0;
    const controller = new AbortController();
    aborts.push(controller);
    server.events.on(
      "request:start",
      ({ request }) => {
        const path = new URL(request.url).pathname;
        if (request.method === "POST" && path === "/api/agents") posts += 1;
        if (request.method === "PATCH" && path === "/api/stations/station-1") {
          patches += 1;
        }
      },
      { signal: controller.signal },
    );
    server.use(
      http.patch("/api/stations/:stationId", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "station is unavailable" } },
          { status: 500 },
        ),
      ),
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    await user.type(within(dialog).getByLabelText("Name"), "Spec writer");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "The agent was added, but the station could not be updated.",
    );
    expect(dialog).toBeInTheDocument();
    const created = db.agents.find((row) => row.name === "Spec writer");
    expect(created).toBeDefined();
    const createdChoice = await within(dialog).findByRole("radio", {
      name: /Spec writer/,
    });
    expect(createdChoice).toBeChecked();
    expect(within(workerSection()).getByText("Writer")).toBeInTheDocument();
    await waitFor(() => expect(posts).toBe(1));
    await waitFor(() => expect(patches).toBe(1));
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    await waitFor(() => expect(patches).toBe(2));
    expect(posts).toBe(1);
    expect(dialog).toBeInTheDocument();
    expect(createdChoice).toBeChecked();
  });

  it("WB-ADD-01 keeps a shared agent's instructions when a new agent is assigned", async () => {
    const writer = agent("agent-writer", "Writer", "Shared text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
        station(2, "Spec", "spec", { id: writer.id, name: writer.name }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
        "station-2": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const { user } = await openStationPage();
    expect(instructions()).toHaveValue("Shared text");
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    await user.type(within(dialog).getByLabelText("Name"), "Spec writer");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Change agent" })).toBeNull(),
    );
    const created = db.agents.find((row) => row.name === "Spec writer");
    expect(created?.instructions).toBe("Shared text");
    expect(db.agents.find((row) => row.id === writer.id)?.instructions).toBe(
      "Shared text",
    );
    expect(db.stations.find((row) => row.id === "station-1")?.worker).toEqual({
      id: created?.id,
      name: "Spec writer",
    });
    expect(db.stations.find((row) => row.id === "station-2")?.worker).toEqual({
      id: writer.id,
      name: writer.name,
    });
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Spec writer"),
      ).toBeInTheDocument(),
    );
    await waitFor(() => expect(instructions()).toHaveValue("Shared text"));
    expect(
      within(workerSection()).queryByText(/Also works at/),
    ).not.toBeInTheDocument();
  });

  it("WB-ADD-02 shows a concurrent agent-cap error and keeps the dialog open", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: "Do X" },
        }),
      },
    });
    server.use(
      http.post("/api/agents", () =>
        HttpResponse.json(
          { error: { code: "invalid_request", message: "invalid request" } },
          { status: 400 },
        ),
      ),
    );
    const { user } = await openStationPage();
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    await user.click(
      await within(dialog).findByRole("radio", { name: "New agent" }),
    );
    await user.type(within(dialog).getByLabelText("Name"), "Spec writer");
    await user.click(within(dialog).getByRole("button", { name: "Use agent" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "invalid request",
    );
    expect(dialog).toBeInTheDocument();
    expect(db.agents).toEqual([]);
  });
});
