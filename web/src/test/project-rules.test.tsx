import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import {
  projectRulesGuidance,
  projectRulesPlaceholder,
} from "@/components/project-rules-dialog";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { Project } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const projectId = "p1";

function project(
  id: string,
  name: string,
  description: string | null,
): Project {
  return { id, name, description, lineId: null, createdAt };
}

function seed(rules = "", revision = 0) {
  db.authenticated = true;
  db.projects = [project(projectId, "Goblinery", "Printable maps")];
  db.projectRules = { [projectId]: { rules, revision } };
}

async function openRules(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Rules" }));
  return screen.findByRole("dialog", { name: "Rules for Goblinery" });
}

describe("project rules", () => {
  it("shows a Rules button beside Edit and opens the rules dialog", async () => {
    seed();
    setViewportWidth(1280);
    const user = userEvent.setup();
    renderApp("/projects");

    const row = await screen.findByRole("listitem");
    const rules = within(row).getByRole("button", { name: "Rules" });
    const edit = within(row).getByRole("button", { name: "Edit" });
    expect(rules).toBeEnabled();
    expect(edit).toBeEnabled();
    expect(
      rules.compareDocumentPosition(edit) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    const dialog = await openRules(user);
    expect(dialog).toHaveTextContent(projectRulesGuidance);
    expect(within(dialog).getByLabelText("Rules")).toHaveValue("");
    expect(within(dialog).getByLabelText("Rules")).toHaveAttribute(
      "placeholder",
      projectRulesPlaceholder,
    );
    expect(within(dialog).getByText("0 of 10,000 characters")).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeDisabled();
  });

  it("stacks Rules and Edit under the project name on a phone viewport", async () => {
    seed();
    setViewportWidth(390);
    renderApp("/projects");

    const row = await screen.findByRole("listitem");
    expect(row.className).toContain("flex-col");
    expect(within(row).getByRole("button", { name: "Rules" })).toBeVisible();
    expect(within(row).getByRole("button", { name: "Edit" })).toBeVisible();
    const name = within(row).getByText("Goblinery");
    const rules = within(row).getByRole("button", { name: "Rules" });
    expect(
      name.compareDocumentPosition(rules) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("fills the viewport on a phone and keeps header, textarea, counter, and actions", async () => {
    seed("Keep maps printable.");
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);

    expect(dialog.className).toContain("h-dvh");
    expect(dialog.className).toContain("w-screen");
    expect(dialog.className).toContain("max-w-none");
    expect(dialog.className).toContain("rounded-none");
    expect(
      within(dialog).getByRole("heading", { name: "Rules for Goblinery" }),
    ).toBeVisible();
    expect(within(dialog).getByLabelText("Rules")).toBeVisible();
    expect(within(dialog).getByText("20 of 10,000 characters")).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }),
    ).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeVisible();
  });

  it("loads current rules, counts Unicode code points, and saves edits", async () => {
    seed("Keep maps printable.", 2);
    const bodies: unknown[] = [];
    const headers: string[] = [];
    server.use(
      http.put("/api/projects/:projectId/rules", async ({ request }) => {
        headers.push(request.headers.get(CSRF_HEADER) ?? "");
        bodies.push(await request.json());
        const saved = { rules: "Keep maps printable. 😀", revision: 3 };
        db.projectRules = { [projectId]: saved };
        return HttpResponse.json(saved);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    const field = within(dialog).getByLabelText("Rules");
    const save = within(dialog).getByRole("button", { name: "Save rules" });

    expect(field).toHaveValue("Keep maps printable.");
    expect(within(dialog).getByText("20 of 10,000 characters")).toBeVisible();
    expect(save).toBeDisabled();
    expect(field.getAttribute("aria-describedby") ?? "").toContain(
      within(dialog).getByText(projectRulesGuidance).id,
    );

    await user.click(field);
    await user.paste(" 😀");
    expect(within(dialog).getByText("22 of 10,000 characters")).toBeVisible();
    expect(save).toBeEnabled();
    await user.click(save);

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(headers).toEqual([CSRF_VALUE]);
    expect(bodies).toEqual([{ rules: "Keep maps printable. 😀", revision: 2 }]);
  });

  it("saves cleared rules as an empty string", async () => {
    seed("Keep maps printable.", 1);
    const bodies: unknown[] = [];
    server.use(
      http.put("/api/projects/:projectId/rules", async ({ request }) => {
        bodies.push(await request.json());
        const saved = { rules: "", revision: 2 };
        db.projectRules = { [projectId]: saved };
        return HttpResponse.json(saved);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.clear(within(dialog).getByLabelText("Rules"));
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeEnabled();
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(bodies).toEqual([{ rules: "", revision: 1 }]);
  });

  it("disables save when the text exceeds 10,000 code points", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    const field = within(dialog).getByLabelText("Rules");
    const save = within(dialog).getByRole("button", { name: "Save rules" });

    await user.click(field);
    await user.paste("😀".repeat(10_000));
    expect(
      within(dialog).getByText("10,000 of 10,000 characters"),
    ).toBeVisible();
    expect(save).toBeEnabled();
    expect(field).not.toHaveAttribute("aria-invalid");

    await user.clear(field);
    await user.paste("😀".repeat(10_001));
    const counter = within(dialog).getByText("10,001 of 10,000 characters");
    expect(counter).toBeVisible();
    expect(counter.className).toContain("text-destructive");
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(save).toBeDisabled();
  });

  it("keeps unsaved text after a stale revision and loads their version", async () => {
    seed("Mine", 1);
    server.use(
      http.put("/api/projects/:projectId/rules", () => {
        db.projectRules = {
          [projectId]: { rules: "Theirs", revision: 2 },
        };
        return HttpResponse.json(
          {
            error: {
              code: "stale_revision",
              message: "rules were changed by someone else",
            },
          },
          { status: 409 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    const field = within(dialog).getByLabelText("Rules");
    await user.clear(field);
    await user.type(field, "Still mine");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );

    const banner = await within(dialog).findByRole("alert");
    expect(banner).toHaveTextContent(
      "Someone else saved newer rules in the meantime.",
    );
    expect(field).toHaveValue("Still mine");
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeDisabled();

    await user.click(
      within(dialog).getByRole("button", { name: "Load their version" }),
    );
    await waitFor(() => expect(field).toHaveValue("Theirs"));
    expect(
      within(dialog).queryByText(
        "Someone else saved newer rules in the meantime.",
      ),
    ).not.toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeDisabled();

    await user.type(field, " again");
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeEnabled();
  });

  it("asks before discarding unsaved text from Cancel, Close, and Escape", async () => {
    seed("Keep maps printable.", 1);
    const user = userEvent.setup();
    renderApp("/projects");
    let dialog = await openRules(user);
    await user.type(within(dialog).getByLabelText("Rules"), " extra");

    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    let confirm = await screen.findByRole("alertdialog", {
      name: "Discard unsaved rules?",
    });
    await user.click(
      within(confirm).getByRole("button", { name: "Keep editing" }),
    );
    expect(
      screen.getByRole("dialog", { name: "Rules for Goblinery" }),
    ).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Keep maps printable. extra",
    );

    await user.click(within(dialog).getByRole("button", { name: "Close" }));
    confirm = await screen.findByRole("alertdialog", {
      name: "Discard unsaved rules?",
    });
    await user.click(within(confirm).getByRole("button", { name: "Discard" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    dialog = await openRules(user);
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Keep maps printable.",
    );
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();

    dialog = await openRules(user);
    await user.type(within(dialog).getByLabelText("Rules"), "!");
    await user.keyboard("{Escape}");
    confirm = await screen.findByRole("alertdialog", {
      name: "Discard unsaved rules?",
    });
    await user.click(
      within(confirm).getByRole("button", { name: "Keep editing" }),
    );
    expect(
      screen.getByRole("dialog", { name: "Rules for Goblinery" }),
    ).toBeInTheDocument();
  });

  it("asks before discarding unsaved text after a backdrop click", async () => {
    seed("Keep maps printable.", 1);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.type(within(dialog).getByLabelText("Rules"), " extra");
    const overlay = document.querySelector("[data-slot='dialog-overlay']");
    if (!(overlay instanceof HTMLElement)) throw new Error("missing overlay");
    await user.click(overlay);

    const confirm = await screen.findByRole("alertdialog", {
      name: "Discard unsaved rules?",
    });
    await user.click(within(confirm).getByRole("button", { name: "Discard" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("retries a failed rules load and keeps the dialog open", async () => {
    seed();
    let calls = 0;
    server.use(
      http.get("/api/projects/:projectId/rules", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "internal error" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ rules: "Loaded later", revision: 1 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "internal error",
    );
    expect(within(dialog).queryByLabelText("Rules")).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "Try again" }));
    expect(await within(dialog).findByLabelText("Rules")).toHaveValue(
      "Loaded later",
    );
    expect(calls).toBe(2);
  });

  it("shows a load error after a network failure", async () => {
    seed();
    server.use(
      http.get("/api/projects/:projectId/rules", () => HttpResponse.error()),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not load the rules.",
    );
    expect(
      within(dialog).getByRole("button", { name: "Try again" }),
    ).toBeEnabled();
  });

  it("keeps typed rules after a save failure and retries", async () => {
    seed("Keep maps printable.", 1);
    let calls = 0;
    server.use(
      http.put("/api/projects/:projectId/rules", async ({ request }) => {
        calls += 1;
        if (calls === 1) return HttpResponse.error();
        const body = (await request.json()) as { rules: string };
        const saved = { rules: body.rules, revision: 2 };
        db.projectRules = { [projectId]: saved };
        return HttpResponse.json(saved);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    const field = within(dialog).getByLabelText("Rules");
    await user.type(field, " now");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Could not save the rules.",
    );
    expect(field).toHaveValue("Keep maps printable. now");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(calls).toBe(2);
  });

  it("keeps typed rules after a 400 save response", async () => {
    seed("Keep maps printable.", 1);
    server.use(
      http.put("/api/projects/:projectId/rules", () =>
        HttpResponse.json(
          { error: { code: "invalid_request", message: "invalid request" } },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.type(within(dialog).getByLabelText("Rules"), " now");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "invalid request",
    );
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Keep maps printable. now",
    );
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeEnabled();
  });

  it("keeps typed rules after a 500 save response", async () => {
    seed("Keep maps printable.", 1);
    server.use(
      http.put("/api/projects/:projectId/rules", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "internal error" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.type(within(dialog).getByLabelText("Rules"), " now");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "internal error",
    );
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Keep maps printable. now",
    );
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeEnabled();
  });

  it("shows a loading status while rules are fetched", async () => {
    seed();
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/projects/:projectId/rules", async () => {
        await gate;
        return HttpResponse.json({ rules: "", revision: 0 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    try {
      await user.click(await screen.findByRole("button", { name: "Rules" }));
      const dialog = await screen.findByRole("dialog", {
        name: "Rules for Goblinery",
      });
      expect(within(dialog).getByText("Loading rules…")).toHaveAttribute(
        "role",
        "status",
      );
      expect(
        within(dialog).getByRole("button", { name: "Save rules" }),
      ).toBeDisabled();
      release();
      expect(await within(dialog).findByLabelText("Rules")).toHaveValue("");
    } finally {
      release();
    }
  });

  it("leaves project add and edit unchanged", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/projects");
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    const edit = await screen.findByRole("dialog", { name: "Edit project" });
    expect(within(edit).getByLabelText("Name")).toHaveValue("Goblinery");
    await user.click(within(edit).getByRole("button", { name: "Cancel" }));

    await user.click(screen.getByRole("button", { name: "Add project" }));
    expect(
      await screen.findByRole("dialog", { name: "Add project" }),
    ).toBeInTheDocument();
  });
});
