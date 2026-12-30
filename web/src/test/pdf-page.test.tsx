import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact } from "@/mocks/db";
import { findVersionMenu, selectedVersionText } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const pdfDocId = "7b22";
const htmlDocId = "9c2e";
const markdownDocId = "4a11";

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

function pdfVersion(
  version: number,
  status: string,
  extra: Partial<MockArtifact> = {},
): MockArtifact {
  return artifact(version, specId, status, extra.content ?? "Pan the map", {
    artifactId: pdfDocId,
    artifactVersion: extra.artifactVersion ?? version,
    mediaType: "application/pdf",
    ...extra,
  });
}

function htmlVersion(
  version: number,
  status: string,
  extra: Partial<MockArtifact> = {},
): MockArtifact {
  return artifact(version, specId, status, extra.content ?? "Pan the map", {
    artifactId: htmlDocId,
    artifactVersion: extra.artifactVersion ?? version,
    mediaType: "text/html",
    documentHtml: "<!doctype html><html><body><p>Pan the map</p></body></html>",
    ...extra,
  });
}

function seed(extra: { status?: string; artifacts?: MockArtifact[] } = {}) {
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: "Too many tries.",
      source: null,
      createdAt: minutesAgo(5),
      stationId: specId,
      status: extra.status ?? "in_progress",
      statusChangedAt: minutesAgo(5),
    },
  ];
  db.artifacts = {
    [itemId]: extra.artifacts ?? [pdfVersion(3, "current")],
  };
}

function documentPane() {
  return screen.getByRole("region", { name: "Document" });
}

function pdfFrame() {
  const frame = documentPane().querySelector("iframe[title='PDF']");
  if (!(frame instanceof HTMLIFrameElement)) {
    throw new Error("missing PDF frame");
  }
  return frame;
}

function setPdfViewerEnabled(enabled: boolean | undefined) {
  Object.defineProperty(navigator, "pdfViewerEnabled", {
    configurable: true,
    writable: true,
    value: enabled,
  });
}

describe("PDF files on the item page", () => {
  beforeEach(() => {
    setViewportWidth(1440);
    setPdfViewerEnabled(true);
  });

  afterEach(() => {
    setPdfViewerEnabled(undefined);
  });

  it("WEB-PDF-01 shows the PDF pages in the browser viewer on a wide screen", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(within(pane).getByText("PDF")).toBeVisible();
    const frame = pdfFrame();
    expect(frame.getAttribute("src")).toBe(
      `/api/artifacts/${pdfDocId}/versions/3/raw`,
    );
    expect(pane).toContainElement(frame);
    expect(frame.className).toContain("w-full");
    expect(frame.className).toContain("flex-1");
    expect(frame.className).toContain("min-h-[10rem]");
    expect(pane).toHaveClass("overflow-y-auto");
    expect(getComputedStyle(pane).overflowY).toBe("auto");
    expect(screen.queryByText("Pan the map")).not.toBeVisible();
  });

  it("WEB-PDF-01 shows the PDF pages at 1024 pixels and follows a resize across 1024", async () => {
    setViewportWidth(1024);
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(pdfFrame()).toBeInstanceOf(HTMLIFrameElement);
    setViewportWidth(1023);
    expect(documentPane().querySelector("iframe[title='PDF']")).toBeNull();
    expect(within(documentPane()).getByText("PDF")).toBeVisible();
    setViewportWidth(1024);
    expect(pdfFrame().getAttribute("src")).toBe(
      `/api/artifacts/${pdfDocId}/versions/3/raw`,
    );
  });

  it("WEB-PDF-02 shows Open and Download on a smaller screen", async () => {
    setViewportWidth(800);
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    const pane = documentPane();
    expect(within(pane).getByRole("link", { name: "Open" })).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Download" })).toBeVisible();
  });

  it("WEB-PDF-02 shows Open and Download on a wide screen", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(within(pane).getByRole("link", { name: "Open" })).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Download" })).toBeVisible();
  });

  it("WEB-PDF-02 keeps Open and Download when the browser downloads PDF files", async () => {
    setPdfViewerEnabled(false);
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(pane.querySelector("iframe[title='PDF']")).toBeNull();
    expect(within(pane).getByRole("link", { name: "Open" })).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Download" })).toBeVisible();
  });

  it("WEB-PDF-03 opens the whole PDF in the browser from Open", async () => {
    setViewportWidth(390);
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    const open = within(documentPane()).getByRole("link", { name: "Open" });
    expect(open).toHaveAttribute(
      "href",
      `/api/artifacts/${pdfDocId}/versions/3/raw`,
    );
    expect(open).toHaveAttribute("target", "_blank");
    expect(open).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("WEB-PDF-04 saves the PDF file from Download", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const download = within(documentPane()).getByRole("link", {
      name: "Download",
    });
    expect(download).toHaveAttribute(
      "href",
      `/api/artifacts/${pdfDocId}/versions/3/raw?download=true`,
    );
  });

  it("WEB-PDF-05 hides the pages on a smaller screen and keeps the PDF controls", async () => {
    setViewportWidth(800);
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    const pane = documentPane();
    expect(pane.querySelector("iframe")).toBeNull();
    expect(pane.querySelector("embed")).toBeNull();
    expect(pane.querySelector("object")).toBeNull();
    expect(within(pane).getByText("PDF")).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Open" })).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Download" })).toBeVisible();
    expect(within(pane).getByText("Show the text")).toBeVisible();
  });

  it("WEB-PDF-05 hides the pages at 1023 pixels", async () => {
    setViewportWidth(1023);
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    expect(documentPane().querySelector("iframe")).toBeNull();
    expect(within(documentPane()).getByText("Show the text")).toBeVisible();
  });

  it("WEB-PDF-06 shows the words of the PDF from Show the text", async () => {
    seed({
      artifacts: [pdfVersion(3, "current", { content: "Pan the map" })],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const disclosure = documentPane().querySelector("details");
    if (!(disclosure instanceof HTMLDetailsElement)) {
      throw new Error("missing Show the text");
    }
    expect(disclosure.open).toBe(false);
    expect(screen.queryByText("Pan the map")).not.toBeVisible();
    await user.click(screen.getByText("Show the text"));
    expect(disclosure.open).toBe(true);
    expect(screen.getByText("Pan the map")).toBeInTheDocument();
  });

  it("WEB-PDF-07 shows that a PDF has no readable text when the words are empty", async () => {
    seed({
      artifacts: [pdfVersion(3, "current", { content: "" })],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    await user.click(screen.getByText("Show the text"));
    expect(
      screen.getByText("This PDF has no text that can be read."),
    ).toBeVisible();
    expect(screen.queryByText("Pan the map")).not.toBeInTheDocument();
  });

  it("WEB-PDF-08 shows an older PDF version the same way as the current version", async () => {
    seed({
      artifacts: [
        pdfVersion(2, "superseded", {
          content: "Earlier map",
          artifactVersion: 2,
        }),
        artifact(3, specId, "current", "## Scope\n\nKeep the draft.", {
          artifactId: markdownDocId,
          artifactVersion: 1,
          mediaType: "text/markdown",
        }),
      ],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(selectedVersionText()).toBe("v3 current");
    expect(
      screen.getByRole("heading", { level: 2, name: "Scope" }),
    ).toBeInTheDocument();
    expect(documentPane().querySelector("iframe[title='PDF']")).toBeNull();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      ["2"],
    );
    expect(selectedVersionText()).toBe("v2 superseded");
    expect(within(documentPane()).getByText("PDF")).toBeVisible();
    expect(pdfFrame().getAttribute("src")).toBe(
      `/api/artifacts/${pdfDocId}/versions/2/raw`,
    );
    expect(
      within(documentPane()).getByRole("link", { name: "Open" }),
    ).toHaveAttribute("href", `/api/artifacts/${pdfDocId}/versions/2/raw`);
    expect(
      within(documentPane()).getByRole("link", { name: "Download" }),
    ).toHaveAttribute(
      "href",
      `/api/artifacts/${pdfDocId}/versions/2/raw?download=true`,
    );
    await user.click(screen.getByText("Show the text"));
    expect(screen.getByText("Earlier map")).toBeVisible();
  });

  it("WEB-PDF-09 leaves HTML pages, Markdown, the version menu, conversation, and decisions unchanged", async () => {
    seed({
      status: "awaiting_review",
      artifacts: [htmlVersion(3, "current")],
    });
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(selectedVersionText()).toBe("v3 current");
    expect(screen.getByRole("combobox", { name: "Version" })).toBeVisible();
    expect(within(documentPane()).getByText("HTML page")).toBeVisible();
    const frame = documentPane().querySelector("iframe[title='HTML page']");
    expect(frame).toBeInstanceOf(HTMLIFrameElement);
    expect(frame?.getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
    expect(screen.queryByText("PDF")).not.toBeInTheDocument();
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Approve and finish" }),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Request changes" }),
    ).toBeVisible();
  });

  it("WEB-PDF-09 leaves standard Markdown unchanged", async () => {
    seed({
      artifacts: [
        artifact(2, specId, "current", "## Scope\n\nKeep the draft.", {
          artifactId: markdownDocId,
          artifactVersion: 1,
          mediaType: "text/markdown",
        }),
      ],
    });
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(documentPane().querySelector("iframe")).toBeNull();
    expect(screen.queryByText("PDF")).not.toBeInTheDocument();
    expect(screen.queryByText("Show the text")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 2, name: "Scope" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Keep the draft.")).toBeInTheDocument();
  });

  it("keeps a long inspector notice reachable in the desktop PDF pane", async () => {
    seed({
      status: "inspecting",
      artifacts: [pdfVersion(3, "current")],
    });
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    const inspector = within(pane).getByRole("region", { name: "Inspector" });
    expect(inspector.className).toContain("overflow-y-auto");
    expect(inspector.className).toContain("max-h-[30%]");
    expect(inspector.tabIndex).toBe(0);
    expect(pdfFrame().className).toContain("min-h-[10rem]");
    expect(pdfFrame().className).toContain("flex-1");
  });
});
