import { screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, describe, expect, it } from "vitest";
import { moveStation } from "@/lib/api/stations";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";
const aborts: AbortController[] = [];

afterEach(() => {
  toast.dismiss();
  for (const controller of aborts) controller.abort();
  aborts.length = 0;
});

function station(position: number, name: string, artifact: string): Station {
  return { id: `station-${position}`, name, artifact, position, createdAt };
}

function seed() {
  db.authenticated = true;
  db.stations = [
    station(1, "Input", "Input entry"),
    station(2, "Spec", "Spec page"),
    station(3, "Review", "Review notes"),
  ];
}

function cards() {
  return screen
    .getAllByRole("article", { hidden: true })
    .map((card) => card.textContent?.replace("⋯", "").replace("Configure", ""));
}

function problem(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function watchPatches() {
  const bodies: unknown[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  aborts.push(controller);
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      const path = new URL(request.url).pathname;
      if (request.method !== "PATCH" || !path.startsWith("/api/stations/")) {
        return;
      }
      pending.push(
        request
          .clone()
          .json()
          .then((body) => void bodies.push(body)),
      );
    },
    { signal: controller.signal },
  );
  return { bodies, flush: () => Promise.all(pending) };
}

async function pick(name: string, item: string) {
  const user = userEvent.setup();
  const button = `Actions for ${name}`;
  await user.click(await screen.findByRole("button", { name: button }));
  await user.click(await screen.findByRole("menuitem", { name: item }));
  return user;
}

async function pressRemove(user: UserEvent) {
  const dialog = await screen.findByRole("alertdialog");
  await user.click(
    within(dialog).getByRole("button", { name: "Remove station" }),
  );
}

describe("station card menu", () => {
  it("WEB-ROW-10 opens from the keyboard and disables moves at the ends", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/line");
    const spec = await screen.findByRole("button", {
      name: "Actions for Spec",
    });
    expect(spec).toHaveTextContent("⋯");
    spec.focus();
    await user.keyboard("{Enter}");
    const menu = await screen.findByRole("menu");
    const labels = [
      ...menu.querySelectorAll("[role='menuitem'], [role='separator']"),
    ];
    expect(labels.map((node) => node.textContent || "---")).toEqual([
      "Edit",
      "Move up",
      "Move down",
      "---",
      "Remove station",
    ]);
    await user.keyboard("{ArrowDown}{ArrowDown}");
    expect(
      within(menu).getByRole("menuitem", { name: "Move down" }),
    ).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(spec).toHaveFocus();
    await user.keyboard(" ");
    expect(await screen.findByRole("menu")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Actions for Input" }));
    expect(
      within(await screen.findByRole("menu")).getByRole("menuitem", {
        name: "Move up",
      }),
    ).toHaveAttribute("aria-disabled", "true");
    await user.keyboard("{Escape}");
    await user.click(
      screen.getByRole("button", { name: "Actions for Review" }),
    );
    expect(
      within(await screen.findByRole("menu")).getByRole("menuitem", {
        name: "Move down",
      }),
    ).toHaveAttribute("aria-disabled", "true");
  });

  it("edits changed fields only, ignores a no-op save, and reports edit errors", async () => {
    seed();
    const tracker = watchPatches();
    renderApp("/line");
    let user = await pick("Spec", "Edit");
    const dialog = await screen.findByRole("dialog", { name: "Edit station" });
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Spec");
    expect(within(dialog).getByLabelText("Position")).toHaveValue("2");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await tracker.flush();
    expect(tracker.bodies).toEqual([]);
    expect(screen.getByRole("article", { name: "Spec" })).toHaveFocus();

    user = await pick("Spec", "Edit");
    await user.clear(await screen.findByLabelText("Name"));
    await user.type(screen.getByLabelText("Name"), "Specification");
    await user.selectOptions(screen.getByLabelText("Position"), "1");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(
        screen.getByRole("article", { name: "Specification" }),
      ).toHaveFocus(),
    );
    expect(cards()[0]).toContain("1");
    expect(cards()[0]).toContain("Specification");
    await tracker.flush();
    expect(tracker.bodies).toEqual([{ name: "Specification", position: 1 }]);

    user = await pick("Specification", "Edit");
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(
      screen.getByRole("button", { name: "Actions for Specification" }),
    ).toHaveFocus();

    user = await pick("Review", "Edit");
    await user.clear(await screen.findByLabelText("Name"));
    await user.type(screen.getByLabelText("Name"), "input");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "A station with this name already exists.",
    );
    expect(screen.getByLabelText("Name")).toHaveValue("input");
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    server.use(
      http.patch("/api/stations/:stationId", () =>
        problem(400, "invalid_request", "name must be 1 to 64 characters"),
      ),
    );
    user = await pick("Input", "Edit");
    await user.clear(await screen.findByLabelText("Name"));
    await user.type(screen.getByLabelText("Name"), "S");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "name must be 1 to 64 characters",
    );
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    let reads = 0;
    server.use(
      http.get("/api/stations", () => {
        reads += 1;
        return HttpResponse.json({ stations: db.stations });
      }),
      http.patch("/api/stations/:stationId", () =>
        problem(404, "not_found", "station not found"),
      ),
    );
    const before = reads;
    user = await pick("Input", "Edit");
    await user.clear(await screen.findByLabelText("Name"));
    await user.type(screen.getByLabelText("Name"), "Draft");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(
      await screen.findByText("That station no longer exists."),
    ).toBeInTheDocument();
    await waitFor(() => expect(reads).toBeGreaterThan(before));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("WEB-ROW-10 moves a station down from the menu", async () => {
    seed();
    renderApp("/line");
    await pick("Input", "Move down");
    await waitFor(() =>
      expect(screen.getAllByRole("article")[1]).toHaveTextContent("Input"),
    );
    expect(screen.getByRole("article", { name: "Input" })).toHaveFocus();
  });

  it("moves optimistically, rolls back failures, and toasts a missing station", async () => {
    seed();
    const bodies: unknown[] = [];
    let release: (() => void) | undefined;
    server.use(
      http.patch("/api/stations/:stationId", async ({ params, request }) => {
        const body = (await request.json()) as { position: number };
        bodies.push(body);
        await new Promise<void>((resolve) => {
          release = resolve;
        });
        const id = String(params.stationId);
        db.stations = moveStation(
          { stations: db.stations },
          id,
          body.position,
        ).stations;
        return HttpResponse.json(db.stations.find((item) => item.id === id));
      }),
    );
    renderApp("/line");
    await pick("Spec", "Move down");
    await waitFor(() => expect(cards()[2]).toContain("Spec"));
    expect(bodies).toEqual([{ position: 3 }]);
    release?.();
    await waitFor(() =>
      expect(screen.getByRole("article", { name: "Spec" })).toHaveFocus(),
    );

    let fail: (() => void) | undefined;
    server.use(
      http.patch("/api/stations/:stationId", async () => {
        await new Promise<void>((resolve) => {
          fail = resolve;
        });
        return problem(500, "internal", "internal error");
      }),
    );
    await pick("Spec", "Move up");
    await waitFor(() => expect(cards()[1]).toContain("Spec"));
    fail?.();
    await waitFor(() => expect(cards()[2]).toContain("Spec"));
    expect(
      await screen.findByText("Could not move the station."),
    ).toBeInTheDocument();
  });

  it("cancels removal, removes a station, and focuses whatever remains", async () => {
    seed();
    let deletes = 0;
    server.use(
      http.delete("/api/stations/:stationId", () => {
        deletes += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");
    const card = await screen.findByRole("article", { name: "Spec" });
    await user.click(within(card).getByRole("button", { name: "Configure" }));
    await screen.findByRole("dialog", { name: "Configure: Spec" });
    await user.type(await screen.findByLabelText("Guidelines"), "Keep this");
    await user.click(screen.getByRole("button", { name: "Actions for Input" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Remove station" }),
    );
    expect(await screen.findByRole("alertdialog")).toHaveTextContent(
      'Remove station "Input"?',
    );
    await user.keyboard("{Escape}");
    expect(
      screen.getByRole("button", { name: "Actions for Input" }),
    ).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "Actions for Input" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Remove station" }),
    );
    await user.click(
      within(await screen.findByRole("alertdialog")).getByRole("button", {
        name: "Cancel",
      }),
    );
    expect(
      screen.getByRole("button", { name: "Actions for Input" }),
    ).toHaveFocus();
    expect(deletes).toBe(0);
    server.resetHandlers();

    await pressRemove(await pick("Spec", "Remove station"));
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Configure: Spec" }),
      ).not.toBeInTheDocument(),
    );
    expect(screen.queryByText("Discard your changes?")).not.toBeInTheDocument();
    expect(screen.getAllByRole("article")[0]).toHaveFocus();
    expect(
      screen.queryByRole("article", { name: "Spec" }),
    ).not.toBeInTheDocument();
  });

  it("keeps removal errors on screen and refetches a missing station", async () => {
    seed();
    server.use(
      http.delete("/api/stations/:stationId", () =>
        problem(409, "station_not_empty", "the station still has items"),
      ),
    );
    renderApp("/line");
    const user = await pick("Spec", "Remove station");
    await pressRemove(user);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Move or finish the items at this station first.",
    );
    expect(screen.getAllByRole("article", { hidden: true })).toHaveLength(3);
    let reads = 0;
    server.use(
      http.get("/api/stations", () => {
        reads += 1;
        return HttpResponse.json({ stations: db.stations });
      }),
      http.delete("/api/stations/:stationId", () =>
        problem(404, "not_found", "station not found"),
      ),
    );
    const before = reads;
    await pressRemove(user);
    expect(
      await screen.findByText("That station no longer exists."),
    ).toBeInTheDocument();
    await waitFor(() => expect(reads).toBeGreaterThan(before));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });
});
