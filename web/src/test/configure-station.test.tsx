import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";

function station(position: number, name: string, artifact: string) {
  return {
    id: `station-${position}`,
    name,
    artifact,
    position,
    createdAt,
  };
}

function defaultConfig(overrides: Partial<StationConfig> = {}): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: 0,
    updatedAt: null,
    ...overrides,
  };
}

function seedStations(
  rows: ReturnType<typeof station>[] = [station(1, "Proposal", "proposal")],
) {
  db.authenticated = true;
  db.stations = rows;
}

async function openStationPage(path = "/line/station-1") {
  const user = userEvent.setup();
  const app = renderApp(path);
  await screen.findByRole("heading", { level: 1 });
  return { user, ...app };
}

function breadcrumb() {
  return screen.getByRole("navigation", { name: "Breadcrumb" });
}

function workerSection() {
  return screen.getByRole("region", { name: "1 Worker" });
}

function outputSection() {
  return screen.getByRole("region", { name: "2 Output" });
}

function reviewSection() {
  return screen.getByRole("region", { name: "3 Review" });
}

describe("configure station", () => {
  it("WEB-CFG-01 navigates from Configure to the station page and does not open a slide-over", async () => {
    seedStations([
      station(1, "Input", "input entry"),
      station(2, "Proposal", "proposal"),
      station(3, "Spec", "spec"),
    ]);
    db.configs = {
      "station-2": defaultConfig({
        guidelines: "A proposal has a goal",
        revision: 1,
        updatedAt: "2026-12-11T20:00:00.000Z",
      }),
    };
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    const cards = await screen.findAllByRole("article");
    expect(cards).toHaveLength(3);
    expect(screen.getAllByRole("button", { name: "Configure" })).toHaveLength(
      3,
    );
    const proposal = screen.getByRole("article", { name: "Proposal" });
    expect(proposal).toHaveTextContent("2");
    expect(proposal).toHaveTextContent("proposal");
    expect(proposal).not.toHaveTextContent(/configured|revision|guidelines/i);
    expect(proposal).not.toHaveTextContent("A proposal has a goal");

    await user.click(
      within(proposal).getByRole("button", { name: "Configure" }),
    );
    expect(
      await screen.findByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line/station-2");
    expect(
      screen.queryByRole("dialog", { name: "Configure: Proposal" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "Proposal" })).toBeNull();
  });

  it("WEB-CFG-02 shows breadcrumb, heading, tabs, actions, and last saved on the station page", async () => {
    seedStations();
    db.configs = {
      "station-1": defaultConfig({
        revision: 2,
        updatedAt: "2026-12-11T20:00:00.000Z",
      }),
    };
    await openStationPage();

    const crumb = breadcrumb();
    expect(crumb).toHaveTextContent("Line / Proposal");
    expect(within(crumb).getByRole("link", { name: "Line" })).toHaveAttribute(
      "href",
      "/line",
    );
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Settings" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByRole("tab", { name: "History" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Discard" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(
      screen.getByText(
        `Last saved ${formatLastSaved("2026-12-11T20:00:00.000Z")}`,
      ),
    ).toBeInTheDocument();
  });

  it("WEB-CFG-02 shows Not saved yet when the station has never been saved", async () => {
    seedStations();
    await openStationPage();
    expect(screen.getByText("Not saved yet")).toBeInTheDocument();
  });

  it("WEB-CFG-03 shows Worker, Output, and Review sections with Takes and Makes", async () => {
    seedStations([
      station(1, "Input", "input entry"),
      station(2, "Proposal", "proposal"),
    ]);
    db.configs = {
      "station-1": defaultConfig({
        inspector: {
          enabled: true,
          instructions: "Check",
          blocksApproval: false,
        },
      }),
    };
    await openStationPage("/line/station-1");

    const worker = workerSection();
    const output = outputSection();
    const review = reviewSection();
    expect(within(worker).getByText("Takes: Inbox item")).toBeInTheDocument();
    expect(within(worker).getByLabelText("Instructions")).toHaveAttribute(
      "placeholder",
      "Tell the builder how to draft this artifact",
    );
    expect(within(output).getByLabelText("Artifact name")).toHaveValue(
      "input entry",
    );
    expect(within(output).getByLabelText("Guidelines")).toHaveAttribute(
      "placeholder",
      "Describe how this artifact must be written",
    );
    expect(
      within(review).getByRole("checkbox", { name: "Inspect this artifact" }),
    ).toBeChecked();
    expect(within(review).getByLabelText("Instructions")).toBeEnabled();
    expect(
      within(review).getByRole("radio", { name: "Findings inform only" }),
    ).toBeChecked();
    expect(
      within(review).getByRole("radio", { name: "Findings block approval" }),
    ).toBeInTheDocument();
    expect(
      within(review).getByLabelText("When a human sends work back"),
    ).toHaveValue("any_earlier");
    expect(
      within(review).getByRole("option", { name: "Any earlier station" }),
    ).toBeInTheDocument();
    expect(
      within(review).getByRole("option", { name: "Previous station only" }),
    ).toBeInTheDocument();
    expect(
      within(review).getByRole("option", { name: "No send-back" }),
    ).toBeInTheDocument();

    const form = worker.closest("form");
    expect(form?.className).toContain("grid-cols-1");
    expect(form?.className).toContain("md:grid-cols-3");
    const headings = screen
      .getAllByRole("heading", { level: 2 })
      .map((node) => node.textContent);
    expect(headings).toEqual(["1 Worker", "2 Output", "3 Review"]);
  });

  it("WEB-CFG-03 shows the previous station artifact as Takes after the first station", async () => {
    seedStations([
      station(1, "Input", "input entry"),
      station(2, "Proposal", "proposal"),
    ]);
    await openStationPage("/line/station-2");
    expect(
      within(workerSection()).getByText("Takes: input entry"),
    ).toBeInTheDocument();
    expect(within(outputSection()).getByLabelText("Artifact name")).toHaveValue(
      "proposal",
    );
  });

  it("WEB-CFG-04 disables save and discard until the form changes, then Discard restores the baseline", async () => {
    seedStations();
    db.configs = {
      "station-1": defaultConfig({
        guidelines: "a".repeat(412),
        inspector: {
          enabled: true,
          instructions: "Check",
          blocksApproval: false,
        },
        revision: 2,
        updatedAt: "2026-12-11T20:00:00.000Z",
      }),
    };
    const { user } = await openStationPage();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Discard" })).toBeDisabled();
    await user.type(within(outputSection()).getByLabelText("Guidelines"), "!");
    expect(screen.getByRole("button", { name: "Discard" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "a".repeat(412),
    );
    expect(screen.getByRole("button", { name: "Discard" })).toBeDisabled();
    expect(screen.getByText("412 / 20000")).toBeInTheDocument();
    expect(screen.getByText("5 / 10000")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
  });

  it("WEB-CFG-04 keeps inspector text when inspection is switched off", async () => {
    seedStations();
    db.configs = {
      "station-1": defaultConfig({
        inspector: {
          enabled: true,
          instructions: "Check against the guidelines",
          blocksApproval: true,
        },
      }),
    };
    const { user } = await openStationPage();
    const review = reviewSection();
    const instructions = within(review).getByLabelText("Instructions");
    expect(instructions).toHaveValue("Check against the guidelines");
    expect(instructions).toBeEnabled();
    expect(
      within(review).getByRole("radio", { name: "Findings block approval" }),
    ).toBeEnabled();

    await user.click(
      within(review).getByRole("checkbox", { name: "Inspect this artifact" }),
    );
    expect(instructions).toBeDisabled();
    expect(instructions).toHaveValue("Check against the guidelines");
    expect(
      within(review).getByRole("radio", { name: "Findings inform only" }),
    ).toBeDisabled();
    expect(
      within(review).getByRole("radio", { name: "Findings block approval" }),
    ).toBeDisabled();
    expect(
      within(review).getByRole("radio", { name: "Findings block approval" }),
    ).toBeChecked();
  });

  it("WEB-CFG-04 saves, stays on the station page, and reports the local last-saved time", async () => {
    seedStations();
    server.use(
      http.put("/api/stations/:stationId/config", async ({ request }) => {
        const body = (await request.json()) as StationConfig;
        return HttpResponse.json({
          ...body,
          revision: body.revision + 1,
          updatedAt: "2026-12-11T20:00:00.000Z",
        });
      }),
    );
    const { user, router } = await openStationPage();
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      "A proposal has a goal",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line/station-1");
    const savedAt = new Date("2026-12-11T20:00:00.000Z");
    const hours = String(savedAt.getHours()).padStart(2, "0");
    const minutes = String(savedAt.getMinutes()).padStart(2, "0");
    expect(
      screen.getByText(
        new RegExp(`Last saved \\d{1,2} \\w{3} ${hours}:${minutes}`),
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("WEB-CFG-04 marks the field that exceeds its limit", async () => {
    seedStations();
    const { user } = await openStationPage();
    const guidelines = within(outputSection()).getByLabelText("Guidelines");
    await user.click(guidelines);
    await user.paste("a".repeat(20001));
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(
      await screen.findByText("At most 20,000 characters"),
    ).toBeInTheDocument();
    expect(guidelines).toHaveAttribute("aria-invalid", "true");
    expect(guidelines).toHaveValue("a".repeat(20001));
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
  });

  it("WEB-CFG-04 offers retry when the configuration cannot be loaded", async () => {
    seedStations();
    let fail = true;
    server.use(
      http.get("/api/stations/:stationId/config", () => {
        if (fail) return HttpResponse.error();
        return HttpResponse.json(defaultConfig({ guidelines: "Loaded" }));
      }),
    );
    const { user } = await openStationPage();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    expect(screen.queryByLabelText("Guidelines")).not.toBeInTheDocument();
    fail = false;
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByLabelText("Guidelines")).toHaveValue("Loaded");
  });

  it("WEB-CFG-04 keeps typed text and offers retry when the server cannot be reached", async () => {
    seedStations();
    server.use(
      http.put("/api/stations/:stationId/config", () => HttpResponse.error()),
    );
    const { user } = await openStationPage();
    const guidelines = within(outputSection()).getByLabelText("Guidelines");
    await user.type(guidelines, "Keep this text");
    await user.click(screen.getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    expect(
      within(alert).getByRole("button", { name: "Retry" }),
    ).toBeInTheDocument();
    expect(guidelines).toHaveValue("Keep this text");
  });

  it("WEB-CFG-05 shows a conflict banner, keeps typed text, and reloads the saved configuration", async () => {
    seedStations();
    let reload = false;
    server.use(
      http.get("/api/stations/:stationId/config", () =>
        HttpResponse.json(
          reload
            ? defaultConfig({
                guidelines: "Saved by A",
                revision: 1,
                updatedAt: "2026-12-11T20:00:00.000Z",
              })
            : defaultConfig(),
        ),
      ),
      http.put("/api/stations/:stationId/config", () => {
        reload = true;
        return HttpResponse.json(
          { error: { code: "revision_conflict", message: "changed" } },
          { status: 409 },
        );
      }),
    );
    const { user } = await openStationPage();
    const guidelines = within(outputSection()).getByLabelText("Guidelines");
    await user.type(guidelines, "Typed by B");
    await user.click(screen.getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(
      "This station was changed by someone else. Reload to see their version.",
    );
    expect(guidelines).toHaveValue("Typed by B");
    await user.click(within(alert).getByRole("button", { name: "Reload" }));
    await waitFor(() => expect(guidelines).toHaveValue("Saved by A"));
    expect(
      screen.queryByText(
        "This station was changed by someone else. Reload to see their version.",
      ),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: "Proposal" }),
    ).toBeInTheDocument();
  });

  it("WEB-CFG-06 asks before leaving the dirty station page from the breadcrumb or sidebar", async () => {
    seedStations();
    const { user, router } = await openStationPage();
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      "Unsaved",
    );

    await user.click(within(breadcrumb()).getByRole("link", { name: "Line" }));
    const question = await screen.findByRole("alertdialog");
    expect(question).toHaveTextContent("Discard your changes?");
    expect(router.state.location.pathname).toBe("/line/station-1");
    await user.click(
      within(question).getByRole("button", { name: "Keep editing" }),
    );
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Unsaved",
    );

    const primary = screen.getByRole("navigation", { name: "Primary" });
    await user.click(within(primary).getByRole("link", { name: "Board" }));
    const again = await screen.findByRole("alertdialog");
    await user.click(
      within(again).getByRole("button", { name: "Discard changes" }),
    );
    await waitFor(() => expect(router.state.location.pathname).toBe("/board"));
  });

  it("WEB-CFG-07 calls preventDefault on beforeunload only while the form is dirty", async () => {
    seedStations();
    const { user } = await openStationPage();

    const clean = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(clean);
    expect(clean.defaultPrevented).toBe(false);

    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      "Unsaved",
    );
    const dirty = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(dirty);
    expect(dirty.defaultPrevented).toBe(true);
  });

  it("WEB-CFG-10 shows Station not found for an unknown station and links back to Line", async () => {
    seedStations();
    const user = userEvent.setup();
    const { router } = renderApp("/line/missing-station");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Station not found",
      }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Guidelines")).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Settings" })).toBeNull();
    const main = document.getElementById("main");
    expect(main).toBeInstanceOf(HTMLElement);
    const back = within(main as HTMLElement).getByRole("link", {
      name: "Line",
    });
    expect(back).toHaveAttribute("href", "/line");
    await user.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe("/line"));
  });

  it("WEB-CFG-02 reaches Settings and History from the keyboard", async () => {
    seedStations();
    const { user } = await openStationPage();
    const settings = screen.getByRole("tab", { name: "Settings" });
    settings.focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("tab", { name: "History" })).toHaveFocus();
    expect(screen.getByRole("tab", { name: "History" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await user.keyboard("{Home}");
    expect(settings).toHaveFocus();
    expect(settings).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{End}");
    expect(screen.getByRole("tab", { name: "History" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });
});
