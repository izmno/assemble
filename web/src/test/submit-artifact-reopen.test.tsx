import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import {
  findVersionMenu,
  openDocumentMenu,
  selectedVersionText,
} from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const pdfBytes = "%PDF-1.7\nPan the map";

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function seedItemWithVersion() {
  db.authenticated = true;
  db.stations = [station(specId, "Spec", 1)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: "Too many tries.",
      source: null,
      createdAt: minutesAgo(5),
      stationId: specId,
      status: "changes_requested",
      statusChangedAt: minutesAgo(5),
    },
  ];
  db.artifacts = {
    [itemId]: [
      {
        version: 1,
        stationId: specId,
        type: "text",
        status: "current",
        content: "First draft",
        note: null,
        createdBy: "Ada Lovelace",
        createdAt: minutesAgo(4),
        inspections: [],
      },
    ],
  };
}

function pdfFile(name: string): File {
  return new File([pdfBytes], name, { type: "application/pdf" });
}

function htmlFile(name: string, content: string): File {
  return new File([content], name, { type: "text/html" });
}

function markdownFile(name: string, content: string): File {
  return new File([content], name, { type: "text/markdown" });
}

function fileInput(dialog: HTMLElement): HTMLInputElement {
  const input = dialog.querySelector('input[type="file"]');
  if (!(input instanceof HTMLInputElement)) {
    throw new Error("missing file input");
  }
  return input;
}

async function openNewVersionDialog(user: ReturnType<typeof userEvent.setup>) {
  await openDocumentMenu(user);
  await user.click(
    await screen.findByRole("menuitem", { name: "Submit new version" }),
  );
  return screen.findByRole("dialog", { name: "Submit new version" });
}

async function closeAndReopen(user: ReturnType<typeof userEvent.setup>) {
  const first = await openNewVersionDialog(user);
  await user.click(within(first).getByRole("button", { name: "Cancel" }));
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  return openNewVersionDialog(user);
}

async function expectOneNewVersionClosed() {
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  expect(await findVersionMenu()).toBeInTheDocument();
  expect(selectedVersionText()).toBe("v2 current");
  expect(db.artifacts[itemId]).toHaveLength(2);
  expect(db.artifacts[itemId]?.map((row) => row.version)).toEqual([1, 2]);
}

describe("submit new version after the dialog is closed", () => {
  beforeEach(() => {
    setViewportWidth(1280);
    Object.defineProperty(navigator, "pdfViewerEnabled", {
      configurable: true,
      writable: true,
      value: true,
    });
    seedItemWithVersion();
  });

  it("submits typed text once after close and reopen", async () => {
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const dialog = await closeAndReopen(user);
    await user.type(within(dialog).getByLabelText("Content"), "Second draft");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await expectOneNewVersionClosed();
    expect(db.artifacts[itemId]?.[1]?.content).toBe("Second draft");
  });

  it("submits a PDF once after close and reopen", async () => {
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const dialog = await closeAndReopen(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await expectOneNewVersionClosed();
    expect(db.artifacts[itemId]?.[1]?.mediaType).toBe("application/pdf");
    expect(db.documents).toHaveLength(1);
  });

  it("submits an HTML file once after close and reopen", async () => {
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const dialog = await closeAndReopen(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(fileInput(dialog), htmlFile("page.html", "<p>Page</p>"));
    expect(await within(dialog).findByText("page.html")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await expectOneNewVersionClosed();
    expect(db.artifacts[itemId]?.[1]?.mediaType).toBe("text/html");
  });

  it("submits a Markdown file once after close and reopen", async () => {
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const dialog = await closeAndReopen(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(fileInput(dialog), markdownFile("notes.md", "# Notes"));
    expect(await within(dialog).findByText("notes.md")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await expectOneNewVersionClosed();
    expect(db.artifacts[itemId]?.[1]?.content).toBe("# Notes");
  });
});
