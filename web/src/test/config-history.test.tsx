import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, describe, expect, it } from "vitest";
import {
  stationConfigHistoryKey,
  stationConfigRevisionKey,
} from "@/lib/api/stations";
import type { StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const currentAt = "2026-12-11T20:00:00.000Z";
const olderAt = "2026-12-10T09:30:00.000Z";
const middleAt = "2026-12-10T18:12:00.000Z";
const ada = "Ada Lovelace";

afterEach(() => {
  toast.dismiss();
});

function station() {
  return {
    id: "station-1",
    name: "Proposal",
    artifact: "proposal",
    position: 1,
    createdAt,
  };
}

function config(
  revision: number,
  guidelines: string,
  updatedAt: string | null,
  extra: Partial<StationConfig> = {},
): StationConfig {
  return {
    guidelines,
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision,
    updatedAt,
    ...extra,
  };
}

function revisionRow(
  revision: number,
  guidelines: string,
  savedAt: string,
  changed: string[],
  savedBy: string | null = ada,
  extra: Partial<StationConfig> = {},
) {
  return {
    savedBy,
    savedAt,
    changed,
    config: config(revision, guidelines, savedAt, extra),
  };
}

function seed(rows: ReturnType<typeof revisionRow>[] = []) {
  db.authenticated = true;
  db.stations = [station()];
  db.history = { "station-1": rows };
}

function seedCurrent(rows: ReturnType<typeof revisionRow>[]) {
  seed(rows);
  db.configs = { "station-1": config(3, "Current", currentAt) };
}

async function configure() {
  const user = userEvent.setup();
  const view = renderApp("/line");
  await user.click(await screen.findByRole("button", { name: "Configure" }));
  const panel = await screen.findByRole("dialog", {
    name: "Configure: Proposal",
  });
  await screen.findByLabelText("Guidelines");
  return { user, panel, queryClient: view.queryClient, unmount: view.unmount };
}

async function openHistory(
  user: ReturnType<typeof userEvent.setup>,
  panel: HTMLElement,
) {
  await user.click(within(panel).getByRole("tab", { name: "History" }));
}

async function viewRevision(
  user: ReturnType<typeof userEvent.setup>,
  panel: HTMLElement,
  revision: number,
) {
  await user.click(
    await within(panel).findByRole("button", {
      name: `View revision ${revision}`,
    }),
  );
}

function watchPuts() {
  const bodies: { revision?: number; guidelines?: string }[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      if (
        request.method !== "PUT" ||
        !new URL(request.url).pathname.endsWith("/config")
      ) {
        return;
      }
      pending.push(
        request
          .clone()
          .json()
          .then((body) => {
            bodies.push(body as { revision?: number; guidelines?: string });
          }),
      );
    },
    { signal: controller.signal },
  );
  return {
    bodies,
    flush: () => Promise.all(pending),
    stop: () => controller.abort(),
  };
}

describe("configuration history", () => {
  it("shows settings and history tabs and keeps unsaved edits", async () => {
    seed();
    db.configs = { "station-1": config(3, "Saved", currentAt) };
    const { user, panel } = await configure();
    const settings = within(panel).getByRole("tab", { name: "Settings" });
    const history = within(panel).getByRole("tab", { name: "History" });
    expect(settings).toHaveAttribute("aria-selected", "true");
    expect(settings).toHaveAttribute("tabindex", "0");
    expect(history).toHaveAttribute("aria-selected", "false");
    expect(history).toHaveAttribute("tabindex", "-1");
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Saved");
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    settings.focus();
    await user.keyboard("{ArrowRight}");
    expect(history).toHaveAttribute("aria-selected", "true");
    expect(history).toHaveFocus();
    expect(screen.queryByLabelText("Guidelines")).not.toBeInTheDocument();
    expect(
      await screen.findByText("No changes saved yet."),
    ).toBeInTheDocument();
    await user.keyboard("{ArrowLeft}");
    expect(settings).toHaveFocus();
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Saved!");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeEnabled();
    await user.keyboard("{End}");
    expect(history).toHaveFocus();
    await user.keyboard("{Home}");
    expect(settings).toHaveAttribute("aria-selected", "true");
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Saved!");
  });

  it("hides the tabs while the configuration loads or the load fails", async () => {
    seed();
    let mode: "wait" | "fail" | "ok" = "wait";
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config", async () => {
        if (mode === "wait") await gate;
        if (mode === "fail") return HttpResponse.error();
        return HttpResponse.json(config(0, "Loaded", null));
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");
    await user.click(await screen.findByRole("button", { name: "Configure" }));
    expect(
      await screen.findByRole("status", { name: "Loading configuration" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("tab")).not.toBeInTheDocument();
    mode = "fail";
    release();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The server cannot be reached.",
    );
    expect(screen.queryByRole("tab")).not.toBeInTheDocument();
    mode = "ok";
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("tab", { name: "Settings" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(screen.getByLabelText("Guidelines")).toHaveValue("Loaded");
  });

  it("lists revisions in server order and shows an empty history", async () => {
    seed();
    server.use(
      http.get("/api/stations/:stationId/config/history", () =>
        HttpResponse.json({
          revisions: [
            {
              revision: 3,
              savedBy: ada,
              savedAt: currentAt,
              changed: ["guidelines", "nope", "inspector"],
            },
            {
              revision: 2,
              savedBy: null,
              savedAt: middleAt,
              changed: ["nope"],
            },
            {
              revision: 1,
              savedBy: ada,
              savedAt: olderAt,
              changed: ["guidelines"],
            },
          ],
        }),
      ),
    );
    const listed = await configure();
    await openHistory(listed.user, listed.panel);
    const list = await screen.findByRole("list", {
      name: "Configuration revisions",
    });
    const items = within(list).getAllByRole("listitem");
    expect(items).toHaveLength(3);
    expect(items[0]).toHaveTextContent(`r3 ${ada}`);
    expect(items[0]).toHaveTextContent(formatLastSaved(currentAt));
    expect(items[0]).toHaveTextContent("Guidelines, Inspector");
    expect(items[0]).not.toHaveTextContent("nope");
    expect(items[0]).not.toHaveTextContent("(first)");
    expect(
      within(items[0] as HTMLElement).getByRole("button", {
        name: "View revision 3",
      }),
    ).toBeInTheDocument();
    expect(items[1]).toHaveTextContent("r2 Unknown user");
    expect(items[1]).toHaveTextContent(formatLastSaved(middleAt));
    expect(items[1]).toHaveTextContent("No section changes");
    expect(items[2]).toHaveTextContent("r1");
    expect(items[2]).toHaveTextContent("(first)");
    expect(items[2]).toHaveTextContent("Guidelines");
    listed.unmount();
    server.resetHandlers();

    seed();
    const empty = await configure();
    await openHistory(empty.user, empty.panel);
    expect(
      await screen.findByText("No changes saved yet."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("list", { name: "Configuration revisions" }),
    ).not.toBeInTheDocument();
  });

  it("shows a loading history status until the list arrives", async () => {
    seed();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config/history", async () => {
        await gate;
        return HttpResponse.json({ revisions: [] });
      }),
    );
    const { user, panel } = await configure();
    await openHistory(user, panel);
    expect(screen.getByRole("status")).toHaveTextContent("Loading history…");
    release();
    expect(
      await screen.findByText("No changes saved yet."),
    ).toBeInTheDocument();
  });

  it("shows one revision read-only and marks changed sections", async () => {
    seed([
      revisionRow(1, "", olderAt, [], null, {
        inspector: { enabled: false, instructions: "", blocksApproval: true },
        sendBack: "none",
      }),
      revisionRow(
        3,
        "Write a goal",
        currentAt,
        ["guidelines", "inspector"],
        ada,
        {
          builder: { instructions: "Draft it" },
          inspector: {
            enabled: true,
            instructions: "Check the goal",
            blocksApproval: false,
          },
        },
      ),
    ]);
    const { user, panel, queryClient } = await configure();
    await openHistory(user, panel);
    await viewRevision(user, panel, 3);
    const heading = await screen.findByRole("heading", { name: "Revision 3" });
    await waitFor(() => expect(heading).toHaveFocus());
    expect(
      screen.getByText(`Saved by ${ada}, ${formatLastSaved(currentAt)}`),
    ).toBeInTheDocument();
    const guidelines = screen.getByRole("region", { name: "Guidelines" });
    const builder = screen.getByRole("region", { name: "Builder agent" });
    const inspector = screen.getByRole("region", { name: "Inspector agent" });
    const sendBack = screen.getByRole("region", { name: "Send-back" });
    expect(within(guidelines).getByText("Changed")).toBeInTheDocument();
    expect(within(guidelines).getByText("Write a goal")).toBeInTheDocument();
    expect(within(builder).queryByText("Changed")).not.toBeInTheDocument();
    expect(within(builder).getByText("Draft it")).toBeInTheDocument();
    expect(within(inspector).getByText("Changed")).toBeInTheDocument();
    expect(within(inspector).getByText("Inspection is on")).toBeInTheDocument();
    expect(within(inspector).getByText("Check the goal")).toBeInTheDocument();
    expect(
      within(inspector).getByText("Findings inform only"),
    ).toBeInTheDocument();
    expect(within(sendBack).queryByText("Changed")).not.toBeInTheDocument();
    expect(
      within(sendBack).getByText("Any earlier station"),
    ).toBeInTheDocument();
    expect(panel.querySelector("textarea, input, select")).toBeNull();
    expect(screen.getAllByText("Changed")).toHaveLength(2);
    await user.click(screen.getByRole("button", { name: "Back to history" }));
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "View revision 3" }),
      ).toHaveFocus(),
    );
    await viewRevision(user, panel, 1);
    expect(
      await screen.findByRole("heading", { name: "Revision 1" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(`Saved by an unknown user, ${formatLastSaved(olderAt)}`),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole("region", { name: "Guidelines" })).getByText(
        "(empty)",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("Inspection is off")).toBeInTheDocument();
    expect(screen.getByText("Findings block approval")).toBeInTheDocument();
    expect(screen.getByText("No send-back")).toBeInTheDocument();
    expect(screen.queryByText("Changed")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to history" }));
    await viewRevision(user, panel, 3);
    expect(await screen.findAllByText("Changed")).toHaveLength(2);
    queryClient.setQueryData(stationConfigHistoryKey("station-1"), {
      revisions: [],
    });
    await waitFor(() =>
      expect(screen.queryByText("Changed")).not.toBeInTheDocument(),
    );
    expect(screen.getByText("Write a goal")).toBeInTheDocument();
    expect(screen.getByText("Draft it")).toBeInTheDocument();
  });

  it("loads a revision into the form and saves the current revision", async () => {
    seedCurrent([revisionRow(1, "First", olderAt, ["guidelines"])]);
    const puts = watchPuts();
    const { user, panel } = await configure();
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    await user.click(
      await screen.findByRole("button", { name: "Load into form" }),
    );
    expect(
      await screen.findByText("Revision 1 loaded. Review it, then save."),
    ).toBeInTheDocument();
    const settings = within(panel).getByRole("tab", { name: "Settings" });
    expect(settings).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(settings).toHaveFocus());
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("First");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeEnabled();
    expect(
      within(panel).getByText(`Last saved ${formatLastSaved(currentAt)}`),
    ).toBeInTheDocument();
    await puts.flush();
    expect(puts.bodies).toHaveLength(0);
    await user.click(within(panel).getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Configuration saved")).toBeInTheDocument();
    await puts.flush();
    expect(puts.bodies[0]).toMatchObject({ revision: 3, guidelines: "First" });
    puts.stop();
    await openHistory(user, panel);
    const items = within(
      await screen.findByRole("list", { name: "Configuration revisions" }),
    ).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("r4");
    expect(items[1]).toHaveTextContent("r1");
    expect(items[1]).toHaveTextContent("(first)");
  });

  it("does not enable save when the loaded revision matches", async () => {
    seed();
    db.configs = { "station-1": config(3, "Same", currentAt) };
    db.history = {
      "station-1": [revisionRow(1, "Same", olderAt, ["guidelines"])],
    };
    let puts = 0;
    server.use(
      http.put("/api/stations/:stationId/config", () => {
        puts += 1;
        return HttpResponse.error();
      }),
    );
    const { user, panel } = await configure();
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    await user.click(screen.getByRole("button", { name: "Load into form" }));
    expect(await screen.findByLabelText("Guidelines")).toHaveValue("Same");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(
      within(panel).getByText(`Last saved ${formatLastSaved(currentAt)}`),
    ).toBeInTheDocument();
    expect(puts).toBe(0);
  });

  it("asks before replacing unsaved edits and before discarding them", async () => {
    seedCurrent([revisionRow(1, "First", olderAt, ["guidelines"])]);
    const { user, panel } = await configure();
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    await user.click(screen.getByRole("button", { name: "Load into form" }));
    const question = await screen.findByRole("alertdialog");
    expect(question).toHaveTextContent("Replace your unsaved changes?");
    await user.click(
      within(question).getByRole("button", { name: "Keep editing" }),
    );
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Revision 1" }),
    ).toBeInTheDocument();
    await user.click(within(panel).getByRole("tab", { name: "Settings" }));
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Current!");
    await openHistory(user, panel);
    await user.keyboard("{Escape}");
    const discard = await screen.findByRole("alertdialog");
    expect(discard).toHaveTextContent("Discard your changes?");
    expect(
      within(discard).getByRole("button", { name: "Discard changes" }),
    ).toBeInTheDocument();
    await user.click(
      within(discard).getByRole("button", { name: "Keep editing" }),
    );
    expect(
      within(panel).queryByLabelText("Guidelines"),
    ).not.toBeInTheDocument();
    await viewRevision(user, panel, 1);
    await user.click(screen.getByRole("button", { name: "Load into form" }));
    await user.click(
      within(await screen.findByRole("alertdialog")).getByRole("button", {
        name: "Replace changes",
      }),
    );
    expect(await screen.findByLabelText("Guidelines")).toHaveValue("First");
    expect(
      within(panel).getByRole("tab", { name: "Settings" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(within(panel).getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("keeps the conflict banner when a save after loading conflicts", async () => {
    seedCurrent([revisionRow(1, "First", olderAt, ["guidelines"])]);
    server.use(
      http.put("/api/stations/:stationId/config", () =>
        HttpResponse.json(
          { error: { code: "revision_conflict", message: "changed" } },
          { status: 409 },
        ),
      ),
    );
    const { user, panel } = await configure();
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    await user.click(screen.getByRole("button", { name: "Load into form" }));
    await user.click(await screen.findByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This station was changed by someone else. Reload to see their version.",
    );
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("First");
  });

  it("disables load into form while a save is in flight", async () => {
    seedCurrent([revisionRow(1, "First", olderAt, ["guidelines"])]);
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.put("/api/stations/:stationId/config", async () => {
        await gate;
        return HttpResponse.json(config(4, "Current!", currentAt));
      }),
    );
    const { user, panel } = await configure();
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    await user.click(within(panel).getByRole("button", { name: "Save" }));
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    expect(
      screen.getByRole("button", { name: "Load into form" }),
    ).toBeDisabled();
    release();
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Load into form" }),
      ).toBeEnabled(),
    );
  });

  it("retries a failed history list without clearing the form", async () => {
    seed();
    db.configs = { "station-1": config(1, "Saved", currentAt) };
    let fail = true;
    server.use(
      http.get("/api/stations/:stationId/config/history", () => {
        if (fail) return HttpResponse.error();
        return HttpResponse.json({
          revisions: [
            {
              revision: 1,
              savedBy: ada,
              savedAt: olderAt,
              changed: ["guidelines"],
            },
          ],
        });
      }),
    );
    const { user, panel } = await configure();
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    await openHistory(user, panel);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    fail = false;
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("button", { name: "View revision 1" }),
    ).toBeInTheDocument();
    await user.click(within(panel).getByRole("tab", { name: "Settings" }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Saved!");
  });

  it("reports a failed revision and a revision that is gone", async () => {
    seed([revisionRow(1, "First", olderAt, ["guidelines"])]);
    db.configs = { "station-1": config(1, "Saved", currentAt) };
    let mode: "wait" | "fail" | "ok" | "missing" = "wait";
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get(
        "/api/stations/:stationId/config/history/:revision",
        async () => {
          if (mode === "wait") await gate;
          if (mode === "fail") return HttpResponse.error();
          if (mode === "missing") {
            return HttpResponse.json(
              { error: { code: "not_found", message: "revision not found" } },
              { status: 404 },
            );
          }
          return HttpResponse.json(config(1, "First", olderAt));
        },
      ),
    );
    const { user, panel, queryClient } = await configure();
    await user.type(within(panel).getByLabelText("Guidelines"), "!");
    await openHistory(user, panel);
    await viewRevision(user, panel, 1);
    expect(await screen.findByText("Loading revision…")).toBeInTheDocument();
    mode = "fail";
    release();
    let alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The server cannot be reached.");
    expect(
      within(alert).getByRole("button", { name: "Retry" }),
    ).toBeInTheDocument();
    expect(
      within(alert).getByRole("button", { name: "Back to history" }),
    ).toBeInTheDocument();
    mode = "ok";
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("First")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to history" }));
    mode = "missing";
    queryClient.removeQueries({
      queryKey: stationConfigRevisionKey("station-1", 1),
    });
    await viewRevision(user, panel, 1);
    alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("This revision is no longer available.");
    expect(
      within(alert).queryByRole("button", { name: "Retry" }),
    ).not.toBeInTheDocument();
    await user.click(
      within(alert).getByRole("button", { name: "Back to history" }),
    );
    expect(
      await screen.findByRole("button", { name: "View revision 1" }),
    ).toHaveFocus();
    await user.click(within(panel).getByRole("tab", { name: "Settings" }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(within(panel).getByLabelText("Guidelines")).toHaveValue("Saved!");
  });

  it("records a revision on each mock save, newest first", async () => {
    seed();
    const { user, panel } = await configure();
    const guidelines = within(panel).getByLabelText("Guidelines");
    await user.type(guidelines, "First");
    await user.click(within(panel).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(
        within(panel).getByRole("button", { name: "Save" }),
      ).toBeDisabled(),
    );
    await user.clear(guidelines);
    await user.type(guidelines, "Second");
    await user.click(within(panel).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(
        within(panel).getByRole("button", { name: "Save" }),
      ).toBeDisabled(),
    );
    await openHistory(user, panel);
    const items = within(
      await screen.findByRole("list", { name: "Configuration revisions" }),
    ).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent(`r2 ${ada}`);
    expect(items[0]).toHaveTextContent("Guidelines");
    expect(items[1]).toHaveTextContent("r1");
    expect(items[1]).toHaveTextContent("(first)");
  });

  it("rejects a bad revision read and drops history with the station", async () => {
    seed([revisionRow(1, "First", olderAt, ["guidelines"])]);
    const bad = await fetch("/api/stations/station-1/config/history/abc");
    expect(bad.status).toBe(400);
    expect(await bad.json()).toEqual({
      error: { code: "invalid_request", message: "invalid request" },
    });
    expect(
      (await fetch("/api/stations/station-1/config/history/1.5")).status,
    ).toBe(400);
    const unknown = await fetch("/api/stations/station-1/config/history/9");
    expect(unknown.status).toBe(404);
    expect(await unknown.json()).toEqual({
      error: { code: "not_found", message: "revision not found" },
    });
    const missing = await fetch("/api/stations/missing/config/history");
    expect(missing.status).toBe(404);
    expect(await missing.json()).toEqual({
      error: { code: "not_found", message: "station not found" },
    });
    const missingOne = await fetch("/api/stations/missing/config/history/1");
    expect(missingOne.status).toBe(404);
    expect(await missingOne.json()).toEqual({
      error: { code: "not_found", message: "station not found" },
    });
    db.authenticated = false;
    const signedOut = await fetch("/api/stations/station-1/config/history");
    expect(signedOut.status).toBe(401);
    expect(await signedOut.json()).toEqual({
      error: { code: "unauthenticated", message: "Sign in required" },
    });
    db.authenticated = true;
    const removed = await fetch("/api/stations/station-1", {
      method: "DELETE",
      headers: { "X-Requested-With": "assemble" },
    });
    expect(removed.status).toBe(204);
    expect(db.history["station-1"]).toBeUndefined();
  });
});
