import { screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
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

const now = "2026-12-11T20:00:00.000Z";
const old = "2026-12-10T09:30:00.000Z";
const mid = "2026-12-10T18:12:00.000Z";
const ada = "Ada Lovelace";
const down = "The server cannot be reached.";
const id = "station-1";
const revs = "Configuration revisions";

afterEach(() => toast.dismiss());

function cfg(
  n: number,
  text: string,
  at: string | null,
  extra: Partial<StationConfig> = {},
) {
  return {
    guidelines: text,
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier" as const,
    revision: n,
    updatedAt: at,
    ...extra,
  };
}

function row(
  n: number,
  text: string,
  at: string,
  changed: string[],
  by: string | null = ada,
  extra: Partial<StationConfig> = {},
) {
  return { savedBy: by, savedAt: at, changed, config: cfg(n, text, at, extra) };
}

function seed(rows: ReturnType<typeof row>[] = [], text = "", n = 0) {
  db.authenticated = true;
  db.stations = [
    { id, name: "Proposal", artifact: "proposal", position: 1, createdAt: now },
  ];
  db.history = { [id]: rows };
  if (n) db.configs = { [id]: cfg(n, text, n > 1 ? now : old) };
}

function hold() {
  let open = () => {};
  const wait = new Promise<void>((done) => {
    open = done;
  });
  return { wait, open: () => open() };
}

async function renderConfigureHistory(form = true) {
  const user = userEvent.setup();
  const app = renderApp("/line/station-1");
  await screen.findByRole("heading", { level: 1, name: "Proposal" });
  if (form) await screen.findByLabelText("Guidelines");
  return { user, qc: app.queryClient, close: app.unmount };
}

const box = () => screen.getByLabelText("Guidelines");
const btn = (name: string) => screen.getByRole("button", { name });
const tabEl = (name: string) => screen.getByRole("tab", { name });
const dialogText = () => document.body.textContent ?? "";

async function play(user: UserEvent, steps: string[]) {
  for (const raw of steps) {
    const [op, a = "", b = ""] = raw.split("|");
    if (op === "click") await user.click(btn(a));
    else if (op === "tab") await user.click(tabEl(a));
    else if (op === "type") await user.type(box(), a);
    else if (op === "keys") await user.keyboard(a);
    else if (op === "focus") tabEl(a).focus();
    else if (op === "value") expect(box()).toHaveValue(a);
    else if (op === "on") expect(btn(a)).toBeEnabled();
    else if (op === "off") expect(btn(a)).toBeDisabled();
    else if (op === "sel")
      expect(tabEl(a).getAttribute("aria-selected")).toBe(b);
    else if (op === "index") expect(tabEl(a).tabIndex).toBe(Number(b));
    else if (op === "text") expect(await screen.findByText(a)).toBeVisible();
    else if (op === "has") expect(dialogText().includes(a)).toBe(true);
    else if (op === "miss") expect(dialogText().includes(a)).toBe(false);
    else if (op === "alert") {
      expect((await screen.findByRole("alert")).textContent).toContain(a);
    } else if (op === "status")
      expect(screen.getByRole("status").textContent).toContain(a);
    else if (op === "none")
      expect(screen.queryByRole("list", { name: revs })).toBeNull();
    else if (op === "clear") await user.clear(box());
    else if (op === "hot") {
      await waitFor(() =>
        expect(screen.getByRole(a, { name: b })).toHaveFocus(),
      );
    }
  }
}

describe("configuration history", () => {
  it("WEB-CFG-08 renders tabs, keeps edits, and waits to show tabs", async () => {
    seed([], "Saved", 3);
    const ui = await renderConfigureHistory();
    await play(ui.user, [
      "sel|Settings|true",
      "index|Settings|0",
      "index|History|-1",
      "value|Saved",
      "type|!",
      "focus|Settings",
      "keys|{ArrowRight}",
      "sel|History|true",
      "text|No changes saved yet.",
      "none|list",
      "keys|{ArrowLeft}{End}{Home}",
      "sel|Settings|true",
      "value|Saved!",
      "on|Save",
    ]);
    ui.close();
    const held = hold();
    let mode = "wait";
    server.use(
      http.get("/api/stations/:id/config", async () => {
        if (mode === "wait") await held.wait;
        if (mode === "fail") return HttpResponse.error();
        return HttpResponse.json(cfg(0, "Loaded", null));
      }),
    );
    const next = await renderConfigureHistory(false);
    const named = { name: "Loading configuration" };
    expect(await screen.findByRole("status", named)).toBeVisible();
    expect(screen.queryByRole("tab")).toBeNull();
    mode = "fail";
    held.open();
    expect((await screen.findByRole("alert")).textContent).toContain(down);
    expect(screen.queryByRole("tab")).toBeNull();
    mode = "ok";
    await next.user.click(btn("Retry"));
    expect(tabEl("Settings").getAttribute("aria-selected")).toBe("true");
    expect(box()).toHaveValue("Loaded");
  });

  it("WEB-CFG-08 lists revisions after a loading status", async () => {
    seed();
    const held = hold();
    server.use(
      http.get("/api/stations/:id/config/history", async () => {
        await held.wait;
        return HttpResponse.json({
          revisions: [
            item(3, ada, now, ["guidelines", "nope", "inspector"]),
            item(2, null, mid, ["nope"]),
            item(1, ada, old, ["guidelines"]),
          ],
        });
      }),
    );
    const ui = await renderConfigureHistory();
    await play(ui.user, ["tab|History", "status|Loading history…"]);
    held.open();
    const items = within(
      await screen.findByRole("list", { name: revs }),
    ).getAllByRole("listitem");
    const clock = formatLastSaved;
    expect(items[0]?.textContent).toContain(`r3 ${ada} ${clock(now)}`);
    expect(items[0]?.textContent).toContain("Output guidelines, Review");
    expect(items[0]?.textContent).not.toContain("nope");
    expect(items[0]?.textContent).not.toContain("(first)");
    expect(
      within(items[0] as HTMLElement).getByRole("button", {
        name: "View revision 3",
      }),
    ).toBeVisible();
    expect(items[1]?.textContent).toContain(`Unknown user ${clock(mid)}`);
    expect(items[1]?.textContent).toContain("No section changes");
    expect(items[2]?.textContent).toContain(`r1 ${ada} ${clock(old)} (first)`);
    expect(items[2]?.textContent).toContain("Output guidelines");
  });

  it("WEB-CFG-08 shows a revision read-only and marks changed sections", async () => {
    const off = { enabled: false, instructions: "", blocksApproval: true };
    const on = {
      enabled: true,
      instructions: "Check the goal",
      blocksApproval: false,
    };
    seed([
      row(1, "", old, [], null, { inspector: off, sendBack: "none" }),
      row(3, "Write a goal", now, ["guidelines", "inspector"], ada, {
        builder: { instructions: "Draft it" },
        inspector: on,
      }),
    ]);
    const ui = await renderConfigureHistory();
    await play(ui.user, [
      "tab|History",
      "click|View revision 3",
      "hot|heading|Revision 3",
      `has|Saved by ${ada}, ${formatLastSaved(now)}`,
      "has|Write a goal",
      "has|Draft it",
      "has|Inspection is on",
      "has|Check the goal",
      "has|Findings inform only",
      "has|Any earlier station",
    ]);
    expect([mark("Output guidelines"), mark("Review")]).toEqual([true, true]);
    expect([mark("Worker"), mark("Send-back")]).toEqual([false, false]);
    expect(
      screen.getByRole("tabpanel").querySelector("textarea, input, select"),
    ).toBeNull();
    await play(ui.user, [
      "click|Back to history",
      "hot|button|View revision 3",
      "click|View revision 1",
      "text|Revision 1",
      `has|an unknown user, ${formatLastSaved(old)}`,
      "has|(empty)",
      "has|Inspection is off",
      "has|Findings block approval",
      "has|No send-back",
    ]);
    expect(screen.queryByText("Changed")).toBeNull();
    await play(ui.user, ["click|Back to history", "click|View revision 3"]);
    expect(await screen.findAllByText("Changed")).toHaveLength(2);
    ui.qc.setQueryData(stationConfigHistoryKey(id), { revisions: [] });
    await waitFor(() => expect(screen.queryByText("Changed")).toBeNull());
    expect(dialogText()).toContain("Write a goal");
    expect(dialogText()).toContain("Draft it");
  });

  it("WEB-CFG-09 loads, saves, and asks before replacing unsaved edits", async () => {
    seed([row(1, "First", old, ["guidelines"])], "Current", 3);
    const puts: { revision?: number; guidelines?: string }[] = [];
    server.events.on("request:start", ({ request }: { request: Request }) => {
      const path = new URL(request.url).pathname;
      if (request.method !== "PUT" || !path.endsWith("/config")) return;
      void request
        .clone()
        .json()
        .then((value) => puts.push(value as (typeof puts)[0]));
    });
    const ui = await renderConfigureHistory();
    await play(ui.user, [
      "tab|History",
      "click|View revision 1",
      "click|Load into form",
      "text|Revision 1 loaded. Review it, then save.",
      "sel|Settings|true",
      "value|First",
      "on|Save",
      `has|Last saved ${formatLastSaved(now)}`,
    ]);
    expect(puts).toHaveLength(0);
    await play(ui.user, ["click|Save", "text|Configuration saved"]);
    await waitFor(() => expect(puts[0]?.revision).toBe(3));
    expect(puts[0]?.guidelines).toBe("First");
    await play(ui.user, ["tab|History"]);
    const lines = within(
      await screen.findByRole("list", { name: revs }),
    ).getAllByRole("listitem");
    expect(lines[0]?.textContent).toContain("r4");
    expect(lines[1]?.textContent).toContain("r1");
    expect(lines[1]?.textContent).toContain("(first)");
    ui.close();
    server.resetHandlers();
    seed([row(1, "Same", old, ["guidelines"])], "Same", 3);
    let extra = 0;
    server.use(
      http.put("/api/stations/:id/config", () => {
        extra += 1;
        return HttpResponse.error();
      }),
    );
    const clean = await renderConfigureHistory();
    await play(clean.user, [
      "tab|History",
      "click|View revision 1",
      "click|Load into form",
      "value|Same",
      "off|Save",
      `has|Last saved ${formatLastSaved(now)}`,
    ]);
    expect(extra).toBe(0);
    clean.close();
    server.resetHandlers();
    seed([row(1, "First", old, ["guidelines"])], "Current", 3);
    const dirty = await renderConfigureHistory();
    await play(dirty.user, [
      "type|!",
      "tab|History",
      "click|View revision 1",
      "click|Load into form",
    ]);
    let ask = await screen.findByRole("alertdialog");
    expect(ask.textContent).toContain("Replace your unsaved changes?");
    await dirty.user.click(
      within(ask).getByRole("button", { name: "Keep editing" }),
    );
    expect(screen.getByRole("heading", { name: "Revision 1" })).toBeVisible();
    await play(dirty.user, ["tab|Settings", "value|Current!", "tab|History"]);
    await dirty.user.click(
      within(screen.getByRole("navigation", { name: "Breadcrumb" })).getByRole(
        "link",
        { name: "Line" },
      ),
    );
    ask = await screen.findByRole("alertdialog");
    expect(ask.textContent).toContain("Discard your changes?");
    expect(
      within(ask).getByRole("button", { name: "Discard changes" }),
    ).toBeVisible();
    await dirty.user.click(
      within(ask).getByRole("button", { name: "Keep editing" }),
    );
    await play(dirty.user, ["click|View revision 1", "click|Load into form"]);
    ask = await screen.findByRole("alertdialog");
    await dirty.user.click(
      within(ask).getByRole("button", { name: "Replace changes" }),
    );
    await play(dirty.user, ["value|First", "on|Save"]);
  });

  it("reports a conflict and disables load while saving", async () => {
    seed([row(1, "First", old, ["guidelines"])], "Current", 3);
    server.use(
      http.put("/api/stations/:id/config", () =>
        HttpResponse.json(
          { error: { code: "revision_conflict", message: "changed" } },
          { status: 409 },
        ),
      ),
    );
    const ui = await renderConfigureHistory();
    await play(ui.user, [
      "tab|History",
      "click|View revision 1",
      "click|Load into form",
      "click|Save",
      "alert|changed by someone else",
      "value|First",
    ]);
    ui.close();
    server.resetHandlers();
    seed([row(1, "First", old, ["guidelines"])], "Current", 3);
    const held = hold();
    server.use(
      http.put("/api/stations/:id/config", async () => {
        await held.wait;
        return HttpResponse.json(cfg(4, "x", now));
      }),
    );
    const busy = await renderConfigureHistory();
    await play(busy.user, [
      "type|!",
      "click|Save",
      "tab|History",
      "click|View revision 1",
    ]);
    const load = btn("Load into form");
    expect(load).toBeDisabled();
    held.open();
    await waitFor(() => expect(load).toBeEnabled());
  });

  it("retries list and revision failures without clearing the form", async () => {
    seed([], "Saved", 1);
    let fail = true;
    const one = {
      revision: 1,
      savedBy: ada,
      savedAt: old,
      changed: ["guidelines"],
    };
    server.use(
      http.get("/api/stations/:id/config/history", () =>
        fail ? HttpResponse.error() : HttpResponse.json({ revisions: [one] }),
      ),
    );
    const listed = await renderConfigureHistory();
    await play(listed.user, ["type|!", "tab|History"]);
    let alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(down);
    fail = false;
    await listed.user.click(
      within(alert).getByRole("button", { name: "Retry" }),
    );
    expect(
      await screen.findByRole("button", { name: "View revision 1" }),
    ).toBeVisible();
    await play(listed.user, ["tab|Settings", "value|Saved!"]);
    expect(screen.queryByRole("alert")).toBeNull();
    listed.close();
    server.resetHandlers();
    seed([row(1, "First", old, ["guidelines"])], "Saved", 1);
    const held = hold();
    let mode = "wait";
    server.use(
      http.get("/api/stations/:id/config/history/:revision", async () => {
        if (mode === "wait") await held.wait;
        if (mode === "fail") return HttpResponse.error();
        if (mode === "gone") return HttpResponse.json(gone, { status: 404 });
        return HttpResponse.json(cfg(1, "First", old));
      }),
    );
    const ui = await renderConfigureHistory();
    await play(ui.user, [
      "type|!",
      "tab|History",
      "click|View revision 1",
      "text|Loading revision…",
    ]);
    mode = "fail";
    held.open();
    alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(down);
    expect(within(alert).getByRole("button", { name: "Retry" })).toBeVisible();
    expect(
      within(alert).getByRole("button", { name: "Back to history" }),
    ).toBeVisible();
    mode = "ok";
    await ui.user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("First")).toBeVisible();
    await play(ui.user, ["click|Back to history"]);
    mode = "gone";
    ui.qc.removeQueries({ queryKey: stationConfigRevisionKey(id, 1) });
    await play(ui.user, ["click|View revision 1"]);
    alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("no longer available");
    expect(within(alert).queryByRole("button", { name: "Retry" })).toBeNull();
    await ui.user.click(
      within(alert).getByRole("button", { name: "Back to history" }),
    );
    expect(btn("View revision 1")).toHaveFocus();
    await play(ui.user, ["tab|Settings", "value|Saved!"]);
  });

  it("records two saves and rejects unknown history reads", async () => {
    seed();
    const ui = await renderConfigureHistory();
    await play(ui.user, ["type|First", "click|Save"]);
    await waitFor(() => expect(btn("Save")).toBeDisabled());
    await play(ui.user, ["clear", "type|Second", "click|Save"]);
    await waitFor(() => expect(btn("Save")).toBeDisabled());
    await play(ui.user, ["tab|History"]);
    const items = within(
      await screen.findByRole("list", { name: revs }),
    ).getAllByRole("listitem");
    expect(items[0]?.textContent).toContain(`r2 ${ada}`);
    expect(items[0]?.textContent).toContain("Output guidelines");
    expect(items[1]?.textContent).toContain(`r1`);
    expect(items[1]?.textContent).toContain("(first)");
    for (const [path, status, code, message] of reads) {
      const response = await fetch(path);
      const payload = (await response.json()) as {
        error: { code: string; message: string };
      };
      expect(response.status).toBe(status);
      expect(payload.error).toEqual({ code, message });
    }
    db.authenticated = false;
    expect((await fetch("/api/stations/station-1/config/history")).status).toBe(
      401,
    );
    db.authenticated = true;
    const removed = await fetch(`/api/stations/${id}`, {
      method: "DELETE",
      headers: { "X-Requested-With": "assemble" },
    });
    expect(removed.status).toBe(204);
    expect(db.history[id]).toBeUndefined();
  });
});

const gone = { error: { code: "not_found", message: "revision not found" } };
const reads = [
  [
    "/api/stations/station-1/config/history/abc",
    400,
    "invalid_request",
    "invalid request",
  ],
  [
    "/api/stations/station-1/config/history/1.5",
    400,
    "invalid_request",
    "invalid request",
  ],
  [
    "/api/stations/station-1/config/history/9",
    404,
    "not_found",
    "revision not found",
  ],
  [
    "/api/stations/missing/config/history",
    404,
    "not_found",
    "station not found",
  ],
  [
    "/api/stations/missing/config/history/1",
    404,
    "not_found",
    "station not found",
  ],
] as const;

function item(
  revision: number,
  savedBy: string | null,
  savedAt: string,
  changed: string[],
) {
  return { revision, savedBy, savedAt, changed };
}

function mark(name: string) {
  const region = screen.getByRole("region", { name });
  return Boolean(within(region).queryByText("Changed"));
}
