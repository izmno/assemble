import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact } from "@/mocks/db";
import { server } from "@/mocks/node";
import {
  findVersionMenu,
  openDocumentMenu,
  selectedVersionText,
} from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(
  version: number,
  stationId: string,
  status: string,
  content: string,
  extra: Partial<MockArtifact> = {},
): MockArtifact {
  return {
    version,
    stationId,
    type: "text",
    status,
    content,
    note: null,
    createdBy: "Ada Lovelace",
    createdAt: minutesAgo(version),
    inspections: [],
    ...extra,
  };
}

function seed(extra: { status?: string; stationId?: string | null } = {}) {
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: "Too many tries.",
      source: null,
      createdAt: minutesAgo(5),
      stationId: extra.stationId === undefined ? specId : extra.stationId,
      status: extra.status ?? "in_progress",
      statusChangedAt: minutesAgo(5),
    },
  ];
}

function documentPane() {
  return screen.getByRole("region", { name: "Document" });
}

function sidePane() {
  return screen.getByRole("region", { name: "Side column" });
}

describe("item panes", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("PAN-01 puts the document and side column in card panes that scroll on a wide screen", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const document = documentPane();
    const side = sidePane();
    expect(document).toHaveClass("bg-card", "border", "overflow-y-auto");
    expect(side).toHaveClass("bg-card", "border", "overflow-y-auto");
    expect(document).toHaveAttribute("tabindex", "0");
    expect(side).toHaveAttribute("tabindex", "0");
    expect(document.closest("[data-slot='panes-row']")).toBe(
      side.closest("[data-slot='panes-row']"),
    );
  });

  it("PAN-02 keeps each pane at least 400px high on a wide screen", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(documentPane()).toHaveClass("min-h-[400px]");
    expect(sidePane()).toHaveClass("min-h-[400px]");
    expect(documentPane().closest("[data-slot='panes-row']")).toHaveClass(
      "min-h-[400px]",
    );
  });

  it("PAN-03 gives the side pane one third of the row and at least 340px", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(sidePane().closest("[data-slot='panes-row']")).toHaveClass(
      "grid-cols-[minmax(0,2fr)_minmax(340px,1fr)]",
    );
  });

  it("PAN-04 stacks the panes and lets the page scroll under 1024px", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    setViewportWidth(800);
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const row = documentPane().closest("[data-slot='panes-row']");
    expect(row).toHaveClass("grid-cols-1");
    expect(documentPane()).not.toHaveClass("overflow-y-auto");
    expect(sidePane()).not.toHaveClass("overflow-y-auto");
    expect(
      documentPane().compareDocumentPosition(sidePane()) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("PAN-05 shows the station, version states, submitted time, and document menu", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "superseded", "First draft", {
          createdAt: minutesAgo(30),
        }),
        artifact(2, specId, "outdated", "Sent back", {
          createdAt: minutesAgo(20),
        }),
        artifact(3, specId, "current", "Current draft", {
          createdAt: minutesAgo(10),
        }),
        artifact(1, inputId, "current", "Input draft", {
          createdAt: minutesAgo(40),
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const select = await findVersionMenu();
    const row = select.closest("[data-slot='version-row']");
    expect(row).toHaveTextContent("Spec");
    expect(selectedVersionText()).toBe("v3 current");
    expect(
      within(select)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["v3 current", "v2 outdated", "v1 superseded"]);
    expect(
      screen.getByRole("button", { name: /Submitted / }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Document actions" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Input" }));
    expect(await findVersionMenu()).toHaveDisplayValue("v1 approved");
    expect(
      screen
        .getByRole("combobox", { name: "Version" })
        .closest("[data-slot='version-row']"),
    ).toHaveTextContent("Input");
  });

  it("PAN-06 shows the submitter on the submitted time and the note below the row", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "current", "Current draft", {
          note: "Ship it",
          createdBy: "Grace Hopper",
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const submitted = screen.getByRole("button", { name: /Submitted / });
    const row = submitted.closest("[data-slot='version-row']");
    if (!(row instanceof HTMLElement)) throw new Error("missing version row");
    expect(screen.getByText("Grace Hopper")).toHaveClass("sr-only");
    await user.hover(submitted);
    expect(screen.getByText("Grace Hopper")).not.toHaveClass("sr-only");
    await user.unhover(submitted);
    fireEvent.focus(submitted);
    expect(screen.getByText("Grace Hopper")).not.toHaveClass("sr-only");
    const note = screen.getByText('"Ship it"');
    expect(
      row.compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(documentPane().contains(note)).toBe(false);
  });

  it("PAN-06 hides the note when the version has none", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(screen.queryByText(/^"/)).not.toBeInTheDocument();
  });

  it("PAN-07 keeps the outdated mark and back buttons in the version row", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "outdated", "Sent back", {
          createdAt: "2026-12-10T12:00:00.000Z",
        }),
        artifact(2, specId, "current", "Current draft"),
        artifact(1, inputId, "current", "Input draft"),
      ],
    };
    db.sendBacks = [
      {
        itemId,
        title: "Rate-limit login",
        status: "changes_requested",
        fromStationId: specId,
        toStationId: inputId,
        at: "2026-12-11T12:00:00.000Z",
      },
    ];
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    const row = screen
      .getByRole("combobox", { name: "Version" })
      .closest("[data-slot='version-row']");
    expect(row).toHaveTextContent("Outdated");
    await waitFor(() =>
      expect(row).toHaveTextContent(/sent back from Spec on/),
    );
    expect(
      within(row as HTMLElement).getByRole("button", {
        name: "Back to current",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Document" }).querySelector("button"),
    ).toBeNull();

    await user.click(screen.getByRole("button", { name: "Input" }));
    expect(
      await screen.findByRole("button", { name: "Back to current station" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getByRole("button", { name: "Back to current station" })
        .closest("[data-slot='version-row']"),
    ).not.toBeNull();
  });

  it("PAN-08 puts Submit new version in the document menu after the first version", async () => {
    seed();
    const user = userEvent.setup();
    const empty = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: "Submit artifact" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Document actions" }),
    ).not.toBeInTheDocument();
    empty.unmount();

    db.artifacts = {
      [itemId]: [artifact(1, specId, "current", "Current draft")],
    };
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(
      screen.queryByRole("button", { name: "Submit new version" }),
    ).not.toBeInTheDocument();
    await openDocumentMenu(user);
    expect(
      await screen.findByRole("menuitem", { name: "Submit new version" }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");
    screen.getByRole("button", { name: "Document actions" }).focus();
    await user.keyboard("{Enter}");
    expect(
      await screen.findByRole("menuitem", { name: "Submit new version" }),
    ).toBeInTheDocument();
  });

  it("PAN-09 keeps the findings box inside the document pane on a narrow screen", async () => {
    seed({ status: "awaiting_review" });
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "current", "Current draft", {
          inspections: [
            {
              by: "Grace Hopper",
              userId: "55555555-5555-4555-8555-555555555555",
              kind: "agent",
              verdict: "findings",
              findings: [{ severity: "major", text: "broken lock" }],
              summary: null,
              at: created,
            },
          ],
        }),
      ],
    };
    db.configs = {
      [specId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: {
          enabled: true,
          instructions: "",
          blocksApproval: true,
        },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    setViewportWidth(800);
    renderApp(`/items/${itemId}`);
    const findings = await screen.findByRole("region", { name: "Inspector" });
    expect(documentPane().contains(findings)).toBe(true);
  });

  it("PAN-10 keeps artifact load errors and Retry inside the document pane", async () => {
    seed();
    server.use(
      http.get("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the artifact.",
    );
    expect(documentPane()).toHaveTextContent("Could not load the artifact.");
    expect(
      within(documentPane()).getByRole("button", { name: "Retry" }),
    ).toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByText(
        "No artifact yet. The builder of this station has not submitted one.",
      ),
    ).toBeInTheDocument();
  });

  it("starts a newly chosen version at the top of the document pane", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        artifact(1, specId, "superseded", "First draft"),
        artifact(2, specId, "current", "Current draft"),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    pane.scrollTop = 80;
    expect(pane.scrollTop).toBe(80);
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(await screen.findByText("First draft")).toBeInTheDocument();
    expect(documentPane().scrollTop).toBe(0);
  });
});
