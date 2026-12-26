import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Artifact } from "@/lib/api/types";
import { db, resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import {
  chooseItemAction,
  itemBoardLink,
  openItemEdit,
  openItemMenu,
} from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const projectId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const created = "2026-12-01T00:00:00.000Z";
const moveTo = "Approve and move to Spec";
const changes = "Request changes";

type Finding = Artifact["inspections"][number]["findings"][number];

function finding(severity: Finding["severity"], text: string): Finding {
  return { severity, text };
}

function seed(
  extra: {
    stationId?: string | null;
    status?: string;
    number?: number;
    project?: { id: string; name: string } | null;
    revision?: number;
  } = {},
) {
  db.authenticated = true;
  db.stations = [
    {
      id: inputId,
      name: "Input",
      artifact: "Input",
      position: 1,
      createdAt: created,
    },
    {
      id: specId,
      name: "Spec",
      artifact: "Spec",
      position: 2,
      createdAt: created,
    },
  ];
  const stationId = extra.stationId === undefined ? inputId : extra.stationId;
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: "Current note",
      source: null,
      createdAt: created,
      stationId,
      status: extra.status ?? "awaiting_review",
      statusChangedAt: created,
      number: extra.number ?? 22,
      revision: extra.revision ?? 1,
      project: extra.project ?? null,
    },
  ];
  db.artifacts = stationId
    ? {
        [itemId]: [
          {
            version: 1,
            stationId: inputId,
            type: "text",
            status: stationId === inputId ? "superseded" : "current",
            content: "Old input",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt: created,
            inspections: [],
          },
          {
            version: 2,
            stationId,
            type: "text",
            status: "current",
            content: "Current draft",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt: created,
            inspections: [],
          },
        ],
      }
    : {};
}

function titleRow() {
  const row = document.querySelector("[data-slot='title-row']");
  if (!(row instanceof HTMLElement)) throw new Error("missing title row");
  return row;
}

function decisionPlace() {
  const place = document.querySelector("[data-slot='decision-place']");
  if (!(place instanceof HTMLElement))
    throw new Error("missing decision place");
  return place;
}

describe("item decision place", () => {
  beforeEach(() => setViewportWidth(1280));
  afterEach(() => {
    toast.dismiss();
  });

  it("DEC-01 puts review buttons in the decision place and drops Your review", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    const approve = await screen.findByRole("button", { name: moveTo });
    const place = decisionPlace();
    expect(within(place).getByRole("button", { name: changes })).toBeVisible();
    expect(within(place).getByRole("button", { name: moveTo })).toBe(approve);
    expect(
      screen.queryByRole("heading", { name: "Your review" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Your review" }),
    ).not.toBeInTheDocument();
    const title = screen.getByRole("heading", { level: 1 });
    expect(
      title.compareDocumentPosition(place) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("DEC-02 hides review buttons outside review and for inbox items", async () => {
    for (const row of [
      { status: "in_progress" },
      { status: "changes_requested" },
      { status: "done" },
      { status: "in_progress", stationId: null },
    ] as const) {
      seed(row);
      const view = renderApp(`/items/${itemId}`);
      await screen.findByRole("heading", {
        level: 1,
        name: /Rate-limit login/,
      });
      expect(
        screen.queryByRole("button", { name: changes }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /^Approve/ }),
      ).not.toBeInTheDocument();
      view.unmount();
      resetMockDb();
    }
  });

  it("DEC-03 keeps the title row sticky on a wide screen", async () => {
    setViewportWidth(1280);
    seed();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: moveTo });
    expect(titleRow()).toHaveClass("sticky", "top-0");
    expect(titleRow().className).toContain("justify-between");
  });

  it("DEC-04 puts the decision place below the title on a narrow screen", async () => {
    setViewportWidth(390);
    seed();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: moveTo });
    expect(titleRow()).not.toHaveClass("sticky");
    expect(titleRow().className).toContain("flex-col");
    const title = screen.getByRole("heading", { level: 1 });
    const place = decisionPlace();
    expect(
      title.compareDocumentPosition(place) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("DEC-05 names why Approve is off", async () => {
    seed();
    db.messages = {
      [itemId]: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: inputId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
      ],
    };
    const one = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("Answer 1 question to approve"),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: moveTo })).toBeDisabled();
    one.unmount();
    resetMockDb();

    seed();
    db.messages = {
      [itemId]: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: inputId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
        {
          id: "55555555-5555-4555-8555-555555555555",
          stationId: inputId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which window?",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
      ],
    };
    const many = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("Answer 2 questions to approve"),
    ).toBeInTheDocument();
    many.unmount();
    resetMockDb();

    seed();
    db.configs = {
      [inputId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: { enabled: true, instructions: "", blocksApproval: true },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    const artifacts = db.artifacts[itemId];
    const current = artifacts?.find((row) => row.version === 2);
    if (!current) throw new Error("missing artifact");
    current.inspections = [
      {
        by: "Grace Hopper",
        userId: "66666666-6666-4666-8666-666666666666",
        kind: "agent",
        verdict: "findings",
        findings: [finding("major", "broken lock")],
        summary: null,
        at: created,
      },
    ];
    const blocked = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("Major findings block approval"),
    ).toBeInTheDocument();
    blocked.unmount();
    resetMockDb();

    seed();
    db.messages = {
      [itemId]: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: inputId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
      ],
    };
    db.configs = {
      [inputId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: { enabled: true, instructions: "", blocksApproval: true },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    const bothCurrent = db.artifacts[itemId]?.find((row) => row.version === 2);
    if (!bothCurrent) throw new Error("missing artifact");
    bothCurrent.inspections = [
      {
        by: "Grace Hopper",
        userId: "66666666-6666-4666-8666-666666666666",
        kind: "agent",
        verdict: "findings",
        findings: [finding("major", "broken lock")],
        summary: null,
        at: created,
      },
    ];
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("Answer 1 question to approve"),
    ).toBeInTheDocument();
    expect(
      await screen.findByText("Major findings block approval"),
    ).toBeInTheDocument();
  });

  it("DEC-06 replaces the buttons with a reading notice", async () => {
    seed();
    const user = userEvent.setup();
    const older = renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: moveTo });
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(
      await screen.findByText(/You are reading version 1\./),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Go to version 2." }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: changes }),
    ).not.toBeInTheDocument();
    older.unmount();
    resetMockDb();

    seed({ stationId: specId });
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: inputId,
          type: "text",
          status: "current",
          content: "Input draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: "Approve and finish" });
    await user.click(
      within(
        await screen.findByRole("button", {
          name: "Input, version 1, approved",
        }),
      ).getByText("Input"),
    );
    expect(
      await screen.findByText(/You are reading Input\./),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Go to Spec." }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Approve and finish" }),
    ).not.toBeInTheDocument();
  });

  it("DEC-06 names the Inbox when that text is shown", async () => {
    seed({ stationId: specId });
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: "Approve and finish" });
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Station" }),
      "inbox",
    );
    expect(
      await screen.findByText(/You are reading Inbox\./),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Go to Spec." }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Back to current station" }),
    ).toBeInTheDocument();
  });

  it("DEC-07 returns to the current text from the notice", async () => {
    seed({ stationId: specId });
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: inputId,
          type: "text",
          status: "current",
          content: "Input draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "superseded",
          content: "Old spec",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
        {
          version: 2,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
      ],
    };
    db.messages = {
      [itemId]: [
        {
          id: "77777777-7777-4777-8777-777777777777",
          stationId: specId,
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Current station note",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
        {
          id: "88888888-8888-4888-8888-888888888888",
          stationId: inputId,
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Earlier station note",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: "Approve and finish" });
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    await user.click(
      await screen.findByRole("button", { name: "Go to version 2." }),
    );
    expect(
      await screen.findByRole("heading", { name: "Artifact v2 (current)" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Approve and finish" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Current station note")).toBeInTheDocument();

    await user.click(
      within(
        screen.getByRole("button", { name: "Input, version 1, approved" }),
      ).getByText("Input"),
    );
    expect(await screen.findByText("Earlier station note")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Go to Spec." }));
    expect(
      await screen.findByRole("heading", { name: "Artifact v2 (current)" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Approve and finish" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Current station note")).toBeInTheDocument();
  });

  it("DEC-08 keeps Back to current and Back to current station", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { name: "Artifact v2 (current)" });
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(
      await screen.findByRole("button", { name: "Back to current" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/You are reading version/),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back to current" }));
    expect(
      await screen.findByRole("heading", { name: "Artifact v2 (current)" }),
    ).toBeInTheDocument();
  });

  it("DEC-09 shows the board path for wide and narrow screens", async () => {
    seed();
    const wide = renderApp(`/items/${itemId}`);
    const crumb = await screen.findByRole("navigation", { name: "Breadcrumb" });
    expect(crumb).toHaveTextContent("Board>#22");
    expect(itemBoardLink()).toHaveAttribute("href", "/board");
    wide.unmount();
    resetMockDb();

    seed({
      project: { id: projectId, name: "Example" },
    });
    db.projects = [
      { id: projectId, name: "Example", description: null, createdAt: created },
    ];
    const withProject = renderApp(`/items/${itemId}`);
    await waitFor(() =>
      expect(
        screen.getByRole("navigation", { name: "Breadcrumb" }),
      ).toHaveTextContent("Board>Example>#22"),
    );
    withProject.unmount();
    resetMockDb();

    setViewportWidth(390);
    seed();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1, name: /Rate-limit login/ });
    expect(
      screen.queryByRole("navigation", { name: "Breadcrumb" }),
    ).not.toBeInTheDocument();
    const header = screen.getByRole("heading", { level: 1 }).closest("header");
    if (!(header instanceof HTMLElement)) throw new Error("missing header");
    expect(within(header).getByRole("link", { name: "Board" })).toHaveAttribute(
      "href",
      "/board",
    );
    expect(screen.getByRole("heading", { level: 1 }).textContent).toMatch(
      /#22/,
    );
  });

  it("DEC-10 puts rare actions in the menu under the right conditions", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    const idle = renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1, name: /Rate-limit login/ });
    expect(
      screen.queryByRole("button", { name: "Edit" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Versions/ }),
    ).not.toBeInTheDocument();
    await openItemMenu(user);
    expect(screen.getByRole("menuitem", { name: "Edit" })).toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: "Earlier texts" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: "Send back..." }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("menuitem", { name: "Reject…" }),
    ).toBeInTheDocument();
    idle.unmount();
    resetMockDb();

    seed({ revision: 3 });
    db.itemRevisions = {
      [itemId]: [
        {
          revision: 1,
          title: "First",
          description: "One",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
        {
          revision: 2,
          title: "Second",
          description: "Two",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
        {
          revision: 3,
          title: "Rate-limit login",
          description: "Current note",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
      ],
    };
    db.configs = {
      [inputId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: { enabled: false, instructions: "", blocksApproval: false },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    const reviewing = renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: moveTo });
    await openItemMenu(user);
    expect(
      await screen.findByRole("menuitem", { name: "Earlier texts" }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(
      screen.queryByRole("menuitem", { name: "Send back..." }),
    ).not.toBeInTheDocument();
    reviewing.unmount();
    resetMockDb();

    seed({ stationId: specId });
    db.configs = {
      [specId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: { enabled: false, instructions: "", blocksApproval: false },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "superseded",
          content: "Old spec",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
        {
          version: 2,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: "Approve and finish" });
    await openItemMenu(user);
    expect(
      await screen.findByRole("menuitem", { name: "Send back..." }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    await screen.findByRole("button", { name: "Back to current" });
    await openItemMenu(user);
    expect(
      screen.queryByRole("menuitem", { name: "Send back..." }),
    ).not.toBeInTheDocument();
  });

  it("DEC-11 opens the baseline edit, earlier texts, and send-back UI", async () => {
    seed({ revision: 2 });
    db.itemRevisions = {
      [itemId]: [
        {
          revision: 1,
          title: "First title",
          description: "First note",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
        {
          revision: 2,
          title: "Rate-limit login",
          description: "Current note",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
      ],
    };
    const user = userEvent.setup();
    const edit = renderApp(`/items/${itemId}`);
    await openItemEdit(user);
    expect(screen.getByLabelText("Title")).toHaveValue("Rate-limit login");
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    edit.unmount();
    resetMockDb();

    seed({ revision: 2 });
    db.itemRevisions = {
      [itemId]: [
        {
          revision: 1,
          title: "First title",
          description: "First note",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
        {
          revision: 2,
          title: "Rate-limit login",
          description: "Current note",
          source: null,
          editedBy: "Ada Lovelace",
          editedAt: created,
        },
      ],
    };
    const texts = renderApp(`/items/${itemId}`);
    await openItemMenu(user);
    await user.click(
      await screen.findByRole("menuitem", { name: "Earlier texts" }),
    );
    const list = await screen.findByRole("dialog", { name: "Earlier texts" });
    await user.click(within(list).getByRole("button", { name: /^v1 ·/ }));
    const earlier = await screen.findByRole("dialog", { name: "v1" });
    expect(within(earlier).getByText("First title")).toBeInTheDocument();
    await user.click(within(earlier).getByRole("button", { name: "Close" }));
    texts.unmount();
    resetMockDb();

    seed({ stationId: specId });
    db.configs = {
      [specId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: { enabled: false, instructions: "", blocksApproval: false },
        sendBack: "previous_only",
        revision: 1,
        updatedAt: created,
      },
    };
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt: created,
          inspections: [
            {
              by: "Grace Hopper",
              userId: "66666666-6666-4666-8666-666666666666",
              kind: "human",
              verdict: "findings",
              findings: [finding("minor", "nit")],
              summary: null,
              at: created,
            },
          ],
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await chooseItemAction(user, "Send back...");
    expect(
      await screen.findByRole("dialog", {
        name: "Send back to an earlier station",
      }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: changes }));
    expect(
      await screen.findByLabelText("What should the builder change?"),
    ).toHaveValue("MINOR: nit");
  });

  it("DEC-12 shows a failed approve below the decision place", async () => {
    const user = userEvent.setup();
    seed();
    server.use(
      http.post("/api/items/:itemId/review", () =>
        HttpResponse.json(
          {
            error: {
              code: "open_questions",
              message: "answer the open question first",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const blocked = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("button", { name: moveTo }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Answer the open question first.");
    expect(
      decisionPlace().compareDocumentPosition(alert) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    blocked.unmount();
    resetMockDb();
    server.resetHandlers();

    seed();
    server.use(
      http.post("/api/items/:itemId/review", () => {
        const item = db.items[0];
        if (item) item.status = "in_progress";
        return HttpResponse.json(
          { error: { code: "not_reviewable", message: "not awaiting" } },
          { status: 409 },
        );
      }),
    );
    renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("button", { name: moveTo }));
    expect(
      await screen.findByText("This item is no longer awaiting review."),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: changes }),
      ).not.toBeInTheDocument(),
    );
  });
});
