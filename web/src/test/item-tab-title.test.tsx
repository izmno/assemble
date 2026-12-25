import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  fallbackItemTabTitle,
  itemHeadingText,
  itemTabTitle,
} from "@/components/item-number";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemA = "11111111-1111-4111-8111-111111111111";
const itemB = "22222222-2222-4222-8222-222222222222";
const stationId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const longTitle = "a".repeat(200);

const stops: Array<() => void> = [];

beforeEach(() => {
  document.title = "Assemble";
});

afterEach(() => {
  for (const stop of stops) stop();
  stops.length = 0;
  server.events.removeAllListeners();
  document.title = "Assemble";
});

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt: created,
    stationId,
    status: "in_progress",
    statusChangedAt: created,
    revision: 1,
    ...extra,
  };
}

function seed(items: MockItem[]) {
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
  db.items = items;
}

function watchItemGets() {
  const paths: string[] = [];
  const controller = new AbortController();
  stops.push(() => controller.abort());
  server.events.on(
    "request:start",
    ({ request }: { request: Request }) => {
      const path = new URL(request.url).pathname;
      if (request.method === "GET" && path.startsWith("/api/items/")) {
        paths.push(path);
      }
    },
    { signal: controller.signal },
  );
  return paths;
}

describe("item tab title formatting", () => {
  it("matches the page heading and appends the product name", () => {
    expect(itemHeadingText(34, "web: show one project or all of them")).toBe(
      "#34 web: show one project or all of them",
    );
    expect(itemTabTitle(34, "web: show one project or all of them")).toBe(
      "#34 web: show one project or all of them · Assemble",
    );
    expect(itemTabTitle(null, "Fix login")).toBe("Fix login · Assemble");
    expect(itemTabTitle(0, "Draft")).toBe("Draft · Assemble");
    expect(itemTabTitle(undefined, "Draft")).toBe("Draft · Assemble");
    expect(itemTabTitle(34, longTitle)).toBe(`#34 ${longTitle} · Assemble`);
    expect(fallbackItemTabTitle).toBe("Item · Assemble");
  });
});

describe("item page tab title", () => {
  it("sets the loaded title with the item number", async () => {
    seed([item(itemA, "web: show one project or all of them", { number: 34 })]);
    renderApp(`/items/${itemA}`);

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /web: show one project or all of them/,
      }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe(
        "#34 web: show one project or all of them · Assemble",
      ),
    );
  });

  it("keeps a 200-character title in full", async () => {
    seed([item(itemA, longTitle, { number: 34 })]);
    renderApp(`/items/${itemA}`);

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: new RegExp(longTitle),
      }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe(`#34 ${longTitle} · Assemble`),
    );
  });

  it("omits the number when it is missing or less than 1", async () => {
    seed([item(itemA, "Fix login")]);
    const missing = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: "Fix login" }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("Fix login · Assemble"));
    missing.unmount();

    seed([item(itemA, "Draft", { number: 0 })]);
    renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: "Draft" }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("Draft · Assemble"));
  });

  it("updates the tab title after a successful rename", async () => {
    seed([item(itemA, "Old title", { number: 34 })]);
    const user = userEvent.setup();
    renderApp(`/items/${itemA}`);

    expect(
      await screen.findByRole("heading", { level: 1, name: /Old title/ }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe("#34 Old title · Assemble"),
    );
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "New title");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: /New title/ }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe("#34 New title · Assemble"),
    );
  });

  it("updates the tab title when refreshed item data arrives", async () => {
    seed([item(itemA, "Old title", { number: 34 })]);
    const { queryClient } = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Old title/ }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe("#34 Old title · Assemble"),
    );

    const current = db.items[0];
    if (!current) throw new Error("missing item");
    current.title = "Updated elsewhere";
    await queryClient.invalidateQueries({ queryKey: ["items", itemA] });

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /Updated elsewhere/,
      }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(document.title).toBe("#34 Updated elsewhere · Assemble"),
    );
  });

  it("keeps the fallback title while the item request is pending", async () => {
    seed([item(itemA, "Rate-limit login", { number: 34 })]);
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items/:itemId", async () => {
        await gate;
        const row = db.items[0];
        return HttpResponse.json({ ...row, createdBy: db.user.displayName });
      }),
    );
    renderApp(`/items/${itemA}`);
    try {
      expect(await screen.findByRole("status")).toHaveTextContent(
        "Loading item…",
      );
      expect(document.title).toBe("Item · Assemble");
      release();
      await waitFor(() =>
        expect(document.title).toBe("#34 Rate-limit login · Assemble"),
      );
    } finally {
      release();
    }
  });

  it("keeps the fallback title when the item is missing", async () => {
    db.authenticated = true;
    renderApp("/items/00000000-0000-4000-8000-000000000099");

    expect(
      await screen.findByRole("heading", { name: "Item not found" }),
    ).toBeInTheDocument();
    expect(document.title).toBe("Item · Assemble");
  });

  it("keeps the fallback title when the item request fails", async () => {
    seed([item(itemA, "Rate-limit login", { number: 34 })]);
    server.use(
      http.get("/api/items/:itemId", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    renderApp(`/items/${itemA}`);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the item.",
    );
    expect(document.title).toBe("Item · Assemble");
  });

  it("keeps the fallback title when the item request is unauthorized", async () => {
    seed([item(itemA, "Secret title", { number: 34 })]);
    server.use(
      http.get("/api/items/:itemId", () =>
        HttpResponse.json(
          { error: { code: "unauthenticated", message: "Sign in required" } },
          { status: 401 },
        ),
      ),
    );
    renderApp(`/items/${itemA}`);

    expect(
      await screen.findByRole("link", { name: "Sign in" }),
    ).toBeInTheDocument();
    expect(document.title).not.toContain("Secret title");
    await waitFor(() => expect(document.title).toBe("Sign in · Assemble"));
  });

  it("keeps the fallback title after a network error", async () => {
    seed([item(itemA, "Rate-limit login", { number: 34 })]);
    server.use(http.get("/api/items/:itemId", () => HttpResponse.error()));
    renderApp(`/items/${itemA}`);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the item.",
    );
    expect(document.title).toBe("Item · Assemble");
  });

  it("shows the loaded title after a failed load is retried", async () => {
    seed([item(itemA, "Rate-limit login", { number: 34 })]);
    let calls = 0;
    server.use(
      http.get("/api/items/:itemId", () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: "internal", message: "nope" } },
            { status: 500 },
          );
        }
        const row = db.items[0];
        return HttpResponse.json({ ...row, createdBy: db.user.displayName });
      }),
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemA}`);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the item.",
    );
    expect(document.title).toBe("Item · Assemble");
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() =>
      expect(document.title).toBe("#34 Rate-limit login · Assemble"),
    );
  });

  it("resets the tab title while the next item is loading", async () => {
    seed([
      item(itemA, "Alpha", { number: 34 }),
      item(itemB, "Beta", { number: 35 }),
    ]);
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const { router } = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));

    server.use(
      http.get("/api/items/:itemId", async ({ params }) => {
        if (String(params.itemId) === itemB) await gate;
        const row = db.items.find(
          (entry) => entry.id === String(params.itemId),
        );
        if (!row) {
          return HttpResponse.json(
            { error: { code: "not_found", message: "item not found" } },
            { status: 404 },
          );
        }
        return HttpResponse.json({ ...row, createdBy: db.user.displayName });
      }),
    );

    try {
      await router.navigate({
        to: "/items/$itemId",
        params: { itemId: itemB },
      });
      expect(await screen.findByRole("status")).toHaveTextContent(
        "Loading item…",
      );
      expect(document.title).toBe("Item · Assemble");
      expect(document.title).not.toContain("Alpha");
      release();
      await waitFor(() => expect(document.title).toBe("#35 Beta · Assemble"));
    } finally {
      release();
    }
  });

  it("keeps the fallback title when the next item fails to load", async () => {
    seed([
      item(itemA, "Alpha", { number: 34 }),
      item(itemB, "Beta", { number: 35 }),
    ]);
    const { router } = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));

    server.use(
      http.get("/api/items/:itemId", ({ params }) => {
        if (String(params.itemId) === itemB) {
          return HttpResponse.json(
            { error: { code: "not_found", message: "item not found" } },
            { status: 404 },
          );
        }
        const row = db.items.find(
          (entry) => entry.id === String(params.itemId),
        );
        return HttpResponse.json({ ...row, createdBy: db.user.displayName });
      }),
    );

    await router.navigate({
      to: "/items/$itemId",
      params: { itemId: itemB },
    });
    expect(
      await screen.findByRole("heading", { name: "Item not found" }),
    ).toBeInTheDocument();
    expect(document.title).toBe("Item · Assemble");
    expect(document.title).not.toContain("Alpha");
  });

  it("shows a cached item title when switching back to it", async () => {
    seed([
      item(itemA, "Alpha", { number: 34 }),
      item(itemB, "Beta", { number: 35 }),
    ]);
    const { router } = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));

    await router.navigate({
      to: "/items/$itemId",
      params: { itemId: itemB },
    });
    await waitFor(() => expect(document.title).toBe("#35 Beta · Assemble"));

    await router.navigate({
      to: "/items/$itemId",
      params: { itemId: itemA },
    });
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));
  });

  it("restores the other route title after leaving the item page", async () => {
    seed([item(itemA, "Alpha", { number: 34 })]);
    const user = userEvent.setup();
    renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));

    await user.click(screen.getByRole("link", { name: "Back to Board" }));
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("Board · Assemble"));
  });

  it("keeps baseline titles on the other signed-in routes", async () => {
    seed([item(itemA, "Alpha", { number: 34 })]);
    const { router } = renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("Board · Assemble"));

    await router.navigate({ to: "/line" });
    await waitFor(() => expect(document.title).toBe("Line · Assemble"));

    await router.navigate({
      to: "/line/$stationId",
      params: { stationId },
    });
    await waitFor(() => expect(document.title).toBe("Station · Assemble"));

    await router.navigate({ to: "/settings" });
    await waitFor(() => expect(document.title).toBe("Settings · Assemble"));
  });

  it("keeps the loaded item title when the conversation query changes", async () => {
    seed([item(itemA, "Alpha", { number: 34 })]);
    const { router } = renderApp(`/items/${itemA}`);
    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));

    await router.navigate({
      to: "/items/$itemId",
      params: { itemId: itemA },
      search: { conversation: "open" },
    });
    expect(router.state.location.search).toEqual({ conversation: "open" });
    expect(document.title).toBe("#34 Alpha · Assemble");
  });

  it("does not fetch extra item data to set the tab title", async () => {
    seed([item(itemA, "Alpha", { number: 34 })]);
    const paths = watchItemGets();
    renderApp(`/items/${itemA}`);

    expect(
      await screen.findByRole("heading", { level: 1, name: /Alpha/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(document.title).toBe("#34 Alpha · Assemble"));
    await waitFor(() => {
      expect(paths.some((path) => path === `/api/items/${itemA}`)).toBe(true);
    });
    expect(paths.filter((path) => path === `/api/items/${itemA}`)).toHaveLength(
      1,
    );
    expect(paths.every((path) => path.startsWith(`/api/items/${itemA}`))).toBe(
      true,
    );
  });
});
