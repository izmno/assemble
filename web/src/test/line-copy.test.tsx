import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Line, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";

const mainLine: Line = {
  id: "line-main",
  name: "Main line",
  createdAt,
};
const spareLine: Line = {
  id: "line-spare",
  name: "Spare line",
  createdAt,
};

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return {
    id,
    name,
    artifact: name,
    position,
    lineId,
    createdAt,
  };
}

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt,
    status: extra.status ?? "in_progress",
    statusChangedAt: createdAt,
    stationId: extra.stationId ?? null,
    ...extra,
  };
}

async function openAdd(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Line actions" }));
  const menu = await screen.findByRole("menu");
  await user.click(within(menu).getByRole("menuitem", { name: "Add a line" }));
  return screen.findByRole("dialog", { name: "Add a line" });
}

function stationNames() {
  return screen
    .getAllByRole("article")
    .map((card) => within(card).getByRole("heading", { level: 2 }).textContent);
}

describe("copy a line", () => {
  it("WEB-CPY-01 defaults to No stations and shows the copy source station count", async () => {
    db.authenticated = true;
    db.lines = [mainLine, spareLine];
    db.stations = [
      station("input", "Input", 1, mainLine.id),
      station("spec", "Spec", 2, mainLine.id),
      station("build", "Build", 3, mainLine.id),
      station("spare", "Spare", 1, spareLine.id),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    expect(
      within(dialog).getByRole("radio", { name: "No stations" }),
    ).toBeChecked();
    expect(
      within(dialog).getByRole("radio", { name: "A copy of" }),
    ).not.toBeChecked();
    const source = within(dialog).getByRole("combobox", {
      name: "Line to copy",
    });
    expect(source).toBeDisabled();
    expect(
      [...(source as HTMLSelectElement).options].map((option) => option.text),
    ).toEqual(["Main line", "Spare line"]);
    expect(
      within(dialog).queryByText(/stations with their settings and agents/),
    ).not.toBeInTheDocument();

    await user.click(within(dialog).getByRole("radio", { name: "A copy of" }));
    expect(source).toBeEnabled();
    expect(
      await within(dialog).findByText(
        "3 stations with their settings and agents. Items are not copied.",
      ),
    ).toBeVisible();

    await user.selectOptions(source, spareLine.id);
    expect(
      await within(dialog).findByText(
        "1 station with its settings and agents. Items are not copied.",
      ),
    ).toBeVisible();
  });

  it("WEB-CPY-01 resets Start with when the dialog is opened again", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    const user = userEvent.setup();
    renderApp("/line");

    const first = await openAdd(user);
    await user.click(within(first).getByRole("radio", { name: "A copy of" }));
    await user.type(within(first).getByLabelText("Name"), "Groundwork line");
    await user.click(within(first).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    const second = await openAdd(user);
    expect(within(second).getByLabelText("Name")).toHaveValue("");
    expect(
      within(second).getByRole("radio", { name: "No stations" }),
    ).toBeChecked();
    expect(
      within(second).getByRole("combobox", { name: "Line to copy" }),
    ).toBeDisabled();
  });

  it("WEB-CPY-02 copies stations onto the new line and omits copyFrom for No stations", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [
      station("input", "Input", 1, mainLine.id),
      station("spec", "Spec", 2, mainLine.id),
      station("build", "Build", 3, mainLine.id),
    ];
    db.items = [item("work", "Main work", { stationId: "input" })];
    const bodies: unknown[] = [];
    server.use(
      http.post("/api/lines", async ({ request }) => {
        const body = await request.json();
        bodies.push(body);
        const parsed = body as { name: string; copyFrom?: string };
        const created: Line = {
          id: parsed.copyFrom ? "line-copy" : "line-empty",
          name: parsed.name,
          createdAt,
        };
        db.lines = [...db.lines, created];
        if (parsed.copyFrom) {
          db.stations = [
            ...db.stations,
            station("copy-input", "Input", 1, created.id),
            station("copy-spec", "Spec", 2, created.id),
            station("copy-build", "Build", 3, created.id),
          ];
        }
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    await user.click(within(dialog).getByRole("radio", { name: "A copy of" }));
    await user.selectOptions(
      within(dialog).getByRole("combobox", { name: "Line to copy" }),
      mainLine.id,
    );
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(
      await screen.findByRole("button", { name: "Lines" }),
    ).toHaveTextContent("Groundwork line");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    expect(stationNames()).toEqual(["Input", "Spec", "Build"]);
    expect(
      await screen.findByText(
        "Input: 0 building, 0 changes requested, 0 awaiting review",
      ),
    ).toBeInTheDocument();
    expect(bodies).toEqual([
      { name: "Groundwork line", copyFrom: mainLine.id },
    ]);
    expect(db.items.map((row) => row.stationId)).toEqual(["input"]);
    expect(
      db.stations.filter((row) => row.lineId === mainLine.id),
    ).toHaveLength(3);

    await user.click(screen.getByRole("button", { name: "Lines" }));
    await user.click(screen.getByRole("menuitemradio", { name: "Main line" }));
    expect(
      await screen.findByText(
        "Input: 1 building, 0 changes requested, 0 awaiting review",
      ),
    ).toBeInTheDocument();

    const empty = await openAdd(user);
    await user.type(within(empty).getByLabelText("Name"), "Empty line");
    await user.click(within(empty).getByRole("button", { name: "Add line" }));
    expect(await screen.findByText(/No stations yet/)).toBeInTheDocument();
    expect(bodies[1]).toEqual({ name: "Empty line" });
    expect(bodies[1]).not.toHaveProperty("copyFrom");
  });

  it("WEB-CPY-03 keeps the dialog open with the copy choice and error reason", async () => {
    db.authenticated = true;
    db.lines = [mainLine, spareLine];
    db.stations = [
      station("input", "Input", 1, mainLine.id),
      station("spec", "Spec", 2, mainLine.id),
      station("build", "Build", 3, mainLine.id),
    ];
    server.use(
      http.post("/api/lines", () =>
        HttpResponse.json(
          {
            error: {
              code: "invalid_request",
              message: "source line not found",
            },
          },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    await user.click(within(dialog).getByRole("radio", { name: "A copy of" }));
    await user.selectOptions(
      within(dialog).getByRole("combobox", { name: "Line to copy" }),
      mainLine.id,
    );
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent("source line not found");
    expect(alert).toHaveFocus();
    expect(within(dialog).getByLabelText("Name")).toHaveValue(
      "Groundwork line",
    );
    expect(
      within(dialog).getByRole("radio", { name: "A copy of" }),
    ).toBeChecked();
    expect(
      within(dialog).getByRole("combobox", { name: "Line to copy" }),
    ).toHaveValue(mainLine.id);
    expect(
      screen.getByRole("dialog", { name: "Add a line" }),
    ).toBeInTheDocument();
    expect(db.lines).toHaveLength(2);
  });

  it("WEB-CPY-03 keeps the copy choice when the server is unavailable", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("input", "Input", 1, mainLine.id)];
    server.use(
      http.post("/api/lines", () =>
        HttpResponse.json(
          {
            error: {
              code: "unavailable",
              message: "The line could not be added.",
            },
          },
          { status: 503 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/line");

    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork line");
    await user.click(within(dialog).getByRole("radio", { name: "A copy of" }));
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "The line could not be added.",
    );
    expect(within(dialog).getByLabelText("Name")).toHaveValue(
      "Groundwork line",
    );
    expect(
      within(dialog).getByRole("radio", { name: "A copy of" }),
    ).toBeChecked();
    expect(
      within(dialog).getByRole("combobox", { name: "Line to copy" }),
    ).toHaveValue(mainLine.id);
  });

  it("WEB-CPY-04 keeps name validation and leaves existing lines unchanged", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [
      station("input", "Input", 1, mainLine.id),
      station("spec", "Spec", 2, mainLine.id),
    ];
    let posts = 0;
    server.use(
      http.post("/api/lines", () => {
        posts += 1;
        return HttpResponse.json(
          { id: "line-new", name: "Nope", createdAt },
          { status: 201 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Input" }),
    ).toBeInTheDocument();
    const dialog = await openAdd(user);
    expect(
      within(dialog).getByRole("button", { name: "Add line" }),
    ).toBeDisabled();
    await user.click(within(dialog).getByRole("button", { name: "Add line" }));
    expect(posts).toBe(0);
    expect(within(dialog).getByLabelText("Name")).toHaveValue("");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    expect(db.lines).toEqual([mainLine]);
    expect(db.stations.map((row) => row.name)).toEqual(["Input", "Spec"]);
    expect(stationNames()).toEqual(["Input", "Spec"]);
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Line actions" }),
      ).toHaveFocus(),
    );
  });
});
