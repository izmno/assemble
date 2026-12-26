import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Agent, Station, StationConfig } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const savedAt = "2026-12-11T20:00:00.000Z";

function agent(
  id: string,
  name: string,
  instructions: string,
  revision = 1,
): Agent {
  return {
    id,
    name,
    instructions,
    revision,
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
  return screen.getByRole("region", { name: "1 Worker" });
}

function instructions() {
  return within(workerSection()).getByLabelText("Instructions");
}

function collectAgentPatches() {
  const patches: { path: string; body: unknown }[] = [];
  const controller = new AbortController();
  server.events.on(
    "request:start",
    ({ request }) => {
      const path = new URL(request.url).pathname;
      if (request.method === "PATCH" && path.startsWith("/api/agents/")) {
        void request
          .clone()
          .json()
          .then((body) => {
            patches.push({ path, body });
          });
      }
    },
    { signal: controller.signal },
  );
  return {
    patches,
    stop() {
      controller.abort();
    },
  };
}

describe("station worker rename", () => {
  it("WB-RNM-01 hides Rename when the station has no worker", async () => {
    seed({
      stations: [station(1, "Proposal", "proposal")],
      configs: { "station-1": defaultConfig() },
    });
    await openStationPage();
    expect(
      within(workerSection()).queryByRole("button", { name: "Rename" }),
    ).not.toBeInTheDocument();
    expect(
      within(workerSection()).getByRole("button", { name: "Change agent" }),
    ).toBeInTheDocument();
  });

  it("WB-RNM-01 renames immediately and keeps unsaved station edits", async () => {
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
    const capture = collectAgentPatches();
    const { user } = await openStationPage();
    await user.clear(instructions());
    await user.type(instructions(), "Unsaved draft");
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const nameField = await screen.findByLabelText("Agent name");
    expect(nameField).toHaveValue("Writer");
    expect(nameField).toHaveFocus();
    await user.clear(nameField);
    await user.type(nameField, "Lead writer");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Lead writer"),
      ).toBeInTheDocument(),
    );
    await waitFor(() =>
      expect(capture.patches).toEqual([
        {
          path: "/api/agents/agent-writer",
          body: { revision: 1, name: "Lead writer" },
        },
      ]),
    );
    expect(instructions()).toHaveValue("Unsaved draft");
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(db.agents.find((row) => row.id === writer.id)?.name).toBe(
      "Lead writer",
    );
    capture.stop();
  });

  it("WB-RNM-02 submits on Enter and cancels on Escape with focus restored", async () => {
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
    const rename = within(workerSection()).getByRole("button", {
      name: "Rename",
    });
    await user.click(rename);
    const nameField = await screen.findByLabelText("Agent name");
    await user.clear(nameField);
    await user.type(nameField, "Draft name");
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByLabelText("Agent name")).not.toBeInTheDocument(),
    );
    expect(within(workerSection()).getByText("Writer")).toBeInTheDocument();
    expect(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    ).toHaveFocus();
    expect(db.agents.find((row) => row.id === writer.id)?.name).toBe("Writer");

    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const again = await screen.findByLabelText("Agent name");
    await user.clear(again);
    await user.type(again, "Entered name");
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Entered name"),
      ).toBeInTheDocument(),
    );
    expect(db.agents.find((row) => row.id === writer.id)?.name).toBe(
      "Entered name",
    );
  });

  it("WB-RNM-03 rejects an empty or 81-character name without sending a request", async () => {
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
    const capture = collectAgentPatches();
    const { user } = await openStationPage();
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const nameField = await screen.findByLabelText("Agent name");
    await user.clear(nameField);
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    expect(nameField).toHaveAttribute("aria-invalid", "true");
    await user.type(nameField, "   ");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    await user.clear(nameField);
    await user.type(nameField, "a".repeat(81));
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Use 1 to 80 characters.",
    );
    expect(capture.patches).toEqual([]);
    expect(db.agents.find((row) => row.id === writer.id)?.name).toBe("Writer");
    expect(screen.getByLabelText("Agent name")).toBeInTheDocument();
    capture.stop();
  });

  it("WB-RNM-03 keeps the form open when the agent name is already taken", async () => {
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
    const { user } = await openStationPage();
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const nameField = await screen.findByLabelText("Agent name");
    await user.clear(nameField);
    await user.type(nameField, "Reader");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "An agent with this name already exists.",
    );
    expect(screen.getByLabelText("Agent name")).toHaveValue("Reader");
    expect(within(workerSection()).getByText("Writer")).toBeInTheDocument();
    expect(db.agents.find((row) => row.id === writer.id)?.name).toBe("Writer");
  });

  it("WB-RNM-03 reloads the agent after a revision conflict and retries", async () => {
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
    let attempts = 0;
    server.use(
      http.patch("/api/agents/:agentId", async ({ params, request }) => {
        attempts += 1;
        if (attempts === 1) {
          db.agents = db.agents.map((row) =>
            row.id === writer.id
              ? { ...row, name: "Remote writer", revision: 2 }
              : row,
          );
          db.stations = db.stations.map((row) =>
            row.worker?.id === writer.id
              ? { ...row, worker: { id: writer.id, name: "Remote writer" } }
              : row,
          );
          return HttpResponse.json(
            {
              error: {
                code: "revision_conflict",
                message: "the agent was changed",
              },
            },
            { status: 409 },
          );
        }
        const body = (await request.json()) as {
          revision: number;
          name: string;
        };
        const current = db.agents.find(
          (row) => row.id === String(params.agentId),
        );
        if (!current || body.revision !== current.revision) {
          return HttpResponse.json(
            {
              error: {
                code: "revision_conflict",
                message: "the agent was changed",
              },
            },
            { status: 409 },
          );
        }
        const saved = {
          ...current,
          name: body.name,
          revision: current.revision + 1,
        };
        db.agents = db.agents.map((row) => (row.id === saved.id ? saved : row));
        db.stations = db.stations.map((row) =>
          row.worker?.id === saved.id
            ? { ...row, worker: { id: saved.id, name: saved.name } }
            : row,
        );
        return HttpResponse.json(saved);
      }),
    );
    const { user } = await openStationPage();
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const nameField = await screen.findByLabelText("Agent name");
    await user.clear(nameField);
    await user.type(nameField, "Lead writer");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This agent was changed by someone else.",
    );
    await waitFor(() =>
      expect(screen.getByLabelText("Agent name")).toHaveValue("Remote writer"),
    );
    expect(screen.getByLabelText("Agent name")).toBeInTheDocument();
    await user.clear(screen.getByLabelText("Agent name"));
    await user.type(screen.getByLabelText("Agent name"), "Lead writer");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Lead writer"),
      ).toBeInTheDocument(),
    );
    expect(db.agents.find((row) => row.id === writer.id)).toMatchObject({
      name: "Lead writer",
      revision: 3,
    });
  });

  it("WB-RNM-04 uses the refreshed agent revision after saving station config", async () => {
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
    const capture = collectAgentPatches();
    const { user } = await openStationPage();
    await user.clear(instructions());
    await user.type(instructions(), "Updated writer text");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    await waitFor(() =>
      expect(db.agents.find((row) => row.id === writer.id)?.revision).toBe(2),
    );
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    const nameField = await screen.findByLabelText("Agent name");
    await user.clear(nameField);
    await user.type(nameField, "Lead writer");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    await waitFor(() =>
      expect(
        within(workerSection()).getByText("Lead writer"),
      ).toBeInTheDocument(),
    );
    await waitFor(() =>
      expect(capture.patches).toEqual([
        {
          path: "/api/agents/agent-writer",
          body: { revision: 2, name: "Lead writer" },
        },
      ]),
    );
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    capture.stop();
  });

  it("WB-RNM-04 shows the shared-station notice while renaming", async () => {
    const writer = agent("agent-writer", "Writer", "Shared text");
    seed({
      stations: [
        station(1, "Proposal", "proposal", {
          id: writer.id,
          name: writer.name,
        }),
        station(2, "Spec", "spec", { id: writer.id, name: writer.name }),
        station(3, "Review", "review", { id: writer.id, name: writer.name }),
      ],
      agents: [writer],
      configs: {
        "station-1": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
        "station-2": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
        "station-3": defaultConfig({
          builder: { instructions: writer.instructions },
        }),
      },
    });
    const { user } = await openStationPage();
    expect(
      within(workerSection()).queryByText(
        "Also works at Spec, Review. The new name shows there too.",
      ),
    ).not.toBeInTheDocument();
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(
      await screen.findByText(
        "Also works at Spec, Review. The new name shows there too.",
      ),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(
      within(workerSection()).queryByText(
        "Also works at Spec, Review. The new name shows there too.",
      ),
    ).not.toBeInTheDocument();
  });

  it("WB-RNM-05 leaves existing station controls unchanged", async () => {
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
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
    expect(
      within(workerSection()).getByRole("button", { name: "Change agent" }),
    ).toBeEnabled();
    expect(instructions()).toHaveValue("Writer text");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Discard" })).toBeDisabled();
    await user.type(instructions(), " more");
    expect(
      within(workerSection()).getByRole("button", { name: "Change agent" }),
    ).toBeDisabled();
    expect(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    ).toBeEnabled();
    expect(
      screen.getByText("Save or discard your changes first."),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(instructions()).toHaveValue("Writer text");
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
  });
});
