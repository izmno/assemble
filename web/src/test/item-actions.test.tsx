import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { itemBoardLink } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const stationId = "22222222-2222-4222-8222-222222222222";
const created = "2026-12-01T00:00:00.000Z";
const showRejectedKey = "assemble.board.showRejected";

const stops: Array<() => void> = [];

afterEach(() => {
  for (const stop of stops) stop();
  stops.length = 0;
  localStorage.removeItem(showRejectedKey);
});

beforeEach(() => {
  setViewportWidth(1280);
});

function seed(
  extra: {
    title?: string;
    status?: string;
    prior?: string;
    stationId?: string | null;
    artifact?: boolean;
  } = {},
) {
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
  const status = extra.status ?? "in_progress";
  db.items = [
    {
      id: itemId,
      title: extra.title ?? "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId: extra.stationId === undefined ? stationId : extra.stationId,
      status,
      statusChangedAt: created,
      rejectedAt: status === "rejected" ? created : null,
    },
  ];
  if (extra.prior) db.priorStatus = { [itemId]: extra.prior };
  if (extra.artifact) {
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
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
    };
  }
}

function header() {
  const node = screen
    .getByRole("heading", { level: 1, hidden: true })
    .closest("header");
  if (!(node instanceof HTMLElement)) throw new Error("missing header");
  return node;
}

function watchJson(method: string, suffix: string) {
  const bodies: unknown[] = [];
  const pending: Promise<void>[] = [];
  const controller = new AbortController();
  stops.push(() => controller.abort());
  server.events.on(
    "request:start",
    (event: { request: Request }) => {
      const { request } = event;
      const path = new URL(request.url).pathname;
      if (request.method !== method || !path.endsWith(suffix)) return;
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

function openItem(title: string) {
  renderApp(`/items/${itemId}`);
  return openMenu(title);
}

async function openMenu(title: string) {
  const user = userEvent.setup();
  const actions = await screen.findByRole("button", {
    name: `Actions for ${title}`,
  });
  actions.focus();
  await user.keyboard("{Enter}");
  await screen.findByRole("menu");
  return user;
}

describe("item actions", () => {
  it("rejects with a reason and shows the Rejected chip", async () => {
    seed();
    const seen = watchJson("POST", "/reject");
    const user = await openItem("Rate-limit login");
    await user.click(screen.getByRole("menuitem", { name: "Reject…" }));

    const dialog = await screen.findByRole("dialog", { name: "Reject item" });
    await user.type(within(dialog).getByLabelText("Reason"), "Out of scope");
    await user.click(within(dialog).getByRole("button", { name: "Reject" }));

    expect(await within(header()).findByText("Rejected")).toHaveClass(
      "text-destructive",
    );
    expect(
      await screen.findByText("Rejected: Out of scope"),
    ).toBeInTheDocument();
    const submit = screen.getByRole("button", { name: "Submit artifact" });
    expect(submit).toBeDisabled();
    expect(submit.parentElement).toHaveAttribute(
      "title",
      "This item is rejected.",
    );
    await user.click(itemBoardLink());
    expect(
      await screen.findByRole("heading", { name: "Spec - 0" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Rate-limit login")).not.toBeInTheDocument();
    await seen.flush();
    expect(seen.bodies).toEqual([{ reason: "Out of scope" }]);
    expect(db.messages[itemId]?.map((message) => message.body)).toEqual([
      "Rejected: Out of scope",
    ]);
  });

  it("keeps Reject disabled until the reason has text", async () => {
    seed();
    const user = await openItem("Rate-limit login");
    await user.click(screen.getByRole("menuitem", { name: "Reject…" }));

    const dialog = await screen.findByRole("dialog", { name: "Reject item" });
    const reason = within(dialog).getByLabelText("Reason");
    const reject = within(dialog).getByRole("button", { name: "Reject" });
    expect(reason).toHaveFocus();
    expect(reject).toBeDisabled();
    await user.type(reason, "   ");
    expect(reject).toBeDisabled();
    await user.clear(reason);
    await user.type(reason, "Out of scope");
    expect(reject).toBeEnabled();
  });

  it("reopens a rejected item and restores the previous status", async () => {
    seed({
      title: "Parked idea",
      status: "rejected",
      prior: "awaiting_review",
    });
    const user = await openItem("Parked idea");
    expect(
      await screen.findByRole("menuitem", { name: "Delete…" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: "Reject…" }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("menuitem", { name: "Reopen" }));

    expect(
      await within(header()).findByText("Awaiting review"),
    ).toBeInTheDocument();
    expect(within(header()).queryByText("Rejected")).not.toBeInTheDocument();
  });

  it("shows a server error and refreshes the item", async () => {
    seed({ status: "in_progress" });
    server.use(
      http.post("/api/items/:itemId/reject", () => {
        db.items = db.items.map((row) =>
          row.id === itemId
            ? { ...row, status: "rejected", rejectedAt: created }
            : row,
        );
        return HttpResponse.json(
          {
            error: {
              code: "already_rejected",
              message: "item is already rejected",
            },
          },
          { status: 409 },
        );
      }),
    );
    const user = await openItem("Rate-limit login");
    await user.click(screen.getByRole("menuitem", { name: "Reject…" }));
    const dialog = await screen.findByRole("dialog", { name: "Reject item" });
    await user.type(within(dialog).getByLabelText("Reason"), "Out of scope");
    await user.click(within(dialog).getByRole("button", { name: "Reject" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "item is already rejected",
    );
    expect(await within(header()).findByText("Rejected")).toBeInTheDocument();
  });

  it("deletes an item with no versions and opens the Board", async () => {
    seed();
    const user = await openItem("Rate-limit login");
    await user.click(await screen.findByRole("menuitem", { name: "Delete…" }));
    const dialog = await screen.findByRole("alertdialog", {
      name: "Delete this item?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(
      await screen.findByRole("heading", { name: "Spec - 0" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Rate-limit login")).not.toBeInTheDocument();
  });

  it("does not restore a deleted item when going back", async () => {
    seed();
    const view = renderApp(`/items/${itemId}`);
    const user = await openMenu("Rate-limit login");
    await user.click(screen.getByRole("menuitem", { name: "Delete…" }));
    const dialog = await screen.findByRole("alertdialog", {
      name: "Delete this item?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(
      await screen.findByRole("heading", { name: "Spec - 0" }),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(view.queryClient.getQueryData(["items", itemId])).toBeUndefined();
    });
    act(() => {
      view.router.history.back();
    });
    expect(
      await screen.findByRole("heading", { name: "Item not found" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Rate-limit login" }),
    ).not.toBeInTheDocument();
  });

  it("shows the history message when delete is refused", async () => {
    seed();
    server.use(
      http.delete("/api/items/:itemId", () =>
        HttpResponse.json(
          {
            error: {
              code: "has_history",
              message: "item has history; reject it instead",
            },
          },
          { status: 409 },
        ),
      ),
    );
    const user = await openItem("Rate-limit login");
    await user.click(await screen.findByRole("menuitem", { name: "Delete…" }));
    const dialog = await screen.findByRole("alertdialog", {
      name: "Delete this item?",
    });
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "This item has history; reject it instead.",
    );
    expect(
      screen.getByRole("heading", {
        name: "Rate-limit login",
        hidden: true,
      }),
    ).toBeInTheDocument();
  });

  it("does not offer Delete when the item has a version", async () => {
    seed({ artifact: true });
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", { name: "Artifact v1 (current)" }),
    ).toBeInTheDocument();
    await openMenu("Rate-limit login");
    const menu = await screen.findByRole("menu");
    expect(
      within(menu).getByRole("menuitem", { name: "Reject…" }),
    ).toBeInTheDocument();
    expect(
      within(menu).queryByRole("menuitem", { name: "Delete…" }),
    ).not.toBeInTheDocument();
  });

  it("hides rejected items until Show rejected is checked, then remembers it", async () => {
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
        id: "33333333-3333-4333-8333-333333333333",
        title: "Keep this",
        description: null,
        source: null,
        createdAt: created,
        stationId,
        status: "in_progress",
        statusChangedAt: created,
      },
      {
        id: itemId,
        title: "Parked idea",
        description: null,
        source: null,
        createdAt: created,
        stationId: null,
        status: "rejected",
        statusChangedAt: created,
        rejectedAt: created,
      },
    ];
    const view = renderApp("/board");
    const user = userEvent.setup();

    expect(
      await screen.findByRole("link", { name: /Keep this/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Parked idea/ }),
    ).not.toBeInTheDocument();
    const toggle = screen.getByRole("checkbox", { name: "Show rejected" });
    expect(toggle).not.toBeChecked();
    toggle.focus();
    await user.keyboard(" ");

    const card = await screen.findByRole("link", { name: /Parked idea/ });
    expect(toggle).toBeChecked();
    expect(within(card).getByText("Rejected")).toHaveClass("text-destructive");
    expect(within(card).queryByText("Inbox")).not.toBeInTheDocument();

    view.unmount();
    renderApp("/board");
    expect(
      await screen.findByRole("checkbox", { name: "Show rejected" }),
    ).toBeChecked();
    const again = await screen.findByRole("link", { name: /Parked idea/ });
    expect(within(again).getByText("Rejected")).toHaveClass("text-destructive");
    await waitFor(() =>
      expect(localStorage.getItem(showRejectedKey)).toBe("1"),
    );
  });
});
