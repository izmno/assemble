import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact } from "@/mocks/db";
import { findVersionMenu, selectedVersionText } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const htmlDocId = "9c2e";
const markdownDocId = "4a11";
const shortenedMark = "[Shortened to 100,000 characters.]";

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
    [itemId]: extra.artifacts ?? [htmlVersion(3, "current")],
  };
}

function documentPane() {
  return screen.getByRole("region", { name: "Document" });
}

function htmlFrame() {
  const frame = documentPane().querySelector("iframe[title='HTML page']");
  if (!(frame instanceof HTMLIFrameElement)) {
    throw new Error("missing HTML page frame");
  }
  return frame;
}

async function findHtmlFrame() {
  await screen.findByText("HTML page");
  return htmlFrame();
}

describe("HTML pages on the item page", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("WEB-HTM-01 renders an HTML version in a sandboxed iframe that fills the document pane", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    const frame = htmlFrame();
    expect(frame.tagName).toBe("IFRAME");
    expect(frame.getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
    expect(frame.getAttribute("sandbox")).toBe("");
    expect(frame.getAttribute("sandbox")).not.toMatch(
      /allow-scripts|allow-forms|allow-same-origin/,
    );
    expect(pane).toContainElement(frame);
    expect(frame.className).toContain("w-full");
    expect(frame.className).toContain("flex-1");
    expect(frame.className).toContain("min-h-[10rem]");
    expect(pane).toHaveClass("overflow-y-auto");
    expect(getComputedStyle(pane).overflowY).toBe("auto");
    expect(screen.queryByText("Pan the map")).not.toBeVisible();
  });

  it("WEB-HTM-01 renders the HTML iframe on the phone Document tab", async () => {
    setViewportWidth(390);
    seed();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    const frame = htmlFrame();
    expect(documentPane()).toContainElement(frame);
    expect(frame.getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
    expect(frame.getAttribute("sandbox")).toBe("");
  });

  it("WEB-HTM-01 renders an older HTML version chosen from the version menu", async () => {
    seed({
      artifacts: [
        htmlVersion(1, "superseded", {
          content: "Earlier map",
          artifactVersion: 1,
        }),
        htmlVersion(3, "current", { artifactVersion: 2 }),
      ],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    expect(htmlFrame().getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/2/rendered`,
    );
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      ["1"],
    );
    expect(selectedVersionText()).toBe("v1 superseded");
    expect((await findHtmlFrame()).getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/1/rendered`,
    );
  });

  it("WEB-HTM-02 shows Open in a new tab and Download for the HTML version", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(within(pane).getByText("HTML page")).toBeInTheDocument();
    const open = within(pane).getByRole("link", { name: "Open" });
    const download = within(pane).getByRole("link", { name: "Download" });
    expect(open).toHaveAttribute(
      "href",
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
    expect(open).toHaveAttribute("target", "_blank");
    expect(open).toHaveAttribute("rel", "noopener noreferrer");
    expect(download).toHaveAttribute(
      "href",
      `/api/artifacts/${htmlDocId}/versions/3/raw?download=true`,
    );
    expect(open.tabIndex).toBeGreaterThanOrEqual(0);
    expect(download.tabIndex).toBeGreaterThanOrEqual(0);
  });

  it("WEB-HTM-03 resets the iframe to the rendered document", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const frame = htmlFrame();
    frame.setAttribute("src", "https://example.com/inside-the-page");
    expect(frame.getAttribute("src")).toBe(
      "https://example.com/inside-the-page",
    );
    const back = screen.getByRole("button", { name: "Back to the document" });
    expect(back.tabIndex).toBeGreaterThanOrEqual(0);
    await user.click(back);
    expect(htmlFrame().getAttribute("src")).toBe(
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
  });

  it("WEB-HTM-04 expands Show the text to the version plain text", async () => {
    seed({
      artifacts: [htmlVersion(3, "current", { content: "Pan the map" })],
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

  it("WEB-HTM-04 keeps the desktop iframe visible and scrolls a long text section", async () => {
    const longText = Array.from(
      { length: 80 },
      (_, index) => `Line ${index + 1} of the map notes.`,
    ).join("\n");
    seed({
      artifacts: [htmlVersion(3, "current", { content: longText })],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    await user.click(screen.getByText("Show the text"));
    const text = screen.getByRole("region", { name: "Document text" });
    expect(text).toHaveTextContent("Line 1 of the map notes.");
    expect(text).toHaveTextContent("Line 80 of the map notes.");
    expect(text.tabIndex).toBe(0);
    text.focus();
    expect(text).toHaveFocus();
    const textStyle = getComputedStyle(text);
    expect(textStyle.maxHeight).toMatch(/^\d+(\.\d+)?px$/);
    expect(Number.parseFloat(textStyle.maxHeight)).toBeGreaterThan(0);
    expect(Number.parseFloat(textStyle.maxHeight)).toBeLessThanOrEqual(240);
    expect(textStyle.overflowY).toBe("auto");
    const disclosure = text.closest("details");
    expect(disclosure).toBeInstanceOf(HTMLDetailsElement);
    if (disclosure instanceof HTMLDetailsElement) {
      const detailsStyle = getComputedStyle(disclosure);
      expect(detailsStyle.overflowY === "hidden").toBe(false);
      expect(
        detailsStyle.maxHeight === "none" || detailsStyle.maxHeight === "",
      ).toBe(true);
    }
    const frame = htmlFrame();
    expect(frame.className).toContain("min-h-[10rem]");
    expect(frame.className).toContain("flex-1");
    expect(documentPane()).toContainElement(frame);
    expect(documentPane()).toHaveClass("overflow-y-auto");
    expect(getComputedStyle(documentPane()).overflowY).toBe("auto");
    expect(documentPane().tabIndex).toBe(0);
  });

  it("WEB-HTM-04 lets the phone Document tab expand Show the text with the page", async () => {
    setViewportWidth(390);
    const longText = Array.from(
      { length: 40 },
      (_, index) => `Phone line ${index + 1}.`,
    ).join("\n");
    seed({
      artifacts: [htmlVersion(3, "current", { content: longText })],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Document" }),
    ).toHaveAttribute("aria-selected", "true");
    await findVersionMenu();
    await user.click(screen.getByText("Show the text"));
    const text = screen.getByRole("region", { name: "Document text" });
    expect(text).toHaveTextContent("Phone line 1.");
    expect(text).toHaveTextContent("Phone line 40.");
    const phoneStyle = getComputedStyle(text);
    expect(phoneStyle.maxHeight === "none" || phoneStyle.maxHeight === "").toBe(
      true,
    );
    expect(phoneStyle.overflowY === "auto").toBe(false);
    expect(htmlFrame().className).toContain("min-h-[70vh]");
  });

  it("WEB-HTM-04 keeps Open, Download, and Show the text when the iframe fails", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    fireEvent.error(htmlFrame());
    const pane = documentPane();
    expect(within(pane).getByRole("link", { name: "Open" })).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Download" })).toBeVisible();
    expect(within(pane).getByText("Show the text")).toBeVisible();
    await user.click(within(pane).getByText("Show the text"));
    expect(within(pane).getByText("Pan the map")).toBeVisible();
    expect(within(pane).getByRole("link", { name: "Open" })).toHaveAttribute(
      "href",
      `/api/artifacts/${htmlDocId}/versions/3/rendered`,
    );
  });

  it("WEB-HTM-05 shows a shortened notice with Open and Download for truncated Markdown", async () => {
    seed({
      artifacts: [
        artifact(
          1,
          specId,
          "current",
          `Long draft of the map.\n${shortenedMark}`,
          {
            artifactId: markdownDocId,
            artifactVersion: 1,
            mediaType: "text/markdown",
          },
        ),
      ],
    });
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(pane.querySelector("iframe")).toBeNull();
    expect(
      within(pane).getByText("This document is shortened."),
    ).toBeInTheDocument();
    const open = within(pane).getByRole("link", { name: "Open" });
    const download = within(pane).getByRole("link", { name: "Download" });
    expect(open).toHaveAttribute(
      "href",
      `/api/artifacts/${markdownDocId}/versions/1/raw`,
    );
    expect(download).toHaveAttribute(
      "href",
      `/api/artifacts/${markdownDocId}/versions/1/raw?download=true`,
    );
    expect(within(pane).getByText(/Long draft of the map/)).toBeInTheDocument();
  });

  it("WEB-HTM-06 leaves standard Markdown, the version menu, conversation, and decisions unchanged", async () => {
    seed({
      status: "awaiting_review",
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
    expect(selectedVersionText()).toBe("v2 current");
    expect(screen.getByRole("combobox", { name: "Version" })).toBeVisible();
    expect(documentPane().querySelector("iframe")).toBeNull();
    expect(
      screen.queryByText("This document is shortened."),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("HTML page")).not.toBeInTheDocument();
    expect(screen.queryByText("Show the text")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 2, name: "Scope" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Keep the draft.")).toBeInTheDocument();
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

  it("keeps a long inspector notice reachable in the desktop HTML pane", async () => {
    seed({
      status: "inspecting",
      artifacts: [htmlVersion(3, "current")],
    });
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    const inspector = within(pane).getByRole("region", { name: "Inspector" });
    if (!(inspector instanceof HTMLElement)) {
      throw new Error("missing HTML inspector slot");
    }
    expect(inspector.className).toContain("overflow-y-auto");
    expect(inspector.className).toContain("max-h-[30%]");
    expect(inspector.tabIndex).toBe(0);
    inspector.focus();
    expect(inspector).toHaveFocus();
    expect(
      within(inspector).getByText(
        "Waiting for the inspector. Review opens after it.",
      ),
    ).toBeVisible();
    expect(htmlFrame().className).toContain("min-h-[10rem]");
  });

  it("does not add an empty inspector tab stop on a desktop HTML page", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    await findVersionMenu();
    const pane = documentPane();
    expect(
      within(pane).queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    expect(pane.querySelector("[data-slot='html-inspector']")).toBeNull();
    expect(htmlFrame()).toBeInstanceOf(HTMLIFrameElement);
  });
});
