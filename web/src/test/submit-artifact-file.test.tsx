import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { findVersionMenu, selectedVersionText } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const htmlNotice =
  "Scripts do not run, and only styles and images inside the file are shown.";

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function seedItem() {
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
      status: "in_progress",
      statusChangedAt: minutesAgo(5),
    },
  ];
}

function htmlFile(name: string, content: string, size?: number): File {
  const file = new File([content], name, { type: "text/html" });
  if (size != null) Object.defineProperty(file, "size", { value: size });
  return file;
}

function markdownFile(name: string, content: string): File {
  return new File([content], name, { type: "text/markdown" });
}

async function openSubmitDialog(user: ReturnType<typeof userEvent.setup>) {
  renderApp(`/items/${itemId}`);
  await user.click(
    await screen.findByRole("button", { name: "Submit artifact" }),
  );
  return screen.findByRole("dialog", { name: "Submit artifact" });
}

function fileInput(dialog: HTMLElement): HTMLInputElement {
  const input = dialog.querySelector('input[type="file"]');
  if (!(input instanceof HTMLInputElement)) {
    throw new Error("missing file input");
  }
  return input;
}

function dropFile(target: Element, file: File) {
  fireEvent.dragOver(target, { dataTransfer: { files: [file] } });
  fireEvent.drop(target, { dataTransfer: { files: [file] } });
}

describe("submit artifact files", () => {
  beforeEach(() => {
    setViewportWidth(1280);
    seedItem();
  });

  it("WEB-SUB-01 opens on Write text and keeps both modes until the dialog closes", async () => {
    const user = userEvent.setup();
    const dialog = await openSubmitDialog(user);
    expect(
      within(dialog).getByRole("tab", { name: "Write text" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    ).toHaveAttribute("aria-selected", "false");

    await user.type(within(dialog).getByLabelText("Content"), "# Draft");
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(fileInput(dialog), htmlFile("page.html", "<p>Page</p>"));
    expect(await within(dialog).findByText("page.html")).toBeInTheDocument();

    await user.click(within(dialog).getByRole("tab", { name: "Write text" }));
    expect(within(dialog).getByLabelText("Content")).toHaveValue("# Draft");
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    expect(within(dialog).getByText("page.html")).toBeInTheDocument();
  });

  it("WEB-SUB-02 accepts HTML or Markdown by picker or drop and rejects other files", async () => {
    const user = userEvent.setup();
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    const dropzone = within(dialog).getByText(
      "Drop an HTML, PDF or Markdown file here, or choose a file",
    );
    dropFile(
      dropzone,
      new File(["notes"], "notes.txt", { type: "text/plain" }),
    );
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Choose an HTML, PDF or Markdown file.",
    );
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeDisabled();

    dropFile(dropzone, htmlFile("pan-the-map.html", "<p>Map</p>", 47 * 1024));
    expect(await within(dialog).findByText("pan-the-map.html")).toBeVisible();
    expect(within(dialog).getByText(/HTML page/)).toBeVisible();
    expect(within(dialog).getByText(/47 KB/)).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Remove" }),
    ).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeEnabled();

    await user.click(within(dialog).getByRole("button", { name: "Remove" }));
    await user.upload(fileInput(dialog), markdownFile("notes.md", "# Notes"));
    expect(await within(dialog).findByText("notes.md")).toBeVisible();
    expect(within(dialog).getByText(/Markdown/)).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Remove" }),
    ).toBeVisible();
  });

  it("WEB-SUB-03 shows the HTML rendering notice for a selected HTML file", async () => {
    const user = userEvent.setup();
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(
      fileInput(dialog),
      htmlFile("pan-the-map.html", "<p>Map</p>"),
    );
    expect(await within(dialog).findByText(htmlNotice)).toBeVisible();
  });

  it("WEB-SUB-04 refuses a Markdown file over 100,000 characters and submits a shorter file as text", async () => {
    const user = userEvent.setup();
    let itemPosts = 0;
    let storePosts = 0;
    server.use(
      http.post("/api/artifacts", () => {
        storePosts += 1;
        return HttpResponse.json(
          { error: { code: "unexpected", message: "no" } },
          { status: 500 },
        );
      }),
      http.post("/api/items/:itemId/artifacts", async ({ request }) => {
        itemPosts += 1;
        const body = (await request.json()) as { content?: string };
        expect(body.content).toBe("# Notes");
        return HttpResponse.json(
          {
            version: 1,
            stationId: specId,
            type: "text",
            status: "current",
            content: "# Notes",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt: created,
            inspections: [],
            agent: null,
            artifactId: null,
            artifactVersion: null,
            mediaType: null,
          },
          { status: 201 },
        );
      }),
    );
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(
      fileInput(dialog),
      markdownFile("long.md", "a".repeat(100_001)),
    );
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "100,000",
    );
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeDisabled();
    expect(itemPosts).toBe(0);
    expect(storePosts).toBe(0);

    await user.upload(fileInput(dialog), markdownFile("notes.md", "# Notes"));
    expect(await within(dialog).findByText("notes.md")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(itemPosts).toBe(1);
    expect(storePosts).toBe(0);
  });

  it("WEB-SUB-05 stores an HTML file then retries the item submit without uploading again", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    let itemPosts = 0;
    const storedId = "9c2e0000-0000-4000-8000-000000000001";
    server.use(
      http.post("/api/artifacts", async ({ request }) => {
        storePosts += 1;
        const body = (await request.json()) as {
          content?: string;
          typeId?: string;
        };
        expect(body.content).toBe("<p>Map</p>");
        expect(body.typeId).toBe("00000000-0000-4000-8000-000000000002");
        return HttpResponse.json(
          {
            id: storedId,
            version: 1,
            typeId: "00000000-0000-4000-8000-000000000002",
            typeVersion: 1,
            mediaType: "text/html",
            sizeBytes: 10,
            sha256: "0".repeat(64),
            createdBy: "Ada Lovelace",
            createdAt: created,
          },
          { status: 201 },
        );
      }),
      http.post("/api/items/:itemId/artifacts", async ({ request }) => {
        itemPosts += 1;
        const body = (await request.json()) as {
          artifactId?: string;
          artifactVersion?: number;
          content?: string;
        };
        expect(body.content).toBeUndefined();
        expect(body.artifactId).toBe(storedId);
        expect(body.artifactVersion).toBe(1);
        if (itemPosts === 1) {
          return HttpResponse.json(
            {
              error: {
                code: "already_claimed",
                message: "already claimed",
              },
            },
            { status: 409 },
          );
        }
        return HttpResponse.json(
          {
            version: 1,
            stationId: specId,
            type: "text",
            status: "current",
            content: "Map",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt: created,
            inspections: [],
            agent: null,
            artifactId: storedId,
            artifactVersion: 1,
            mediaType: "text/html",
          },
          { status: 201 },
        );
      }),
    );
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(
      fileInput(dialog),
      htmlFile("pan-the-map.html", "<p>Map</p>"),
    );
    expect(await within(dialog).findByText("pan-the-map.html")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "already claimed",
    );
    expect(within(dialog).getByText("pan-the-map.html")).toBeVisible();
    expect(storePosts).toBe(1);
    expect(itemPosts).toBe(1);

    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(storePosts).toBe(1);
    expect(itemPosts).toBe(2);
  });

  it("WEB-SUB-05 uploads a replacement HTML file after Remove", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    const firstId = "9c2e0000-0000-4000-8000-000000000001";
    const secondId = "9c2e0000-0000-4000-8000-000000000002";
    server.use(
      http.post("/api/artifacts", async ({ request }) => {
        storePosts += 1;
        const body = (await request.json()) as { content?: string };
        return HttpResponse.json(
          {
            id: storePosts === 1 ? firstId : secondId,
            version: 1,
            typeId: "00000000-0000-4000-8000-000000000002",
            typeVersion: 1,
            mediaType: "text/html",
            sizeBytes: body.content?.length ?? 0,
            sha256: "0".repeat(64),
            createdBy: "Ada Lovelace",
            createdAt: created,
          },
          { status: 201 },
        );
      }),
      http.post("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "already_claimed",
              message: "already claimed",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(
      fileInput(dialog),
      htmlFile("first.html", "<p>First</p>"),
    );
    expect(await within(dialog).findByText("first.html")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "already claimed",
    );
    expect(storePosts).toBe(1);

    await user.click(within(dialog).getByRole("button", { name: "Remove" }));
    await user.upload(
      fileInput(dialog),
      htmlFile("second.html", "<p>Second</p>"),
    );
    expect(await within(dialog).findByText("second.html")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "already claimed",
    );
    expect(storePosts).toBe(2);
  });

  it("WEB-SUB-06 keeps the HTML file and note after an oversized upload", async () => {
    const user = userEvent.setup();
    server.use(
      http.post("/api/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "too_large",
              message: "limit 10485760 bytes",
            },
          },
          { status: 413 },
        ),
      ),
    );
    const dialog = await openSubmitDialog(user);
    await user.click(
      within(dialog).getByRole("tab", { name: "Choose a file" }),
    );
    await user.upload(
      fileInput(dialog),
      htmlFile("large.html", "<p>Large</p>"),
    );
    expect(await within(dialog).findByText("large.html")).toBeVisible();
    await user.type(within(dialog).getByLabelText("Note"), "Final");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "10485760",
    );
    expect(within(dialog).getByText("large.html")).toBeVisible();
    expect(within(dialog).getByLabelText("Note")).toHaveValue("Final");
  });

  it("WEB-SUB-07 still submits typed text and shows the new version", async () => {
    const user = userEvent.setup();
    const dialog = await openSubmitDialog(user);
    await user.type(within(dialog).getByLabelText("Content"), "# Spec");
    await user.type(within(dialog).getByLabelText("Note"), "v1");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v1 current");
    expect(await screen.findByRole("heading", { name: "Spec" })).toBeVisible();
    expect(screen.getByText('"v1"')).toBeInTheDocument();
  });
});
