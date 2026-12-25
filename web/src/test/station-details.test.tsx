import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import type { Station, StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const savedAt = "2026-12-11T20:00:00.000Z";
const wipErrorText = "Use a whole number from 1 to 99, or leave it empty.";
const historyNotice = "Artifact name and WIP limit are not in the history.";
const conflictText =
  "This station was changed by someone else. Reload to see their version.";
const aborts: AbortController[] = [];

afterEach(() => {
  for (const controller of aborts) controller.abort();
  aborts.length = 0;
});

function station(
  extra: Partial<Station> & Pick<Station, "id" | "name" | "artifact">,
): Station {
  return {
    position: 1,
    createdAt,
    wipLimit: null,
    ...extra,
  };
}

function defaultConfig(overrides: Partial<StationConfig> = {}): StationConfig {
  return {
    guidelines: "Saved guidelines",
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: 2,
    updatedAt: savedAt,
    ...overrides,
  };
}

function seed(
  row: Station = station({
    id: "station-1",
    name: "Proposal",
    artifact: "proposal",
    wipLimit: 3,
  }),
) {
  db.authenticated = true;
  db.stations = [row];
  db.configs = { [row.id]: defaultConfig() };
}

async function openStationPage(path = "/line/station-1") {
  const user = userEvent.setup();
  const app = renderApp(path);
  await screen.findByRole("heading", { level: 1, name: "Proposal" });
  await screen.findByLabelText("Guidelines");
  return { user, ...app };
}

function workerSection() {
  return screen.getByRole("region", { name: "1 Worker" });
}

function outputSection() {
  return screen.getByRole("region", { name: "2 Output" });
}

function artifactInput() {
  return within(outputSection()).getByLabelText("Artifact name");
}

function wipInput() {
  return within(workerSection()).getByLabelText(
    "Items at the same time (WIP limit)",
  );
}

function watchWrites() {
  const calls: { method: string; path: string; body: unknown }[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  aborts.push(controller);
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      const path = new URL(request.url).pathname;
      const stationWrite =
        (request.method === "PATCH" && /^\/api\/stations\/[^/]+$/.test(path)) ||
        (request.method === "PUT" && path.endsWith("/config"));
      if (!stationWrite) return;
      pending.push(
        request
          .clone()
          .json()
          .then((body) => {
            calls.push({ method: request.method, path, body });
          }),
      );
    },
    { signal: controller.signal },
  );
  return { calls, flush: () => Promise.all(pending) };
}

function problem(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

describe("station artifact and WIP limit", () => {
  it("WEB-STN-01 shows Artifact name and WIP limit inputs on the Settings tab", async () => {
    seed();
    await openStationPage();

    expect(wipInput()).toHaveValue("3");
    expect(artifactInput()).toHaveValue("proposal");
    expect(
      within(outputSection()).queryByText("Makes: proposal"),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Discard" })).toBeDisabled();
  });

  it("WEB-STN-01 leaves the WIP limit empty when the station has none", async () => {
    seed(
      station({
        id: "station-1",
        name: "Proposal",
        artifact: "proposal",
        wipLimit: null,
      }),
    );
    await openStationPage();
    expect(wipInput()).toHaveValue("");
  });

  it.each([
    { name: "empty", value: "", field: "artifact" as const },
    { name: "whitespace", value: "   ", field: "artifact" as const },
    {
      name: "65 characters",
      value: "a".repeat(65),
      field: "artifact" as const,
    },
    { name: "0", value: "0", field: "wip" as const },
    { name: "100", value: "100", field: "wip" as const },
    { name: "1.5", value: "1.5", field: "wip" as const },
    { name: "abc", value: "abc", field: "wip" as const },
  ])(
    "WEB-STN-02 rejects $name and sends neither PATCH nor PUT",
    async ({ value, field }) => {
      seed();
      const tracker = watchWrites();
      const { user } = await openStationPage();
      const input = field === "artifact" ? artifactInput() : wipInput();
      await user.clear(input);
      if (value !== "") await user.click(input);
      if (value !== "") await user.paste(value);
      await user.click(screen.getByRole("button", { name: "Save" }));

      expect(input).toHaveAttribute("aria-invalid", "true");
      const describedBy = input.getAttribute("aria-describedby");
      expect(describedBy).toBeTruthy();
      const error = document.getElementById(describedBy ?? "");
      expect(error).toBeInstanceOf(HTMLElement);
      expect(error).toHaveAttribute("role", "alert");
      if (field === "wip") {
        expect(error).toHaveTextContent(wipErrorText);
      } else {
        expect(error?.textContent?.length).toBeGreaterThan(0);
      }
      const label = screen.getByText(
        field === "artifact"
          ? "Artifact name"
          : "Items at the same time (WIP limit)",
      );
      expect(label.tagName).toBe("LABEL");
      expect(label).toHaveAttribute("for", input.id);
      await tracker.flush();
      expect(tracker.calls).toEqual([]);
    },
  );

  it.each([
    { name: "64 characters", artifact: "b".repeat(64), wip: "3" },
    { name: "WIP 1", artifact: "proposal", wip: "1" },
    { name: "WIP 99", artifact: "proposal", wip: "99" },
    { name: "empty WIP", artifact: "proposal", wip: "" },
  ])("WEB-STN-02 accepts $name", async ({ artifact, wip }) => {
    seed();
    const tracker = watchWrites();
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.click(artifactInput());
    await user.paste(artifact);
    await user.clear(wipInput());
    if (wip !== "") await user.type(wipInput(), wip);
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls.some((call) => call.method === "PATCH")).toBe(true);
    expect(db.stations[0]?.artifact).toBe(artifact);
    expect(db.stations[0]?.wipLimit).toBe(wip === "" ? null : Number(wip));
  });

  it("WEB-STN-03 marks the form dirty from either field and Discard restores both baselines", async () => {
    seed();
    const { user, router } = await openStationPage();

    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Discard" })).toBeEnabled();

    const dirtyUnload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(dirtyUnload);
    expect(dirtyUnload.defaultPrevented).toBe(true);

    await user.click(
      within(screen.getByRole("navigation", { name: "Breadcrumb" })).getByRole(
        "link",
        { name: "Line" },
      ),
    );
    const leave = await screen.findByRole("alertdialog");
    expect(leave).toHaveTextContent("Discard your changes?");
    expect(router.state.location.pathname).toBe("/line/station-1");
    await user.click(
      within(leave).getByRole("button", { name: "Keep editing" }),
    );

    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(artifactInput()).toHaveValue("proposal");
    expect(wipInput()).toHaveValue("3");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines",
    );
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    await user.clear(wipInput());
    await user.type(wipInput(), "8");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " extra",
    );
    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(wipInput()).toHaveValue("3");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines",
    );
  });

  it("WEB-STN-04 PATCHes only changed station details and PUTs only when config changed", async () => {
    seed();
    const tracker = watchWrites();
    const { user } = await openStationPage();

    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls).toEqual([
      {
        method: "PATCH",
        path: "/api/stations/station-1",
        body: { artifact: "proposal page" },
      },
    ]);

    tracker.calls.length = 0;
    await user.clear(wipInput());
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls).toEqual([
      {
        method: "PATCH",
        path: "/api/stations/station-1",
        body: { wipLimit: null },
      },
    ]);

    tracker.calls.length = 0;
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " more",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls.map((call) => call.method)).toEqual(["PUT"]);
    expect(tracker.calls[0]?.path).toBe("/api/stations/station-1/config");

    tracker.calls.length = 0;
    await user.type(wipInput(), "4");
    await user.type(within(outputSection()).getByLabelText("Guidelines"), "!");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls.map((call) => call.method).sort()).toEqual([
      "PATCH",
      "PUT",
    ]);
    expect(tracker.calls.find((call) => call.method === "PATCH")?.body).toEqual(
      { wipLimit: 4 },
    );
  });

  it("WEB-STN-05 keeps the failed part dirty when PATCH succeeds and PUT returns 500", async () => {
    seed();
    let putFails = true;
    server.use(
      http.put("/api/stations/:stationId/config", async ({ request }) => {
        if (putFails) {
          return problem(500, "internal", "save failed");
        }
        const body = (await request.json()) as StationConfig;
        return HttpResponse.json({
          ...body,
          revision: body.revision + 1,
          updatedAt: "2026-12-11T21:30:00.000Z",
        });
      }),
    );
    const tracker = watchWrites();
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " typed",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent?.toLowerCase()).toContain("configuration");
    expect(artifactInput()).toHaveValue("proposal page");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines typed",
    );
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(db.stations[0]?.artifact).toBe("proposal page");

    tracker.calls.length = 0;
    putFails = false;
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls.map((call) => call.method)).toEqual(["PUT"]);
  });

  it("WEB-STN-05 keeps the failed part dirty when PUT succeeds and PATCH returns 500", async () => {
    seed();
    let patchFails = true;
    server.use(
      http.patch("/api/stations/:stationId", async ({ request }) => {
        if (patchFails) {
          return problem(500, "internal", "save failed");
        }
        const body = (await request.json()) as { artifact?: string };
        const current = db.stations[0];
        if (!current) return problem(404, "not_found", "station not found");
        const saved = {
          ...current,
          artifact: body.artifact ?? current.artifact,
        };
        db.stations = [saved];
        return HttpResponse.json(saved);
      }),
    );
    const tracker = watchWrites();
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " typed",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent?.toLowerCase()).toContain("station details");
    expect(artifactInput()).toHaveValue("proposal page");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines typed",
    );
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(screen.getByText(/Last saved/)).toBeInTheDocument();

    tracker.calls.length = 0;
    patchFails = false;
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls.map((call) => call.method)).toEqual(["PATCH"]);
  });

  it("WEB-STN-05 names the failed part after a network error on one request", async () => {
    seed();
    server.use(
      http.patch("/api/stations/:stationId", () => HttpResponse.error()),
    );
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " typed",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent?.toLowerCase()).toContain("station details");
    expect(artifactInput()).toHaveValue("proposal page");
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("WEB-STN-06 keeps saved station details and shows the conflict alert when PUT returns 409", async () => {
    seed();
    server.use(
      http.put("/api/stations/:stationId/config", () =>
        problem(409, "revision_conflict", "changed"),
      ),
    );
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.clear(wipInput());
    await user.type(wipInput(), "7");
    await user.type(
      within(outputSection()).getByLabelText("Guidelines"),
      " typed",
    );
    await user.click(screen.getByRole("button", { name: "Save" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(conflictText);
    expect(
      within(alert).getByRole("button", { name: "Reload" }),
    ).toBeInTheDocument();
    expect(artifactInput()).toHaveValue("proposal page");
    expect(wipInput()).toHaveValue("7");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines typed",
    );
    expect(db.stations[0]?.artifact).toBe("proposal page");
    expect(db.stations[0]?.wipLimit).toBe(7);

    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(artifactInput()).toHaveValue("proposal page");
    expect(wipInput()).toHaveValue("7");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Saved guidelines",
    );
  });

  it("WEB-STN-07 saves station details without a revision check and leaves Last saved unchanged", async () => {
    seed();
    const tracker = watchWrites();
    const { user } = await openStationPage();
    const lastSaved = `Last saved ${formatLastSaved(savedAt)}`;
    expect(screen.getByText(lastSaved)).toBeInTheDocument();

    await user.clear(artifactInput());
    await user.type(artifactInput(), "proposal page");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    await tracker.flush();
    expect(tracker.calls).toHaveLength(1);
    expect(tracker.calls[0]?.method).toBe("PATCH");
    expect(tracker.calls[0]?.body).toEqual({ artifact: "proposal page" });
    expect(tracker.calls[0]?.body).not.toHaveProperty("revision");
    expect(screen.getByText(lastSaved)).toBeInTheDocument();
    expect(db.configs["station-1"]?.revision).toBe(2);
  });

  it("WEB-STN-08 shows the history notice and loading a revision leaves station details intact", async () => {
    seed();
    db.history = {
      "station-1": [
        {
          savedBy: "Ada Lovelace",
          savedAt,
          changed: ["guidelines"],
          config: defaultConfig({
            guidelines: "Earlier guidelines",
            revision: 1,
            updatedAt: "2026-12-10T09:30:00.000Z",
          }),
        },
      ],
    };
    const { user } = await openStationPage();
    await user.clear(artifactInput());
    await user.type(artifactInput(), "typed artifact");
    await user.clear(wipInput());
    await user.type(wipInput(), "9");

    await user.click(screen.getByRole("tab", { name: "History" }));
    expect(await screen.findByText(historyNotice)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "View revision 1" }));
    await user.click(screen.getByRole("button", { name: "Load into form" }));
    const replace = await screen.findByRole("alertdialog");
    await user.click(
      within(replace).getByRole("button", { name: "Replace changes" }),
    );

    expect(artifactInput()).toHaveValue("typed artifact");
    expect(wipInput()).toHaveValue("9");
    expect(within(outputSection()).getByLabelText("Guidelines")).toHaveValue(
      "Earlier guidelines",
    );
  });

  it("WEB-STN-09 keeps Name, Artifact, Position, and WIP limit on the Edit station dialog", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/line");
    await user.click(
      await screen.findByRole("button", { name: "Actions for Proposal" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit station" });
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Proposal");
    expect(within(dialog).getByLabelText("Artifact")).toHaveValue("proposal");
    expect(within(dialog).getByLabelText("Position")).toHaveValue("1");
    expect(within(dialog).getByLabelText(/WIP limit/)).toHaveValue("3");

    await user.clear(within(dialog).getByLabelText("Name"));
    await user.type(within(dialog).getByLabelText("Name"), "Specification");
    await user.clear(within(dialog).getByLabelText("Artifact"));
    await user.type(within(dialog).getByLabelText("Artifact"), "spec page");
    await user.clear(within(dialog).getByLabelText(/WIP limit/));
    await user.type(within(dialog).getByLabelText(/WIP limit/), "5");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(db.stations[0]).toMatchObject({
      name: "Specification",
      artifact: "spec page",
      position: 1,
      wipLimit: 5,
    });
  });
});
