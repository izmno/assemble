import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { emptyLineNotice, projectLineHelp } from "@/components/project-dialog";
import type { Line, Project, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";

const mainLine: Line = { id: "line-main", name: "Main line", createdAt };
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};
const emptyLine: Line = {
  id: "line-empty",
  name: "Empty line",
  createdAt,
};

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return { id, name, artifact: name, position, lineId, createdAt };
}

function project(
  id: string,
  name: string,
  description: string | null,
  lineId: string | null,
): Project {
  return { id, name, description, lineId, createdAt };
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

function seedTwoLines() {
  db.authenticated = true;
  db.lines = [mainLine, groundLine];
  db.stations = [
    station("spec", "Spec", 1, mainLine.id),
    station("build", "Build", 1, groundLine.id),
  ];
  db.projects = [
    project("p-main", "Main project", "Core work", mainLine.id),
    project("p-ground", "Groundwork", "Foundations", groundLine.id),
  ];
}

async function openEdit(
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) {
  const row = (await screen.findByText(name)).closest("li");
  if (!row) throw new Error("missing project row");
  await user.click(within(row).getByRole("button", { name: "Edit" }));
  return screen.findByRole("dialog", { name: "Edit project" });
}

describe("project lines", () => {
  it("WEB-PRJ-01 shows each project's line as a link and lists every line in the dialog", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    const { router } = renderApp("/projects");

    const groundRow = (await screen.findByText("Groundwork")).closest("li");
    if (!groundRow) throw new Error("missing project row");
    const groundLink = await within(groundRow).findByRole("link", {
      name: "Groundwork line",
    });
    expect(groundLink).toHaveAttribute("href", `/line?line=${groundLine.id}`);

    const assembleRow = screen.getByText("Main project").closest("li");
    if (!assembleRow) throw new Error("missing project row");
    expect(
      await within(assembleRow).findByRole("link", { name: "Main line" }),
    ).toHaveAttribute("href", `/line?line=${mainLine.id}`);

    const dialog = await openEdit(user, "Groundwork");
    const line = within(dialog).getByLabelText("Line");
    expect(line).toHaveValue(groundLine.id);
    expect(
      [...(line as HTMLSelectElement).options].map((option) => option.text),
    ).toEqual(["Main line", "Groundwork line"]);

    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await user.click(groundLink);
    await waitFor(() => expect(router.state.location.pathname).toBe("/line"));
    expect(router.state.location.search).toEqual({ line: groundLine.id });
  });

  it("WEB-PRJ-01 defaults an unset project line to the first line", async () => {
    db.authenticated = true;
    db.lines = [mainLine, groundLine];
    db.stations = [station("spec", "Spec", 1, mainLine.id)];
    db.projects = [project("p-ground", "Groundwork", null, null)];
    const user = userEvent.setup();
    renderApp("/projects");

    const row = (await screen.findByText("Groundwork")).closest("li");
    if (!row) throw new Error("missing project row");
    expect(
      await within(row).findByRole("link", { name: "Main line" }),
    ).toHaveAttribute("href", `/line?line=${mainLine.id}`);

    const dialog = await openEdit(user, "Groundwork");
    expect(within(dialog).getByLabelText("Line")).toHaveValue(mainLine.id);
  });

  it("WEB-PRJ-01 hides the line name and selector when only one line exists", async () => {
    db.authenticated = true;
    db.lines = [mainLine];
    db.stations = [station("spec", "Spec", 1, mainLine.id)];
    db.projects = [project("p-ground", "Groundwork", "Foundations", null)];
    const user = userEvent.setup();
    renderApp("/projects");

    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Main line" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add project" }));
    const add = await screen.findByRole("dialog", { name: "Add project" });
    expect(within(add).queryByLabelText("Line")).not.toBeInTheDocument();
    await user.click(within(add).getByRole("button", { name: "Cancel" }));

    const dialog = await openEdit(user, "Groundwork");
    expect(within(dialog).queryByLabelText("Line")).not.toBeInTheDocument();
  });

  it("WEB-PRJ-01 defaults Add project to the first line and saves the chosen line", async () => {
    seedTwoLines();
    const bodies: unknown[] = [];
    server.use(
      http.post("/api/projects", async ({ request }) => {
        const body = await request.json();
        bodies.push(body);
        const created = project(
          "p-new",
          "Kiln",
          null,
          (body as { lineId?: string }).lineId ?? null,
        );
        db.projects = [...db.projects, created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add project" }));
    const dialog = await screen.findByRole("dialog", { name: "Add project" });
    const line = await within(dialog).findByLabelText("Line");
    expect(line).toHaveValue(mainLine.id);
    expect(
      [...(line as HTMLSelectElement).options].map((option) => option.text),
    ).toEqual(["Main line", "Groundwork line"]);

    await user.type(within(dialog).getByLabelText("Name"), "Kiln");
    await user.selectOptions(line, groundLine.id);
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    const row = (await screen.findByText("Kiln")).closest("li");
    if (!row) throw new Error("missing project row");
    expect(
      await within(row).findByRole("link", { name: "Groundwork line" }),
    ).toBeInTheDocument();
    expect(bodies).toEqual([
      { name: "Kiln", description: null, lineId: groundLine.id },
    ]);
    expect(document.getElementById("add-project")).toHaveFocus();
  });

  it("WEB-PRJ-02 shows the two line sentences and the empty-line notice", async () => {
    db.authenticated = true;
    db.lines = [mainLine, emptyLine];
    db.stations = [station("spec", "Spec", 1, mainLine.id)];
    db.projects = [
      project("p-ground", "Groundwork", "Foundations", mainLine.id),
    ];
    const user = userEvent.setup();
    renderApp("/projects");

    const dialog = await openEdit(user, "Groundwork");
    const line = await within(dialog).findByLabelText("Line");
    expect(within(dialog).getByText(projectLineHelp)).toBeVisible();
    expect(within(dialog).queryByText(emptyLineNotice)).not.toBeInTheDocument();

    await user.selectOptions(line, emptyLine.id);
    expect(within(dialog).getByText(projectLineHelp)).toBeVisible();
    expect(within(dialog).getByText(emptyLineNotice)).toBeVisible();
    expect(
      within(dialog).getByText(emptyLineNotice).compareDocumentPosition(line) &
        Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
  });

  it("WEB-PRJ-03 saves name and description when lines cannot load and leaves the line unchanged", async () => {
    seedTwoLines();
    server.use(
      http.get("/api/lines", () =>
        HttpResponse.json(
          { error: { code: "unavailable", message: "lines unavailable" } },
          { status: 503 },
        ),
      ),
    );
    const bodies: unknown[] = [];
    server.use(
      http.patch("/api/projects/:projectId", async ({ request, params }) => {
        const body = await request.json();
        bodies.push(body);
        const current = db.projects.find(
          (row) => row.id === String(params.projectId),
        );
        if (!current) {
          return HttpResponse.json(
            { error: { code: "not_found", message: "project not found" } },
            { status: 404 },
          );
        }
        const updated = {
          ...current,
          description: (body as { description: string | null }).description,
        };
        db.projects = db.projects.map((row) =>
          row.id === current.id ? updated : row,
        );
        return HttpResponse.json(updated);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Groundwork line" }),
    ).not.toBeInTheDocument();

    const dialog = await openEdit(user, "Groundwork");
    expect(
      await within(dialog).findByText(
        "Could not load lines. This project's line stays as it is.",
      ),
    ).toBeVisible();
    expect(within(dialog).getByLabelText("Name")).toBeEnabled();
    expect(within(dialog).getByLabelText("Description")).toBeEnabled();
    expect(within(dialog).queryByLabelText("Line")).not.toBeInTheDocument();

    await user.clear(within(dialog).getByLabelText("Description"));
    await user.type(
      within(dialog).getByLabelText("Description"),
      "Updated foundations",
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("Updated foundations")).toBeInTheDocument();
    expect(bodies).toEqual([
      { name: "Groundwork", description: "Updated foundations" },
    ]);
    expect(db.projects.find((row) => row.id === "p-ground")?.lineId).toBe(
      groundLine.id,
    );
  });

  it("WEB-PRJ-03 keeps the dialog open with the error reason when saving the line fails", async () => {
    seedTwoLines();
    server.use(
      http.patch("/api/projects/:projectId", () =>
        HttpResponse.json(
          {
            error: {
              code: "invalid_request",
              message: "That line cannot be used.",
            },
          },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openEdit(user, "Groundwork");
    const line = await within(dialog).findByLabelText("Line");
    await user.selectOptions(line, mainLine.id);
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );

    expect(
      await within(dialog).findByText("That line cannot be used."),
    ).toBeVisible();
    expect(within(dialog).getByRole("alert")).toHaveFocus();
    expect(
      screen.getByRole("dialog", { name: "Edit project" }),
    ).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Line")).toHaveValue(mainLine.id);
  });

  it("WEB-PRJ-04 keeps name, description, rules, and item assignments when only the name changes", async () => {
    seedTwoLines();
    db.items = [
      item("item-1", "Cut stone", {
        project: { id: "p-ground", name: "Groundwork" },
      }),
    ];
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();

    const row = screen.getByText("Groundwork").closest("li");
    if (!row) throw new Error("missing project row");
    expect(within(row).getByRole("button", { name: "Rules" })).toBeEnabled();

    const dialog = await openEdit(user, "Groundwork");
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Groundwork");
    expect(within(dialog).getByLabelText("Description")).toHaveValue(
      "Foundations",
    );
    await user.clear(within(dialog).getByLabelText("Name"));
    await user.type(within(dialog).getByLabelText("Name"), "Foundations work");
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("Foundations work")).toBeInTheDocument();
    expect(screen.getByText("Foundations")).toBeInTheDocument();
    expect(db.items[0]?.project).toEqual({
      id: "p-ground",
      name: "Groundwork",
    });
    expect(document.getElementById("edit-project-p-ground")).toHaveFocus();

    const renamed = screen.getByText("Foundations work").closest("li");
    if (!renamed) throw new Error("missing project row");
    await user.click(within(renamed).getByRole("button", { name: "Rules" }));
    expect(
      await screen.findByRole("dialog", { name: "Rules for Foundations work" }),
    ).toBeInTheDocument();
  });

  it("WEB-PRJ-01 resets the line choice when the dialog reopens", async () => {
    seedTwoLines();
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openEdit(user, "Groundwork");
    const line = await within(dialog).findByLabelText("Line");
    await user.selectOptions(line, mainLine.id);
    expect(line).toHaveValue(mainLine.id);
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    const again = await openEdit(user, "Groundwork");
    expect(await within(again).findByLabelText("Line")).toHaveValue(
      groundLine.id,
    );
  });

  it("WEB-PRJ-01 wraps a long line name on a phone", async () => {
    const longName = "n".repeat(64);
    db.authenticated = true;
    db.lines = [mainLine, { ...groundLine, name: longName }];
    db.stations = [station("spec", "Spec", 1, mainLine.id)];
    db.projects = [
      project("p-ground", "Groundwork", "Foundations", groundLine.id),
    ];
    setViewportWidth(390);
    renderApp("/projects");

    const link = await screen.findByRole("link", { name: longName });
    expect(link.className).toContain("break-words");
    expect(link.className).toContain("[overflow-wrap:anywhere]");
  });
});
