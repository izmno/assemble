import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const changeId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const stationA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const stationB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const created = "2026-12-01T00:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function seedInbox(stations: Station[]) {
  db.authenticated = true;
  db.stations = stations;
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId: null,
      status: "in_progress",
      statusChangedAt: created,
    },
  ];
}

describe("inbox take and start at", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  afterEach(() => {
    server.events.removeAllListeners();
  });

  it("opens the submit dialog from the first station's take action", async () => {
    seedInbox([
      station(specId, "Spec", 2),
      station(changeId, "Change proposal", 1),
    ]);
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);

    const take = await screen.findByRole("button", {
      name: "Write the Change proposal artifact",
    });
    expect(take).toBeEnabled();
    take.focus();
    expect(take).toHaveFocus();
    await user.keyboard("{Enter}");

    expect(
      await screen.findByRole("dialog", { name: "Submit artifact" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Submit artifact" }),
    ).not.toBeInTheDocument();
  });

  it("shows the first station and the decision bar after the take", async () => {
    seedInbox([
      station(changeId, "Change proposal", 1),
      station(specId, "Spec", 2),
    ]);
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", {
        name: "Write the Change proposal artifact",
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    await user.type(within(dialog).getByLabelText("Content"), "draft");
    await user.click(within(dialog).getByRole("button", { name: "Submit" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    const header = screen
      .getByRole("heading", { level: 1, name: "Rate-limit login" })
      .closest("header");
    expect(header).toHaveTextContent("Change proposal");
    expect(header).toHaveTextContent("Awaiting review");
    expect(
      await screen.findByRole("button", { name: "Request changes" }),
    ).toBeInTheDocument();
    expect(db.items[0]?.stationId).toBe(changeId);
    expect(db.artifacts[itemId]?.[0]?.version).toBe(1);
    expect(db.artifacts[itemId]?.[0]?.content).toBe("draft");
  });

  it("hides the take action and shows a hint when the line is empty", async () => {
    seedInbox([]);
    renderApp(`/items/${itemId}`);

    expect(
      await screen.findByText("Add a station on the Line first."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Write the .+ artifact/ }),
    ).not.toBeInTheDocument();
  });

  it("creates an item at the station chosen in Start at", async () => {
    db.authenticated = true;
    db.stations = [station(stationB, "B", 2), station(stationA, "A", 1)];
    const bodies: Array<Record<string, unknown>> = [];
    server.events.on("request:start", ({ request }) => {
      if (request.method !== "POST") return;
      if (new URL(request.url).pathname !== "/api/items") return;
      void request
        .clone()
        .json()
        .then((body) => {
          bodies.push(body as Record<string, unknown>);
        });
    });
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const startAt = await within(dialog).findByLabelText("Start at");
    expect(startAt).toHaveValue("inbox");
    startAt.focus();
    expect(startAt).toHaveFocus();
    await within(dialog).findByRole("option", { name: "B" });
    expect(
      within(startAt)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["Inbox", "A", "B"]);

    await user.type(within(dialog).getByLabelText("Title"), "Inbox draft");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]?.stationId ?? null).toBeNull();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add item" }));
    const again = await screen.findByRole("dialog", { name: "Add item" });
    const chosen = within(again).getByLabelText("Start at");
    expect(chosen).toHaveValue("inbox");
    await user.selectOptions(chosen, stationB);
    await user.type(within(again).getByLabelText("Title"), "Station draft");
    await user.click(within(again).getByRole("button", { name: "Add item" }));

    await waitFor(() => expect(bodies).toHaveLength(2));
    expect(bodies[1]?.stationId).toBe(stationB);
    expect(db.items.map((item) => item.stationId ?? null)).toEqual([
      stationB,
      null,
    ]);
  });

  it("keeps the draft when the take is rejected", async () => {
    seedInbox([
      station(changeId, "Change proposal", 1),
      station(specId, "Spec", 2),
    ]);
    server.use(
      http.post("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "no_stations",
              message: "the line has no stations",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", {
        name: "Write the Change proposal artifact",
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    await user.type(within(dialog).getByLabelText("Content"), "draft");
    await user.click(within(dialog).getByRole("button", { name: "Submit" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "the line has no stations",
    );
    expect(within(dialog).getByLabelText("Content")).toHaveValue("draft");
    expect(
      screen.getByRole("dialog", { name: "Submit artifact" }),
    ).toBeInTheDocument();
    expect(db.items[0]?.stationId ?? null).toBeNull();
  });
});
