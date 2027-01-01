import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { Project } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";

function project(
  id: string,
  name: string,
  description: string | null,
): Project {
  return { id, name, description, lineId: null, createdAt };
}

function manyProjects(count: number): Project[] {
  return Array.from({ length: count }, (_, index) =>
    project(
      `00000000-0000-4000-8000-${String(index + 1).padStart(12, "0")}`,
      `Project ${String(index + 1).padStart(3, "0")}`,
      null,
    ),
  );
}

function nth<T>(items: T[], index: number): T {
  const item = items[index];
  if (item === undefined) throw new Error("missing item");
  return item;
}

async function openAdd(user: ReturnType<typeof userEvent.setup>) {
  await user.click(
    nth(await screen.findAllByRole("button", { name: "Add project" }), 0),
  );
  return screen.findByRole("dialog", { name: "Add project" });
}

describe("projects page", () => {
  it("shows Projects between Items and Settings and opens /projects", async () => {
    db.authenticated = true;
    setViewportWidth(390);
    const user = userEvent.setup();
    const { router } = renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Menu" }));
    const nav = await screen.findByRole("navigation", { name: "Primary" });
    expect(
      within(nav)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual(["Review", "Line", "Board", "Items", "Projects", "Settings"]);

    await user.click(within(nav).getByRole("link", { name: "Projects" }));

    expect(
      await screen.findByRole("heading", { name: "Projects" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/projects");
    await waitFor(() => expect(document.title).toBe("Projects · Assemble"));
  });

  it("sends an unauthenticated visit to /projects to sign-in", async () => {
    renderApp("/projects");

    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/projects",
    );
  });

  it("lists projects in API order with descriptions and Edit", async () => {
    db.authenticated = true;
    db.projects = [
      project("p1", "Goblinery", "Printable maps"),
      project("p2", "Groundwork", null),
    ];
    renderApp("/projects");

    expect(await screen.findByText("Goblinery")).toBeInTheDocument();
    const rows = screen.getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    const first = nth(rows, 0);
    const second = nth(rows, 1);
    expect(within(first).getByText("Goblinery")).toBeInTheDocument();
    expect(within(first).getByText("Printable maps")).toBeInTheDocument();
    expect(within(first).getByRole("button", { name: "Edit" })).toBeEnabled();
    expect(within(second).getByText("Groundwork")).toBeInTheDocument();
    expect(within(second).getByText("No description")).toBeInTheDocument();
    expect(within(second).getByRole("button", { name: "Edit" })).toBeEnabled();
  });

  it("renders project names and descriptions as plain text", async () => {
    db.authenticated = true;
    db.projects = [project("p1", "<b>Goblinery</b>", "<i>Printable maps</i>")];
    renderApp("/projects");

    expect(await screen.findByText("<b>Goblinery</b>")).toBeInTheDocument();
    expect(screen.getByText("<i>Printable maps</i>")).toBeInTheDocument();
    expect(document.querySelector("b")).toBeNull();
    expect(document.querySelector("i")).toBeNull();
  });

  it("shows a status message while projects are loading", async () => {
    db.authenticated = true;
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/projects", async () => {
        await gate;
        return HttpResponse.json({ projects: [] });
      }),
    );
    renderApp("/projects");
    try {
      expect(await screen.findByText("Loading projects…")).toHaveAttribute(
        "role",
        "status",
      );
      release();
      expect(
        await screen.findByText("No projects yet. Add the first one."),
      ).toBeInTheDocument();
    } finally {
      release();
    }
  });

  it("shows the empty state and an enabled Add project button", async () => {
    db.authenticated = true;
    renderApp("/projects");

    expect(
      await screen.findByText("No projects yet. Add the first one."),
    ).toBeInTheDocument();
    const addButtons = screen.getAllByRole("button", { name: "Add project" });
    expect(addButtons.length).toBeGreaterThan(0);
    for (const button of addButtons) {
      expect(button).toBeEnabled();
    }
  });

  it("retries GET /api/projects after a load failure", async () => {
    db.authenticated = true;
    let calls = 0;
    server.use(
      http.get("/api/projects", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({
          projects: [project("p1", "Goblinery", "Printable maps")],
        });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load projects.",
    );
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Goblinery")).toBeInTheDocument();
    expect(calls).toBe(2);
  });

  it("shows the load error after a network failure", async () => {
    db.authenticated = true;
    server.use(http.get("/api/projects", () => HttpResponse.error()));
    renderApp("/projects");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load projects.",
    );
    expect(screen.getByRole("button", { name: "Try again" })).toBeEnabled();
  });

  it("adds a project and closes the dialog", async () => {
    db.authenticated = true;
    const bodies: unknown[] = [];
    const headers: string[] = [];
    server.use(
      http.post("/api/projects", async ({ request }) => {
        headers.push(request.headers.get(CSRF_HEADER) ?? "");
        bodies.push(await request.json());
        const created = project("p-new", "Groundwork", null);
        db.projects = [created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork");
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    expect(headers).toEqual([CSRF_VALUE]);
    expect(bodies).toEqual([{ name: "Groundwork", description: null }]);
  });

  it("edits a project and clears the description", async () => {
    db.authenticated = true;
    db.projects = [project("p1", "Goblinery", "Printable maps")];
    const bodies: unknown[] = [];
    const headers: string[] = [];
    server.use(
      http.patch("/api/projects/:projectId", async ({ request, params }) => {
        headers.push(request.headers.get(CSRF_HEADER) ?? "");
        bodies.push(await request.json());
        const updated = project(String(params.projectId), "Goblinery", null);
        db.projects = [updated];
        return HttpResponse.json(updated);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Printable maps")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit project" });
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Goblinery");
    expect(within(dialog).getByLabelText("Description")).toHaveValue(
      "Printable maps",
    );
    await user.clear(within(dialog).getByLabelText("Description"));
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("No description")).toBeInTheDocument();
    expect(headers).toEqual([CSRF_VALUE]);
    expect(bodies).toEqual([{ name: "Goblinery", description: null }]);
  });

  it("disables submit for an empty name and over-limit fields", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    const submit = within(dialog).getByRole("button", { name: "Add project" });
    const name = within(dialog).getByLabelText("Name");
    const description = within(dialog).getByLabelText("Description");

    expect(submit).toBeDisabled();
    await user.type(name, "   ");
    expect(submit).toBeDisabled();

    await user.clear(name);
    await user.click(name);
    await user.paste("a".repeat(64));
    expect(submit).toBeEnabled();
    expect(
      within(dialog).queryByText("Name must be 64 characters or fewer."),
    ).not.toBeInTheDocument();

    await user.clear(name);
    await user.paste("a".repeat(65));
    expect(submit).toBeDisabled();
    expect(
      within(dialog).getByText("Name must be 64 characters or fewer."),
    ).toBeVisible();

    await user.clear(name);
    await user.paste("😀".repeat(64));
    expect(submit).toBeEnabled();
    await user.clear(name);
    await user.paste("😀".repeat(65));
    expect(submit).toBeDisabled();

    await user.clear(name);
    await user.paste("Groundwork");
    await user.click(description);
    await user.paste("b".repeat(500));
    expect(submit).toBeEnabled();
    await user.clear(description);
    await user.paste("b".repeat(501));
    expect(submit).toBeDisabled();
    expect(
      within(dialog).getByText("Description must be 500 characters or fewer."),
    ).toBeVisible();
  });

  it("disables Add at 100 projects and still allows Edit", async () => {
    db.authenticated = true;
    db.projects = manyProjects(100);
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Project 001")).toBeInTheDocument();

    const dialog = await openAdd(user);
    expect(
      within(dialog).getByText("100 projects is the maximum."),
    ).toBeVisible();
    await user.type(within(dialog).getByLabelText("Name"), "Overflow");
    expect(
      within(dialog).getByRole("button", { name: "Add project" }),
    ).toBeDisabled();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    await user.click(nth(screen.getAllByRole("button", { name: "Edit" }), 0));
    const edit = await screen.findByRole("dialog", { name: "Edit project" });
    const name = within(edit).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Renamed");
    expect(
      within(edit).getByRole("button", { name: "Save changes" }),
    ).toBeEnabled();
    await user.click(
      within(edit).getByRole("button", { name: "Save changes" }),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("Renamed")).toBeInTheDocument();
  });

  it("keeps the dialog open on a duplicate name", async () => {
    db.authenticated = true;
    db.projects = [project("p1", "Goblinery", "Printable maps")];
    server.use(
      http.post("/api/projects", () =>
        HttpResponse.json(
          { error: { code: "name_taken", message: "name taken" } },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "goblinery");
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );

    expect(
      await within(dialog).findByText(
        "A project with this name already exists.",
      ),
    ).toBeVisible();
    expect(within(dialog).getByLabelText("Name")).toHaveValue("goblinery");
    expect(within(dialog).getByLabelText("Name")).toHaveFocus();
    expect(
      screen.getByRole("dialog", { name: "Add project" }),
    ).toBeInTheDocument();
  });

  it("keeps the edit dialog open on a duplicate name", async () => {
    db.authenticated = true;
    db.projects = [
      project("p1", "Goblinery", "Printable maps"),
      project("p2", "Groundwork", null),
    ];
    server.use(
      http.patch("/api/projects/:projectId", () =>
        HttpResponse.json(
          { error: { code: "name_taken", message: "name taken" } },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    await user.click(nth(screen.getAllByRole("button", { name: "Edit" }), 1));
    const dialog = await screen.findByRole("dialog", { name: "Edit project" });
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "goblinery");
    await user.click(
      within(dialog).getByRole("button", { name: "Save changes" }),
    );

    expect(
      await within(dialog).findByText(
        "A project with this name already exists.",
      ),
    ).toBeVisible();
    expect(name).toHaveValue("goblinery");
  });

  it("keeps the dialog open after a save failure and retries", async () => {
    db.authenticated = true;
    let calls = 0;
    server.use(
      http.post("/api/projects", async ({ request }) => {
        calls += 1;
        if (calls === 1) return HttpResponse.error();
        const body = (await request.json()) as { name: string };
        const created = project("p-new", body.name, null);
        db.projects = [created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork");
    await user.type(
      within(dialog).getByLabelText("Description"),
      "Foundations",
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not save the project.",
    );
    expect(within(dialog).getByRole("alert")).toHaveFocus();
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Groundwork");
    expect(within(dialog).getByLabelText("Description")).toHaveValue(
      "Foundations",
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
    expect(calls).toBe(2);
  });

  it("keeps the dialog open after a 500 save response", async () => {
    db.authenticated = true;
    server.use(
      http.post("/api/projects", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork");
    await user.click(
      within(dialog).getByRole("button", { name: "Add project" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not save the project.",
    );
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Groundwork");
    expect(
      within(dialog).getByRole("button", { name: "Add project" }),
    ).toBeEnabled();
  });

  it("disables submit while a save is in flight", async () => {
    db.authenticated = true;
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post("/api/projects", async ({ request }) => {
        await gate;
        const body = (await request.json()) as { name: string };
        const created = project("p-new", body.name, null);
        db.projects = [created];
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openAdd(user);
    await user.type(within(dialog).getByLabelText("Name"), "Groundwork");
    const submit = within(dialog).getByRole("button", { name: "Add project" });
    const pending = user.click(submit);
    await waitFor(() => expect(submit).toBeDisabled());
    release();
    await pending;
    expect(await screen.findByText("Groundwork")).toBeInTheDocument();
  });
});
