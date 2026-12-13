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

async function openConfigure(name: string) {
  const user = userEvent.setup();
  const card = await screen.findByRole("article", { name });
  await user.click(within(card).getByRole("button", { name: "Configure" }));
  const panel = await screen.findByRole("dialog", {
    name: `Configure: ${name}`,
  });
  await screen.findByLabelText("Guidelines");
  return { user, panel };
}

describe("configure station", () => {
  it("shows a configure button on every station card and leaves the card otherwise unchanged", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Input", "input entry"),
      station(2, "Proposal", "proposal"),
      station(3, "Spec", "spec"),
    ];
    db.configs = {
      "station-2": defaultConfig({
        guidelines: "A proposal has a goal",
        revision: 1,
        updatedAt: "2026-12-11T20:00:00.000Z",
      }),
    };
    renderApp("/line");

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
  });

  it("opens a side panel with the four configuration sections", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    renderApp("/line");

    const { panel } = await openConfigure("Proposal");
    expect(
      screen.getByRole("article", { name: "Proposal" }),
    ).toBeInTheDocument();
    expect(panel.className).toContain("sm:w-96");
    expect(panel.className).toContain("inset-0");
    expect(panel.className).toContain("w-full");
    const text = panel.textContent ?? "";
    const guidelinesAt = text.indexOf("Guidelines");
    const builderAt = text.indexOf("Builder agent");
    const inspectorAt = text.indexOf("Inspector agent");
    const sendAt = text.indexOf(
      "When a human sends work back from this station",
    );
    expect(guidelinesAt).toBeGreaterThan(-1);
    expect(guidelinesAt).toBeLessThan(builderAt);
    expect(builderAt).toBeLessThan(inspectorAt);
    expect(inspectorAt).toBeLessThan(sendAt);
    expect(
      within(panel).getByRole("checkbox", { name: "Inspect this artifact" }),
    ).not.toBeChecked();
    expect(
      within(panel).getByRole("radio", { name: "Findings inform only" }),
    ).toBeChecked();
    expect(
      within(panel).getByRole("radio", { name: "Findings block approval" }),
    ).toBeInTheDocument();
    expect(
      within(panel).getByLabelText(
        "When a human sends work back from this station",
      ),
    ).toHaveValue("any_earlier");
    expect(
      within(panel).getByRole("option", { name: "Any earlier station" }),
    ).toBeInTheDocument();
    expect(
      within(panel).getByRole("option", { name: "Previous station only" }),
    ).toBeInTheDocument();
    expect(
      within(panel).getByRole("option", { name: "No send-back" }),
    ).toBeInTheDocument();
  });

  it("shows a loading placeholder, then hint text for an unsaved station", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config", async () => {
        await gate;
        return HttpResponse.json(defaultConfig());
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(await screen.findByRole("button", { name: "Configure" }));
    expect(
      await screen.findByRole("status", { name: "Loading configuration" }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Guidelines")).not.toBeInTheDocument();
    release();

    const guidelines = await screen.findByLabelText("Guidelines");
    expect(guidelines).toHaveValue("");
    expect(guidelines).toHaveAttribute(
      "placeholder",
      "Describe how this artifact must be written",
    );
    const panel = screen.getByRole("dialog", { name: "Configure: Proposal" });
    const builder = within(panel).getByRole("region", {
      name: "Builder agent",
    });
    expect(within(builder).getByLabelText("Instructions")).toHaveAttribute(
      "placeholder",
      "Tell the builder how to draft this artifact",
    );
    const inspector = within(panel).getByRole("region", {
      name: "Inspector agent",
    });
    expect(within(inspector).getByLabelText("Instructions")).toHaveAttribute(
      "placeholder",
      "Tell the inspector what to check",
    );
    expect(within(panel).getByText("Not saved yet")).toBeInTheDocument();
  });

  it("disables save and discard until the form changes and shows character counters", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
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
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(
      within(panel).getByRole("button", { name: "Discard" }),
    ).toBeDisabled();
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    expect(
      within(panel).getByRole("button", { name: "Discard" }),
    ).toBeEnabled();
    await user.click(within(panel).getByRole("button", { name: "Discard" }));
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue(
      "a".repeat(412),
    );
    expect(
      within(panel).getByRole("button", { name: "Discard" }),
    ).toBeDisabled();
    expect(within(panel).getByText("412 / 20000")).toBeInTheDocument();
    expect(within(panel).getByText("5 / 10000")).toBeInTheDocument();
    expect(
      within(panel).getByText(
        `Last saved ${formatLastSaved("2026-12-11T20:00:00.000Z")}`,
      ),
    ).toBeInTheDocument();
  });

  it("keeps inspector text when inspection is switched off", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    db.configs = {
      "station-1": defaultConfig({
        inspector: {
          enabled: true,
          instructions: "Check against the guidelines",
          blocksApproval: true,
        },
      }),
    };
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    const inspector = within(panel).getByRole("region", {
      name: "Inspector agent",
    });
    const instructions = within(inspector).getByLabelText("Instructions");
    expect(instructions).toHaveValue("Check against the guidelines");
    expect(instructions).toBeEnabled();
    expect(
      within(inspector).getByRole("radio", { name: "Findings block approval" }),
    ).toBeEnabled();

    await user.click(
      within(panel).getByRole("checkbox", { name: "Inspect this artifact" }),
    );
    expect(instructions).toBeDisabled();
    expect(instructions).toHaveValue("Check against the guidelines");
    expect(
      within(inspector).getByRole("radio", { name: "Findings inform only" }),
    ).toBeDisabled();
    expect(
      within(inspector).getByRole("radio", { name: "Findings block approval" }),
    ).toBeDisabled();
    expect(
      within(inspector).getByRole("radio", { name: "Findings block approval" }),
    ).toBeChecked();
  });

  it("saves, keeps the panel open, and reports the local last-saved time", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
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
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    await user.type(
      within(panel).getByLabelText("Guidelines"),
      "A proposal has a goal",
    );
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    expect(panel).toBeInTheDocument();
    const savedAt = new Date("2026-12-11T20:00:00.000Z");
    const hours = String(savedAt.getHours()).padStart(2, "0");
    const minutes = String(savedAt.getMinutes()).padStart(2, "0");
    expect(
      within(panel).getByText(
        new RegExp(`Last saved \\d{1,2} \\w{3} ${hours}:${minutes}`),
      ),
    ).toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(
      screen.getByRole("article", { name: "Proposal" }),
    ).not.toHaveTextContent("A proposal has a goal");
  });

  it("marks the field that exceeds its limit", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    const guidelines = within(panel).getByLabelText("Guidelines");
    await user.click(guidelines);
    await user.paste("a".repeat(20001));
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    expect(
      await screen.findByText("At most 20,000 characters"),
    ).toBeInTheDocument();
    expect(guidelines).toHaveAttribute("aria-invalid", "true");
    expect(guidelines).toHaveValue("a".repeat(20001));
    expect(panel).toBeInTheDocument();
  });

  it("offers retry when the configuration cannot be loaded", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    let fail = true;
    server.use(
      http.get("/api/stations/:stationId/config", () => {
        if (fail) return HttpResponse.error();
        return HttpResponse.json(defaultConfig({ guidelines: "Loaded" }));
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(await screen.findByRole("button", { name: "Configure" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    expect(screen.queryByLabelText("Guidelines")).not.toBeInTheDocument();
    fail = false;
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByLabelText("Guidelines")).toHaveValue("Loaded");
  });

  it("keeps typed text and offers retry when the server cannot be reached", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    server.use(
      http.put("/api/stations/:stationId/config", () => HttpResponse.error()),
    );
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    const guidelines = within(panel).getByLabelText("Guidelines");
    await user.type(guidelines, "Keep this text");
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    expect(
      within(alert).getByRole("button", { name: "Retry" }),
    ).toBeInTheDocument();
    expect(guidelines).toHaveValue("Keep this text");
  });

  it("shows a conflict banner and reloads the saved configuration", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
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
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    const guidelines = within(panel).getByLabelText("Guidelines");
    await user.type(guidelines, "Typed by B");
    await user.click(within(panel).getByRole("button", { name: "Save" }));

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
  });

  it("asks before closing unsaved edits and closes a clean panel immediately", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(await screen.findByRole("button", { name: "Configure" }));
    await screen.findByRole("dialog", { name: "Configure: Proposal" });
    await screen.findByLabelText("Guidelines");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Configure" }));
    const reopened = await screen.findByRole("dialog", {
      name: "Configure: Proposal",
    });
    await user.type(await screen.findByLabelText("Guidelines"), "Unsaved");
    await user.keyboard("{Escape}");
    const question = await screen.findByRole("alertdialog");
    expect(question).toHaveTextContent("Discard your changes?");
    expect(reopened).toBeInTheDocument();
    await user.click(
      within(question).getByRole("button", { name: "Keep editing" }),
    );
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Guidelines")).toHaveValue("Unsaved");

    await user.click(within(reopened).getByRole("button", { name: "Close" }));
    const again = await screen.findByRole("alertdialog");
    await user.click(
      within(again).getByRole("button", { name: "Discard changes" }),
    );
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
  });

  it("reaches the panel controls from the keyboard", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "proposal")];
    renderApp("/line");

    const { user, panel } = await openConfigure("Proposal");
    const close = within(panel).getByRole("button", { name: "Close" });
    await waitFor(() => expect(close).toHaveFocus());
    await user.tab();
    expect(within(panel).getByRole("tab", { name: "Settings" })).toHaveFocus();
    await user.tab();
    expect(within(panel).getByLabelText("Guidelines")).toHaveFocus();
    await user.tab({ shift: true });
    expect(within(panel).getByRole("tab", { name: "Settings" })).toHaveFocus();
    await user.tab({ shift: true });
    expect(close).toHaveFocus();
    await user.tab();
    await user.tab();
    await user.keyboard("Goal");
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Goal");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeEnabled();
    within(panel)
      .getByRole("checkbox", { name: "Inspect this artifact" })
      .focus();
    await user.keyboard(" ");
    expect(
      within(panel).getByRole("checkbox", { name: "Inspect this artifact" }),
    ).toBeChecked();
  });
});
