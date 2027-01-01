import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { findVersionMenu, selectedVersionText } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const storedPdfId = "9c2e0000-0000-4000-8000-0000000000aa";
const pdfBytes = "%PDF-1.7\nPan the map";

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

function pdfFile(name: string, content = pdfBytes, size?: number): File {
  const file = new File([content], name, { type: "application/pdf" });
  if (size != null) Object.defineProperty(file, "size", { value: size });
  return file;
}

function htmlFile(name: string, content: string): File {
  return new File([content], name, { type: "text/html" });
}

async function openSubmitDialog(user: ReturnType<typeof userEvent.setup>) {
  renderApp(`/items/${itemId}`);
  await user.click(
    await screen.findByRole("button", { name: "Submit artifact" }),
  );
  return screen.findByRole("dialog", { name: "Submit artifact" });
}

async function openFileMode(user: ReturnType<typeof userEvent.setup>) {
  const dialog = await openSubmitDialog(user);
  await user.click(within(dialog).getByRole("tab", { name: "Choose a file" }));
  return dialog;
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

function storedPdfResponse() {
  return HttpResponse.json(
    {
      id: storedPdfId,
      version: 1,
      typeId: "00000000-0000-4000-8000-000000000003",
      typeVersion: 1,
      mediaType: "application/pdf",
      sizeBytes: pdfBytes.length,
      sha256: "0".repeat(64),
      createdBy: "Ada Lovelace",
      createdAt: created,
    },
    { status: 201 },
  );
}

function submittedPdf(note: string | null) {
  return {
    version: 1,
    stationId: specId,
    type: "text",
    status: "current",
    content: "Pan the map",
    note,
    createdBy: "Ada Lovelace",
    createdAt: created,
    inspections: [],
    agent: null,
    artifactId: storedPdfId,
    artifactVersion: 1,
    mediaType: "application/pdf",
  };
}

function setPdfViewerEnabled(enabled: boolean | undefined) {
  Object.defineProperty(navigator, "pdfViewerEnabled", {
    configurable: true,
    writable: true,
    value: enabled,
  });
}

describe("submit artifact PDF files", () => {
  beforeEach(() => {
    setViewportWidth(1280);
    setPdfViewerEnabled(true);
    seedItem();
  });

  afterEach(() => {
    setPdfViewerEnabled(undefined);
  });

  it("WEB-UPDF-01 accepts a chosen or dropped PDF and shows its name, kind, size and Remove", async () => {
    const user = userEvent.setup();
    const dialog = await openFileMode(user);
    const dropzone = within(dialog).getByText(
      "Drop an HTML, PDF or Markdown file here, or choose a file",
    );
    expect(fileInput(dialog)).toHaveAccessibleName("Choose a file");
    dropzone.focus();
    fileInput(dialog).focus();
    expect(fileInput(dialog)).toHaveFocus();
    expect(dropzone.className).toContain("peer-focus-visible:outline-2");

    dropFile(
      dropzone,
      pdfFile("pan-the-map.pdf", pdfBytes, Math.round(2.4 * 1024 * 1024)),
    );
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    expect(within(dialog).getByText(/PDF/)).toBeVisible();
    expect(within(dialog).getByText(/2.4 MB/)).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: "Remove" }),
    ).toBeVisible();
    expect(fileInput(dialog)).toHaveAccessibleName("Choose a file");

    await user.click(within(dialog).getByRole("button", { name: "Remove" }));
    expect(
      within(dialog).queryByText("pan-the-map.pdf"),
    ).not.toBeInTheDocument();
    expect(fileInput(dialog)).toHaveFocus();

    await user.upload(
      fileInput(dialog),
      pdfFile("pan-the-map.pdf", pdfBytes, Math.round(2.4 * 1024 * 1024)),
    );
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeEnabled();
  });

  it("WEB-UPDF-02 refuses a file that is not HTML, PDF or Markdown", async () => {
    const user = userEvent.setup();
    const dialog = await openFileMode(user);
    dropFile(
      within(dialog).getByText(
        "Drop an HTML, PDF or Markdown file here, or choose a file",
      ),
      new File(["notes"], "notes.txt", { type: "text/plain" }),
    );
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "Choose an HTML, PDF or Markdown file.",
    );
    expect(within(dialog).queryByText("notes.txt")).not.toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeDisabled();
  });

  it("WEB-UPDF-03 uploads a PDF, submits the stored document, and shows the new PDF version", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    let itemPosts = 0;
    let csrf = "";
    let contentType = "";
    server.use(
      http.post("/api/artifacts", async ({ request }) => {
        storePosts += 1;
        csrf = request.headers.get("X-Requested-With") ?? "";
        contentType = request.headers.get("Content-Type") ?? "";
        const body = new Uint8Array(await request.arrayBuffer());
        expect(new TextDecoder().decode(body.subarray(0, 5))).toBe("%PDF-");
        return storedPdfResponse();
      }),
      http.post("/api/items/:itemId/artifacts", async ({ request }) => {
        itemPosts += 1;
        const body = (await request.json()) as {
          artifactId?: string;
          artifactVersion?: number;
          content?: string;
          note?: string | null;
        };
        expect(body.content).toBeUndefined();
        expect(body.artifactId).toBe(storedPdfId);
        expect(body.artifactVersion).toBe(1);
        db.artifacts = {
          [itemId]: [
            {
              version: 1,
              stationId: specId,
              type: "text",
              status: "current",
              content: "Pan the map",
              note: body.note ?? null,
              createdBy: "Ada Lovelace",
              createdAt: created,
              inspections: [],
              artifactId: storedPdfId,
              artifactVersion: 1,
              mediaType: "application/pdf",
            },
          ],
        };
        db.items = db.items.map((row) =>
          row.id === itemId
            ? { ...row, status: "awaiting_review", statusChangedAt: created }
            : row,
        );
        return HttpResponse.json(submittedPdf(body.note ?? null), {
          status: 201,
        });
      }),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(storePosts).toBe(1);
    expect(itemPosts).toBe(1);
    expect(csrf).toBe("assemble");
    expect(contentType).toContain("application/pdf");
    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v1 current");
    const pane = screen.getByRole("region", { name: "Document" });
    expect(within(pane).getByText("PDF")).toBeVisible();
    const frame = pane.querySelector("iframe[title='PDF']");
    expect(frame).toBeInstanceOf(HTMLIFrameElement);
    expect(frame?.getAttribute("src")).toBe(
      `/api/artifacts/${storedPdfId}/versions/1/raw`,
    );
  });

  it("WEB-UPDF-04 shows Uploading and sends the PDF once when Submit is pressed twice", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    let release: (() => void) | undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post("/api/artifacts", async () => {
        storePosts += 1;
        await held;
        return storedPdfResponse();
      }),
      http.post("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(submittedPdf(null), { status: 201 }),
      ),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    const submit = within(dialog).getByRole("button", { name: /^Submit$/ });
    await user.click(submit);
    expect(
      await within(dialog).findByRole("button", { name: "Uploading…" }),
    ).toBeDisabled();
    await user.click(
      within(dialog).getByRole("button", { name: "Uploading…" }),
    );
    expect(storePosts).toBe(1);
    release?.();
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(storePosts).toBe(1);
  });

  it("WEB-UPDF-05 stores the note on the new PDF version", async () => {
    const user = userEvent.setup();
    server.use(
      http.post("/api/artifacts", () => storedPdfResponse()),
      http.post("/api/items/:itemId/artifacts", async ({ request }) => {
        const body = (await request.json()) as { note?: string | null };
        expect(body.note).toBe("Layout as printed.");
        db.artifacts = {
          [itemId]: [
            {
              version: 1,
              stationId: specId,
              type: "text",
              status: "current",
              content: "Pan the map",
              note: "Layout as printed.",
              createdBy: "Ada Lovelace",
              createdAt: created,
              inspections: [],
              artifactId: storedPdfId,
              artifactVersion: 1,
              mediaType: "application/pdf",
            },
          ],
        };
        db.items = db.items.map((row) =>
          row.id === itemId
            ? { ...row, status: "awaiting_review", statusChangedAt: created }
            : row,
        );
        return HttpResponse.json(submittedPdf("Layout as printed."), {
          status: 201,
        });
      }),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.type(
      within(dialog).getByLabelText("Note"),
      "Layout as printed.",
    );
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(await screen.findByText('"Layout as printed."')).toBeVisible();
  });

  it("WEB-UPDF-06 keeps the file and note when the upload refuses a file that is not a PDF", async () => {
    const user = userEvent.setup();
    let itemPosts = 0;
    server.use(
      http.post("/api/items/:itemId/artifacts", () => {
        itemPosts += 1;
        return HttpResponse.json(submittedPdf(null), { status: 201 });
      }),
    );
    const dialog = await openFileMode(user);
    await user.upload(
      fileInput(dialog),
      pdfFile("report.pdf", "plain text that is not a PDF"),
    );
    expect(await within(dialog).findByText("report.pdf")).toBeVisible();
    await user.type(within(dialog).getByLabelText("Note"), "Keep this");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "This file is not a PDF.",
    );
    expect(within(dialog).getByText("report.pdf")).toBeVisible();
    expect(within(dialog).getByLabelText("Note")).toHaveValue("Keep this");
    expect(itemPosts).toBe(0);
    expect(db.artifacts[itemId] ?? []).toHaveLength(0);
  });

  it("WEB-UPDF-07 keeps the file and note when the PDF is too large and names the limit", async () => {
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
    const dialog = await openFileMode(user);
    await user.upload(
      fileInput(dialog),
      pdfFile("large.pdf", pdfBytes, 10 * 1024 * 1024 + 1),
    );
    expect(await within(dialog).findByText("large.pdf")).toBeVisible();
    await user.type(within(dialog).getByLabelText("Note"), "Final");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "This file is too large. The limit is 10 MiB.",
    );
    expect(within(dialog).getByText("large.pdf")).toBeVisible();
    expect(within(dialog).getByLabelText("Note")).toHaveValue("Final");
  });

  it("WEB-UPDF-08 retries a stored PDF without uploading it again after a failed submit", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    let itemPosts = 0;
    server.use(
      http.post("/api/artifacts", () => {
        storePosts += 1;
        return storedPdfResponse();
      }),
      http.post("/api/items/:itemId/artifacts", async ({ request }) => {
        itemPosts += 1;
        const body = (await request.json()) as {
          artifactId?: string;
          note?: string | null;
        };
        expect(body.artifactId).toBe(storedPdfId);
        if (itemPosts === 1) {
          return HttpResponse.json(
            {
              error: {
                code: "not_accepting_artifact",
                message: "item is not accepting an artifact",
              },
            },
            { status: 409 },
          );
        }
        return HttpResponse.json(submittedPdf(body.note ?? null), {
          status: 201,
        });
      }),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.type(within(dialog).getByLabelText("Note"), "Retry me");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "item is not accepting an artifact",
    );
    expect(within(dialog).getByText("pan-the-map.pdf")).toBeVisible();
    expect(within(dialog).getByLabelText("Note")).toHaveValue("Retry me");
    expect(storePosts).toBe(1);
    expect(itemPosts).toBe(1);

    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(storePosts).toBe(1);
    expect(itemPosts).toBe(2);
  });

  it("WEB-UPDF-08 keeps the file and note when the upload fails", async () => {
    const user = userEvent.setup();
    server.use(
      http.post("/api/artifacts", () =>
        HttpResponse.json(
          {
            error: {
              code: "storage_unavailable",
              message: "storage unavailable",
            },
          },
          { status: 503 },
        ),
      ),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.type(within(dialog).getByLabelText("Note"), "Keep");
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "storage unavailable",
    );
    expect(within(dialog).getByText("pan-the-map.pdf")).toBeVisible();
    expect(within(dialog).getByLabelText("Note")).toHaveValue("Keep");
    expect(
      within(dialog).getByRole("button", { name: /^Submit$/ }),
    ).toBeEnabled();
  });

  it("WEB-UPDF-09 stops the upload and submits no version when Cancel is used", async () => {
    const user = userEvent.setup();
    let storePosts = 0;
    let itemPosts = 0;
    let aborted = false;
    let release: (() => void) | undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post("/api/artifacts", async ({ request }) => {
        storePosts += 1;
        request.signal.addEventListener("abort", () => {
          aborted = true;
        });
        await held;
        if (request.signal.aborted) {
          return HttpResponse.error();
        }
        return storedPdfResponse();
      }),
      http.post("/api/items/:itemId/artifacts", () => {
        itemPosts += 1;
        return HttpResponse.json(submittedPdf(null), { status: 201 });
      }),
    );
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), pdfFile("pan-the-map.pdf"));
    expect(await within(dialog).findByText("pan-the-map.pdf")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    expect(
      await within(dialog).findByRole("button", { name: "Uploading…" }),
    ).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    release?.();
    await waitFor(() => expect(storePosts).toBe(1));
    expect(aborted).toBe(true);
    expect(itemPosts).toBe(0);
    expect(db.artifacts[itemId] ?? []).toHaveLength(0);
  });

  it("WEB-UPDF-10 still submits an HTML file the same way as before", async () => {
    const user = userEvent.setup();
    const dialog = await openFileMode(user);
    await user.upload(fileInput(dialog), htmlFile("page.html", "<p>Page</p>"));
    expect(await within(dialog).findByText("page.html")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: /^Submit$/ }));
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(await findVersionMenu()).toBeInTheDocument();
    expect(selectedVersionText()).toBe("v1 current");
  });
});
