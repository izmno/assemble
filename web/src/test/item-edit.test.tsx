import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it } from "vitest";
import { formatLastSaved } from "@/lib/format";
import type { MockItemRevision } from "@/mocks/db";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { itemBoardLink, openItemEdit, openItemMenu } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const stationId = "22222222-2222-4222-8222-222222222222";
const created = "2026-12-01T00:00:00.000Z";

const stops: Array<() => void> = [];

afterEach(() => {
  for (const stop of stops) stop();
  stops.length = 0;
});

function seed(
  extra: {
    title?: string;
    description?: string | null;
    source?: string | null;
    revision?: number;
  } = {},
) {
  setViewportWidth(1280);
  db.authenticated = true;
  db.stations = [
    {
      id: stationId,
      name: "Spec",
      artifact: "Spec",
      position: 1,
      createdAt: created,
    },
  ];
  db.items = [
    {
      id: itemId,
      title: extra.title ?? "A",
      description:
        extra.description === undefined ? "Old note" : extra.description,
      source:
        extra.source === undefined ? "https://example.com/x" : extra.source,
      createdAt: created,
      stationId,
      status: "in_progress",
      statusChangedAt: created,
      revision: extra.revision ?? 1,
    },
  ];
}

function revision(
  number: number,
  title: string,
  description: string,
  editedBy: string,
  editedAt: string,
): MockItemRevision {
  return {
    revision: number,
    title,
    description,
    source: null,
    editedBy,
    editedAt,
  };
}

function watchPatch() {
  const bodies: unknown[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  stops.push(() => controller.abort());
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      const path = new URL(request.url).pathname;
      if (request.method !== "PATCH" || !path.endsWith(`/${itemId}`)) return;
      pending.push(
        request
          .clone()
          .json()
          .then((body) => {
            bodies.push(body);
          }),
      );
    },
    { signal: controller.signal },
  );
  return { bodies, flush: () => Promise.all(pending) };
}

describe("item edit", () => {
  it("sends the loaded revision and shows the saved title", async () => {
    seed();
    let listed = false;
    server.use(
      http.get("/api/items/:itemId/revisions", () => {
        listed = true;
        return HttpResponse.json({ revisions: [] });
      }),
    );
    const seen = watchPatch();
    const user = userEvent.setup();
    const { router } = renderApp(`/items/${itemId}`);

    await screen.findByRole("button", { name: /Actions for / });
    await waitFor(() => expect(listed).toBe(true));
    expect(
      screen.queryByRole("menuitem", { name: "Earlier texts" }),
    ).not.toBeInTheDocument();
    await openItemEdit(user);
    const title = screen.getByLabelText("Title");
    expect(title).toHaveAttribute("aria-required", "true");
    const form = title.closest("form");
    if (!(form instanceof HTMLElement)) throw new Error("missing form");
    expect(
      within(form).getByRole("tab", { name: "Write" }),
    ).toBeInTheDocument();
    expect(
      within(form).getByRole("tab", { name: "Preview" }),
    ).toBeInTheDocument();
    const save = screen.getByRole("button", { name: "Save" });
    await user.clear(title);
    expect(save).toBeDisabled();
    expect(title).toHaveAttribute("aria-invalid", "true");
    await user.type(title, "B");
    expect(save).toBeEnabled();
    expect(title).not.toHaveAttribute("aria-invalid");
    await user.click(save);

    expect(
      await screen.findByRole("heading", { level: 1, name: "B" }),
    ).toBeInTheDocument();
    await openDetailsTab();
    expect(screen.getByText("Old note")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "example.com" })).toHaveAttribute(
      "href",
      "https://example.com/x",
    );
    expect(router.state.location.pathname).toBe(`/items/${itemId}`);
    await seen.flush();
    expect(seen.bodies).toEqual([
      { revision: 1, title: "B", description: "Old note" },
    ]);

    await user.click(itemBoardLink());
    const spec = await screen.findByRole("region", { name: "Spec - 1" });
    expect(
      within(spec).getByRole("link", { name: /^BIn progress/ }),
    ).toBeInTheDocument();
  });

  it("counts the description and blocks saving above 50,000 characters", async () => {
    seed({ description: "" });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await openItemEdit(user);
    const description = screen.getByRole("textbox", { name: "Description" });
    const counterId = description.getAttribute("aria-describedby");
    const save = screen.getByRole("button", { name: "Save" });
    await user.click(description);
    await user.paste("a".repeat(50_001));

    const counter = screen.getByText("50,001 / 50,000");
    expect(counter).toHaveAttribute("id", counterId);
    expect(description).toHaveAttribute("aria-invalid", "true");
    expect(save).toBeDisabled();
    expect(description).toHaveValue("a".repeat(50_001));

    await user.clear(description);
    await user.paste("a".repeat(50_000));
    expect(screen.getByText("50,000 / 50,000")).toBeInTheDocument();
    expect(description).not.toHaveAttribute("aria-invalid");
    expect(save).toBeEnabled();
  });

  it("keeps the draft and reloads when the revision is stale", async () => {
    seed({ title: "A", description: "Keep me" });
    server.use(
      http.patch("/api/items/:itemId", () => {
        db.items = db.items.map((row) =>
          row.id === itemId ? { ...row, title: "Theirs", revision: 2 } : row,
        );
        return HttpResponse.json(
          {
            error: {
              code: "stale_revision",
              message: "item was changed by someone else",
            },
          },
          { status: 409 },
        );
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await openItemEdit(user);
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Typed");
    await user.click(screen.getByRole("button", { name: "Save" }));

    const banner = await screen.findByRole("alert");
    expect(banner).toHaveTextContent(
      "Someone else changed this item. Reload to see their version.",
    );
    expect(screen.getByLabelText("Title")).toHaveValue("Typed");
    expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue(
      "Keep me",
    );
    await user.click(within(banner).getByRole("button", { name: "Reload" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: "Theirs" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Keep me")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Save" }),
    ).not.toBeInTheDocument();
  });

  it("lists earlier versions newest first and opens one read-only", async () => {
    const firstAt = "2026-12-14T18:00:00.000Z";
    const secondAt = "2026-12-14T20:00:00.000Z";
    seed({ title: "Current title", description: "Current note", revision: 3 });
    db.itemRevisions = {
      [itemId]: [
        revision(1, "First title", "First note", "Ada Lovelace", firstAt),
        revision(
          3,
          "Current title",
          "Current note",
          "Ada Lovelace",
          "2026-12-14T21:00:00.000Z",
        ),
        revision(2, "Second title", "Second note", "Grace Hopper", secondAt),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await openItemMenu(user);
    await user.click(
      await screen.findByRole("menuitem", { name: "Earlier texts" }),
    );

    const earlier = await screen.findByRole("dialog", {
      name: "Earlier texts",
    });
    const entries = within(earlier)
      .getAllByRole("button")
      .map((item) => item.textContent)
      .filter((text) => text?.startsWith("v"));
    expect(entries).toEqual([
      `v2 · Grace Hopper · ${formatLastSaved(secondAt)}`,
      `v1 · Ada Lovelace · ${formatLastSaved(firstAt)}`,
    ]);
    expect(
      within(earlier).queryByRole("button", { name: /^v3/ }),
    ).not.toBeInTheDocument();

    await user.click(within(earlier).getByRole("button", { name: /^v1 ·/ }));
    const dialog = await screen.findByRole("dialog", { name: "v1" });
    const close = within(dialog).getByRole("button", { name: "Close" });
    await waitFor(() => expect(close).toHaveFocus());
    expect(within(dialog).getByText("First title")).toBeInTheDocument();
    expect(within(dialog).getByText("First note")).toBeInTheDocument();
    expect(within(dialog).queryByRole("textbox")).not.toBeInTheDocument();
    await user.click(close);
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Actions for / }),
      ).toHaveFocus(),
    );
    expect(
      screen.getByRole("heading", { level: 1, name: "Current title" }),
    ).toBeInTheDocument();
    await openDetailsTab();
    expect(screen.getByText("Current note")).toBeInTheDocument();
  });

  it("shows the server message and keeps the draft when save is rejected", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await openItemEdit(user);
    const title = screen.getByLabelText("Title");
    const tooLong = "T".repeat(201);
    await user.clear(title);
    await user.click(title);
    await user.paste(tooLong);
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "title must be at most 200 characters",
    );
    expect(screen.getByLabelText("Title")).toHaveValue(tooLong);
    expect(db.items[0]?.title).toBe("A");
  });

  it("leaves edit mode without saving", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await openItemEdit(user);
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "B");
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(
      screen.getByRole("heading", { level: 1, name: "A" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Save" }),
    ).not.toBeInTheDocument();
    expect(db.items[0]?.title).toBe("A");
  });

  it("adds an item with a 20,000 character description", async () => {
    setViewportWidth(1280);
    db.authenticated = true;
    const description = "a".repeat(20_000);
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Long note");
    await user.click(within(dialog).getByLabelText("Description"));
    await user.paste(description);
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(db.items[0]?.description).toBe(description);
    expect(db.items[0]?.revision).toBe(1);
    expect(
      await screen.findByRole("link", { name: /^(?:#\d+\s+)?Long note/ }),
    ).toBeInTheDocument();
  });
});
