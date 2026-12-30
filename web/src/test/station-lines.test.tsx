import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import type { Agent, Line, Station, StationConfig } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const savedAt = "2026-12-11T20:00:00.000Z";

const mainLine: Line = {
  id: "line-main",
  name: "Main line",
  createdAt,
};
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

function station(
  id: string,
  name: string,
  artifact: string,
  position: number,
  lineId: string,
  worker: Station["worker"] = null,
): Station {
  return {
    id,
    name,
    artifact,
    position,
    lineId,
    createdAt,
    wipLimit: null,
    worker,
  };
}

function agent(id: string, name: string, instructions: string): Agent {
  return {
    id,
    name,
    instructions,
    revision: 1,
    updatedAt: savedAt,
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
  lines?: Line[];
  stations: Station[];
  agents?: Agent[];
  configs?: Record<string, StationConfig>;
}) {
  db.authenticated = true;
  db.lines = options.lines ?? [mainLine];
  db.stations = options.stations;
  db.agents = options.agents ?? [];
  db.configs = options.configs ?? {};
}

async function openStationPage(path: string) {
  const user = userEvent.setup();
  const app = renderApp(path);
  await screen.findByRole("heading", { level: 1 });
  return { user, ...app };
}

afterEach(() => {
  server.events.removeAllListeners();
});

function workerSection() {
  return screen.getByRole("region", { name: "1 Worker" });
}

function outputSection() {
  return screen.getByRole("region", { name: "2 Output" });
}

describe("station page across lines", () => {
  it("WEB-STN-01 opens a station that belongs to a later line", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id),
      ],
      configs: { a1c9: defaultConfig() },
    });
    await openStationPage("/line/a1c9");
    expect(
      screen.getByRole("heading", { level: 1, name: "Build" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Station not found")).not.toBeInTheDocument();
  });

  it("WEB-STN-01 shows Station not found for an unknown station id", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id),
      ],
    });
    const user = userEvent.setup();
    const { router } = renderApp("/line/missing");
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Station not found",
      }),
    ).toBeInTheDocument();
    const main = document.getElementById("main");
    expect(main).toBeInstanceOf(HTMLElement);
    const back = within(main as HTMLElement).getByRole("link", {
      name: "Line",
    });
    expect(back).toHaveAttribute("href", "/line");
    await user.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe("/line"));
  });

  it("WEB-STN-01 loads every line's stations so a later-line id can resolve", async () => {
    const seen: string[] = [];
    server.events.on("request:start", ({ request }) => {
      seen.push(request.url);
    });
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id),
      ],
      configs: { a1c9: defaultConfig() },
    });
    await openStationPage("/line/a1c9");
    expect(seen.some((url) => url.includes("/api/lines"))).toBe(true);
    expect(
      seen.some(
        (url) =>
          url.includes("/api/stations") &&
          new URL(url).searchParams.get("lineId") === "all",
      ),
    ).toBe(true);
  });

  it("WEB-STN-02 shows Inbox item for the first station on its own line", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("spec", "Spec", "spec", 2, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id),
      ],
      configs: { a1c9: defaultConfig() },
    });
    await openStationPage("/line/a1c9");
    expect(
      within(workerSection()).getByText("Takes: Inbox item"),
    ).toBeInTheDocument();
  });

  it("WEB-STN-02 takes the previous station artifact on the same line", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id),
        station("ship", "Ship", "release", 2, groundLine.id),
      ],
      configs: { ship: defaultConfig() },
    });
    await openStationPage("/line/ship");
    expect(
      within(workerSection()).getByText("Takes: build"),
    ).toBeInTheDocument();
  });

  it("WEB-STN-02 shows the line name above the title as a link to the Line page", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [station("a1c9", "Build", "build", 1, groundLine.id)],
      configs: { a1c9: defaultConfig() },
    });
    const { user, router } = await openStationPage("/line/a1c9");
    const heading = screen.getByRole("heading", { level: 1, name: "Build" });
    const lineLink = screen.getByRole("link", { name: "Groundwork line" });
    expect(lineLink).toHaveAttribute("href", `/line?line=${groundLine.id}`);
    expect(
      heading.compareDocumentPosition(lineLink) &
        Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    await user.click(lineLink);
    await waitFor(() => expect(router.state.location.pathname).toBe("/line"));
  });

  it("WEB-STN-03 names other-line stations in Also works at", async () => {
    const builder = agent("agent-build", "Build agent", "Build it");
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("a1c9", "Build", "build", 1, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
      ],
      agents: [builder],
      configs: {
        a1c9: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
        impl: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
      },
    });
    await openStationPage("/line/a1c9");
    expect(
      within(workerSection()).getByText(
        "Also works at Implementation (Main line). Changes to the instructions apply there too.",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-STN-03 leaves same-line stations unqualified in Also works at", async () => {
    const builder = agent("agent-build", "Build agent", "Build it");
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id),
        station("a1c9", "Build", "build", 1, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("ship", "Ship", "release", 2, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
      ],
      agents: [builder],
      configs: {
        a1c9: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
        ship: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
      },
    });
    await openStationPage("/line/a1c9");
    expect(
      within(workerSection()).getByText(
        "Also works at Ship. Changes to the instructions apply there too.",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-STN-03 lists mixed same-line and other-line stations together", async () => {
    const builder = agent("agent-build", "Build agent", "Build it");
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("a1c9", "Build", "build", 1, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("ship", "Ship", "release", 2, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
      ],
      agents: [builder],
      configs: {
        a1c9: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
      },
    });
    await openStationPage("/line/a1c9");
    expect(
      within(workerSection()).getByText(
        "Also works at Implementation (Main line), Ship. Changes to the instructions apply there too.",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-STN-03 shows cross-line usage in the Change agent dialog", async () => {
    const builder = agent("agent-build", "Build agent", "Build it");
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("a1c9", "Build", "build", 1, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
      ],
      agents: [builder],
      configs: {
        a1c9: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
      },
    });
    const { user } = await openStationPage("/line/a1c9");
    await screen.findByRole("button", { name: "Change agent" });
    await user.click(screen.getByRole("button", { name: "Change agent" }));
    const dialog = await screen.findByRole("dialog", { name: "Change agent" });
    expect(
      within(dialog).getByText("works here and at Implementation (Main line)"),
    ).toBeInTheDocument();
  });

  it("WEB-STN-03 qualifies other-line stations in the rename notice", async () => {
    const builder = agent("agent-build", "Build agent", "Build it");
    seed({
      lines: [mainLine, groundLine],
      stations: [
        station("impl", "Implementation", "implementation", 1, mainLine.id, {
          id: builder.id,
          name: builder.name,
        }),
        station("a1c9", "Build", "build", 1, groundLine.id, {
          id: builder.id,
          name: builder.name,
        }),
      ],
      agents: [builder],
      configs: {
        a1c9: defaultConfig({
          builder: { instructions: builder.instructions },
        }),
      },
    });
    const { user } = await openStationPage("/line/a1c9");
    await user.click(
      within(workerSection()).getByRole("button", { name: "Rename" }),
    );
    expect(
      await screen.findByText(
        "Also works at Implementation (Main line). The new name shows there too.",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-STN-04 omits the line name when only one line exists", async () => {
    seed({
      stations: [station("spec", "Spec", "spec", 1, mainLine.id)],
      configs: { spec: defaultConfig() },
    });
    await openStationPage("/line/spec");
    expect(
      screen.getByRole("heading", { level: 1, name: "Spec" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Main line" }),
    ).not.toBeInTheDocument();
    expect(
      within(workerSection()).getByText("Takes: Inbox item"),
    ).toBeInTheDocument();
  });

  it("WEB-STN-04 saves guidelines on a later-line station", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [station("a1c9", "Build", "build", 1, groundLine.id)],
      configs: { a1c9: defaultConfig() },
    });
    server.use(
      http.put("/api/stations/:stationId/config", async ({ request }) => {
        const body = (await request.json()) as StationConfig;
        return HttpResponse.json({
          ...body,
          revision: body.revision + 1,
          updatedAt: savedAt,
        });
      }),
    );
    const { user, router } = await openStationPage("/line/a1c9");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      "A build has a goal",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line/a1c9");
  });

  it("WEB-STN-04 keeps History available on a later-line station", async () => {
    seed({
      lines: [mainLine, groundLine],
      stations: [station("a1c9", "Build", "build", 1, groundLine.id)],
      configs: { a1c9: defaultConfig() },
    });
    const { user } = await openStationPage("/line/a1c9");
    await user.click(screen.getByRole("tab", { name: "History" }));
    expect(screen.getByRole("tab", { name: "History" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(
      screen.getByText("Artifact name and WIP limit are not in the history."),
    ).toBeInTheDocument();
  });
});
