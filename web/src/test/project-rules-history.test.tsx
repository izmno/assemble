import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Project } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const projectId = "p1";
const newerAt = "2026-12-11T20:00:00.000Z";
const olderAt = "2026-12-10T09:30:00.000Z";

function project(
  id: string,
  name: string,
  description: string | null,
): Project {
  return { id, name, description, createdAt };
}

function seed(
  rules = "",
  revision = 0,
  history: {
    revision: number;
    savedBy: string | null;
    savedAt: string;
    rules: string;
  }[] = [],
) {
  db.authenticated = true;
  db.projects = [project(projectId, "Goblinery", "Printable maps")];
  db.projectRules = { [projectId]: { rules, revision } };
  db.projectRulesHistory = { [projectId]: history };
}

async function openRules(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Rules" }));
  const dialog = await screen.findByRole("dialog", {
    name: "Rules for Goblinery",
  });
  await within(dialog).findByRole("tab", { name: "Rules" });
  return dialog;
}

describe("project rules history", () => {
  it("WEB-RUL-01 opens on Rules with a History tab", async () => {
    seed("Keep maps printable.", 1);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);

    const rulesTab = within(dialog).getByRole("tab", { name: "Rules" });
    const historyTab = within(dialog).getByRole("tab", { name: "History" });
    expect(rulesTab).toBeVisible();
    expect(historyTab).toBeVisible();
    expect(rulesTab).toHaveAttribute("aria-selected", "true");
    expect(historyTab).toHaveAttribute("aria-selected", "false");
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Keep maps printable.",
    );

    rulesTab.focus();
    await user.keyboard("{ArrowRight}");
    expect(historyTab).toHaveAttribute("aria-selected", "true");
    expect(historyTab).toHaveFocus();
    await user.keyboard("{ArrowLeft}");
    expect(rulesTab).toHaveAttribute("aria-selected", "true");
    expect(rulesTab).toHaveFocus();
  });

  it("WEB-RUL-02 lists saved revisions newest first", async () => {
    seed("Second", 2, [
      {
        revision: 1,
        savedBy: null,
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
      {
        revision: 2,
        savedBy: "Simon",
        savedAt: newerAt,
        rules: "Second",
      },
    ]);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.click(within(dialog).getByRole("tab", { name: "History" }));

    const items = within(
      await within(dialog).findByRole("list", { name: "Rules revisions" }),
    ).getAllByRole("listitem");
    expect(items).toHaveLength(2);
    expect(items[0]?.textContent).toContain("r2");
    expect(items[0]?.textContent).toContain("Simon");
    expect(items[0]?.textContent).toContain(formatLastSaved(newerAt));
    expect(
      within(items[0] as HTMLElement).getByRole("button", { name: "View" }),
    ).toBeVisible();
    expect(items[1]?.textContent).toContain("r1");
    expect(items[1]?.textContent).toContain("Unknown user");
    expect(items[1]?.textContent).toContain(formatLastSaved(olderAt));
    expect(
      within(items[1] as HTMLElement).getByRole("button", { name: "View" }),
    ).toBeVisible();
  });

  it("WEB-RUL-03 shows the empty history state", async () => {
    seed();
    server.use(
      http.get("/api/projects/:projectId/rules/history", () =>
        HttpResponse.json({ revisions: [] }),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.click(within(dialog).getByRole("tab", { name: "History" }));

    expect(
      await within(dialog).findByText("No changes saved yet."),
    ).toBeVisible();
  });

  it("WEB-RUL-04 views an earlier revision read-only", async () => {
    seed("Second", 2, [
      {
        revision: 1,
        savedBy: null,
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
      {
        revision: 2,
        savedBy: "Simon",
        savedAt: newerAt,
        rules: "Second",
      },
    ]);
    server.use(
      http.get("/api/projects/:projectId/rules/history/:revision", () =>
        HttpResponse.json({
          rules: "Components: maps, printer.",
          revision: 1,
        }),
      ),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    const items = within(
      await within(dialog).findByRole("list", { name: "Rules revisions" }),
    ).getAllByRole("listitem");
    await user.click(
      within(items[1] as HTMLElement).getByRole("button", { name: "View" }),
    );

    expect(
      await within(dialog).findByRole("heading", { name: "Revision 1" }),
    ).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "< Back to history" }),
    ).toBeVisible();
    expect(
      within(dialog).getByText("Components: maps, printer."),
    ).toBeVisible();
    expect(
      within(dialog).getByText(`Unknown user, ${formatLastSaved(olderAt)}`),
    ).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Load into form" }),
    ).toBeVisible();
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(dialog.querySelector("textarea")).toBeNull();

    await user.click(
      within(dialog).getByRole("button", { name: "< Back to history" }),
    );
    expect(
      await within(dialog).findByRole("list", { name: "Rules revisions" }),
    ).toBeVisible();
  });

  it("WEB-RUL-05 loads a revision into the form without saving", async () => {
    seed("Current", 2, [
      {
        revision: 1,
        savedBy: "Simon",
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
    ]);
    const puts: unknown[] = [];
    server.use(
      http.put("/api/projects/:projectId/rules", async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({ rules: "saved", revision: 3 });
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "View" }),
    );
    await user.click(
      await within(dialog).findByRole("button", { name: "Load into form" }),
    );

    expect(within(dialog).getByRole("tab", { name: "Rules" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Components: maps, printer.",
    );
    expect(puts).toHaveLength(0);
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeEnabled();
  });

  it("WEB-RUL-06 confirms before replacing unsaved edits", async () => {
    seed("Current", 1, [
      {
        revision: 1,
        savedBy: "Simon",
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
    ]);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    const field = within(dialog).getByLabelText("Rules");
    await user.clear(field);
    await user.type(field, "Draft rules");
    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "View" }),
    );
    await user.click(
      await within(dialog).findByRole("button", { name: "Load into form" }),
    );

    const confirm = await screen.findByRole("alertdialog", {
      name: "Replace unsaved rules?",
    });
    await user.click(
      within(confirm).getByRole("button", { name: "Keep editing" }),
    );
    await user.click(within(dialog).getByRole("tab", { name: "Rules" }));
    expect(within(dialog).getByLabelText("Rules")).toHaveValue("Draft rules");

    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "View" }),
    );
    await user.click(
      await within(dialog).findByRole("button", { name: "Load into form" }),
    );
    const again = await screen.findByRole("alertdialog", {
      name: "Replace unsaved rules?",
    });
    await user.click(within(again).getByRole("button", { name: "Replace" }));
    expect(within(dialog).getByRole("tab", { name: "Rules" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Components: maps, printer.",
    );
  });

  it("WEB-RUL-07 preserves unsaved edits when switching tabs", async () => {
    seed("Current", 1, [
      {
        revision: 1,
        savedBy: "Simon",
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
    ]);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.clear(within(dialog).getByLabelText("Rules"));
    await user.type(within(dialog).getByLabelText("Rules"), "Work in progress");
    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "View" }),
    );
    await user.click(
      await within(dialog).findByRole("button", { name: "< Back to history" }),
    );
    await user.click(within(dialog).getByRole("tab", { name: "Rules" }));
    expect(within(dialog).getByLabelText("Rules")).toHaveValue(
      "Work in progress",
    );
  });

  it("WEB-RUL-08 offers Retry after a history error without blocking Rules", async () => {
    seed("Keep maps printable.", 1);
    let listCalls = 0;
    let revisionCalls = 0;
    server.use(
      http.get("/api/projects/:projectId/rules/history", () => {
        listCalls += 1;
        if (listCalls === 1) {
          return HttpResponse.json(
            {
              error: {
                code: "unavailable",
                message: "board service is unavailable",
              },
            },
            { status: 503 },
          );
        }
        return HttpResponse.json({
          revisions: [
            {
              revision: 1,
              savedBy: "Simon",
              savedAt: olderAt,
            },
          ],
        });
      }),
      http.get("/api/projects/:projectId/rules/history/:revision", () => {
        revisionCalls += 1;
        if (revisionCalls === 1) {
          return HttpResponse.json(
            {
              error: {
                code: "unavailable",
                message: "board service is unavailable",
              },
            },
            { status: 503 },
          );
        }
        return HttpResponse.json({
          rules: "Components: maps, printer.",
          revision: 1,
        });
      }),
      http.put("/api/projects/:projectId/rules", async ({ request }) => {
        const body = (await request.json()) as { rules: string };
        const saved = { rules: body.rules, revision: 2 };
        db.projectRules = { [projectId]: saved };
        return HttpResponse.json(saved);
      }),
    );
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);
    await user.click(within(dialog).getByRole("tab", { name: "History" }));

    const listAlert = await within(dialog).findByRole("alert");
    expect(listAlert).toHaveTextContent("board service is unavailable");
    await user.click(within(listAlert).getByRole("button", { name: "Retry" }));
    expect(
      await within(dialog).findByRole("button", { name: "View" }),
    ).toBeVisible();
    expect(listCalls).toBe(2);

    await user.click(within(dialog).getByRole("button", { name: "View" }));
    const revisionAlert = await within(dialog).findByRole("alert");
    expect(revisionAlert).toHaveTextContent("board service is unavailable");
    await user.click(
      within(revisionAlert).getByRole("button", { name: "Retry" }),
    );
    expect(
      await within(dialog).findByText("Components: maps, printer."),
    ).toBeVisible();
    expect(revisionCalls).toBe(2);

    await user.click(within(dialog).getByRole("tab", { name: "Rules" }));
    const field = within(dialog).getByLabelText("Rules");
    expect(field).toHaveValue("Keep maps printable.");
    await user.type(field, " now");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
  });

  it("WEB-RUL-09 keeps form checks, conflict handling, and phone layout", async () => {
    seed("Current", 1, [
      {
        revision: 1,
        savedBy: "Simon",
        savedAt: olderAt,
        rules: "Components: maps, printer.",
      },
    ]);
    server.use(
      http.put("/api/projects/:projectId/rules", () => {
        db.projectRules = {
          [projectId]: { rules: "Theirs", revision: 3 },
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
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/projects");
    const dialog = await openRules(user);

    expect(dialog.className).toContain("h-dvh");
    expect(dialog.className).toContain("w-screen");
    expect(dialog.className).toContain("max-w-none");
    expect(dialog.className).toContain("rounded-none");

    await user.click(within(dialog).getByRole("tab", { name: "History" }));
    await user.click(
      await within(dialog).findByRole("button", { name: "View" }),
    );
    await user.click(
      await within(dialog).findByRole("button", { name: "Load into form" }),
    );
    const field = within(dialog).getByLabelText("Rules");
    expect(field).toHaveValue("Components: maps, printer.");
    expect(within(dialog).getByText("26 of 10,000 characters")).toBeVisible();

    await user.click(field);
    await user.paste("😀".repeat(10_000));
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeDisabled();

    await user.clear(field);
    await user.type(field, "Components: maps, printer.");
    await user.click(
      within(dialog).getByRole("button", { name: "Save rules" }),
    );
    const banner = await within(dialog).findByRole("alert");
    expect(banner).toHaveTextContent(
      "Someone else saved newer rules in the meantime.",
    );
    expect(field).toHaveValue("Components: maps, printer.");
    expect(
      within(dialog).getByRole("button", { name: "Save rules" }),
    ).toBeDisabled();
  });
});
