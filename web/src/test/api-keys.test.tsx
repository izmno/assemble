import type { QueryClient } from "@tanstack/react-query";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it, vi } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { ApiKey, CreatedApiKey } from "@/lib/api/types";
import { formatDate } from "@/lib/format";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const nameMessage = "Name must be 1 to 64 characters.";
const limitMessage = "You have 10 of 10 keys. Delete one to create another.";
const csrf = {
  [CSRF_HEADER]: CSRF_VALUE,
  "content-type": "application/json",
};

function apiKey(overrides: Partial<ApiKey> = {}): ApiKey {
  return {
    id: "6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b",
    name: "ci-bot",
    prefix: "asm_k3Jf",
    createdAt: "2026-12-11T12:00:00.000Z",
    expiresAt: "2027-03-11T12:00:00.000Z",
    lastUsedAt: null,
    ...overrides,
  };
}

function daysAgo(days: number) {
  const now = new Date();
  return new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate() - days,
    12,
  ).toISOString();
}

function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function cached(queryClient: QueryClient) {
  const queries = queryClient.getQueryCache().getAll();
  const mutations = queryClient.getMutationCache().getAll();
  return JSON.stringify({
    queries: queries.map((query) => query.state.data),
    mutations: mutations.map((mutation) => mutation.state.data),
  });
}

async function renderSettings() {
  db.authenticated = true;
  const view = renderApp("/settings");
  const user = userEvent.setup();
  await screen.findByRole("heading", { name: "Settings" });
  return { user, ...view };
}

async function click(user: UserEvent, name: string, root?: HTMLElement) {
  const scope = root ? within(root) : screen;
  await user.click(scope.getByRole("button", { name }));
}

async function openCreate(user: UserEvent) {
  await click(user, "Create key");
  return screen.findByRole("dialog", { name: "Create API key" });
}

async function pasteName(user: UserEvent, dialog: HTMLElement, value: string) {
  const input = within(dialog).getByLabelText("Name");
  if (value) {
    await user.click(input);
    await user.paste(value);
  }
  return input;
}

function watchCreates() {
  const bodies: unknown[] = [];
  const pending: Promise<void>[] = [];
  const listener = (event: { request: Request }) => {
    const url = new URL(event.request.url);
    if (
      event.request.method !== "POST" ||
      url.pathname !== "/api/me/api-keys"
    ) {
      return;
    }
    pending.push(
      event.request
        .clone()
        .json()
        .then(
          (body) => {
            bodies.push(body);
          },
          () => undefined,
        ),
    );
  };
  server.events.on("request:start", listener);
  return {
    bodies,
    flush: () => Promise.all(pending),
    stop: () => server.events.removeListener("request:start", listener),
  };
}

function rows(root: HTMLElement) {
  return within(root).getAllByRole("row").slice(1);
}

describe("API keys card", () => {
  it("shows the card under the unchanged profile", async () => {
    await renderSettings();
    expect(await screen.findByText("You have no API keys yet.")).toBeVisible();
    const profile = screen.getByText("Profile");
    const title = screen.getByText("API keys");
    const order = Node.DOCUMENT_POSITION_FOLLOWING;
    expect(profile.compareDocumentPosition(title) & order).toBeTruthy();
    expect(screen.getByLabelText("Display name")).toHaveValue("Ada Lovelace");
    expect(screen.getByText("ada@assemble.dev")).toBeVisible();
    expect(screen.getByText(/Treat them like passwords/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Create key" })).toBeEnabled();
    expect(screen.getByRole("link", { name: "Line" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Board" })).toBeVisible();
  });

  it("lists keys in server order without the secret", async () => {
    const createdAt = "2026-01-01T00:00:00.000Z";
    const listed = [
      apiKey({ name: "first", prefix: "asm_aaaa", createdAt }),
      apiKey({
        id: "22222222-2222-4222-8222-222222222222",
        name: "second",
        prefix: "asm_bbbb",
        createdAt: "2026-12-11T00:00:00.000Z",
        lastUsedAt: daysAgo(2),
      }),
    ];
    server.use(
      http.get("/api/me/api-keys", () =>
        HttpResponse.json({ apiKeys: listed }),
      ),
    );
    await renderSettings();
    const table = await screen.findByRole("table", { name: "API keys" });
    const [first, second] = rows(table);
    if (!first || !second) throw new Error("missing key");
    expect(first).toHaveTextContent("first");
    expect(first).toHaveTextContent("asm_aaaa...");
    expect(first).toHaveTextContent(formatDate(createdAt));
    expect(first).toHaveTextContent("Never");
    expect(within(first).getByRole("time")).toHaveAttribute(
      "dateTime",
      createdAt,
    );
    expect(second).toHaveTextContent("second");
    expect(second).toHaveTextContent("asm_bbbb...");
    expect(second).toHaveTextContent("2 days ago");
    expect(table).not.toHaveTextContent("asm_k3Jf9");
    expect(table).not.toHaveTextContent("2027");
    expect(
      within(table).getByRole("button", { name: "Delete first" }),
    ).toBeVisible();
    expect(
      within(table).getByRole("columnheader", { name: "Actions" }),
    ).toHaveClass("sr-only");
    expect(table).toHaveClass("block", "sm:table");
    expect(first).toHaveClass("block", "sm:table-row");
    const cell = within(first).getAllByRole("cell")[0];
    if (!cell) throw new Error("missing cell");
    expect(cell).toHaveClass("sm:table-cell");
  });

  it("shows a loading status until the list arrives", async () => {
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/me/api-keys", async () => {
        await gate;
        return HttpResponse.json({ apiKeys: [] });
      }),
    );
    await renderSettings();
    expect(screen.getByText("Loading API keys…")).toHaveAttribute(
      "role",
      "status",
    );
    release();
    expect(await screen.findByText("You have no API keys yet.")).toBeVisible();
  });

  it("shows a load error and retries", async () => {
    let calls = 0;
    server.use(
      http.get("/api/me/api-keys", () => {
        calls += 1;
        if (calls === 1)
          return failure(500, "unavailable", "API keys are unavailable.");
        return HttpResponse.json({ apiKeys: [apiKey()] });
      }),
    );
    const { user } = await renderSettings();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("API keys are unavailable.");
    expect(calls).toBe(1);
    await click(user, "Retry", alert);
    expect(
      await screen.findByRole("table", { name: "API keys" }),
    ).toHaveTextContent("ci-bot");
    expect(calls).toBe(2);
  });

  it("sends a signed-in user to sign in when the list is unauthorized", async () => {
    server.use(
      http.get("/api/me/api-keys", () =>
        failure(401, "unauthenticated", "Sign in required"),
      ),
    );
    await renderSettings();
    const link = await screen.findByRole("link", { name: "Sign in" });
    const href = decodeURIComponent(link.getAttribute("href") ?? "");
    expect(href).toContain("redirect=/settings");
    expect(
      screen.queryByRole("heading", { name: "Settings" }),
    ).not.toBeInTheDocument();
  });

  it.each([
    ["empty", ""],
    ["blank", "   "],
    ["65 characters", "a".repeat(65)],
    ["65 emoji", "😀".repeat(65)],
  ])("rejects a %s name without a request", async (_label, value) => {
    let posts = 0;
    server.use(
      http.post("/api/me/api-keys", () => {
        posts += 1;
        return failure(400, "invalid_request", "nope");
      }),
    );
    const { user } = await renderSettings();
    await screen.findByText("You have no API keys yet.");
    const dialog = await openCreate(user);
    const input = await pasteName(user, dialog, value);
    await click(user, "Create key", dialog);
    const alert = within(dialog).getByRole("alert");
    expect(alert).toHaveTextContent(nameMessage);
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAttribute("aria-describedby", "api-key-name-error");
    expect(alert).toHaveAttribute("id", "api-key-name-error");
    expect(posts).toBe(0);
    if (value !== "") return;
    await click(user, "Cancel", dialog);
    const again = await openCreate(user);
    expect(within(again).getByLabelText("Name")).toHaveValue("");
    expect(within(again).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("accepts 64 code points", async () => {
    const { user } = await renderSettings();
    await screen.findByText("You have no API keys yet.");
    const dialog = await openCreate(user);
    await pasteName(user, dialog, "😀".repeat(64));
    await click(user, "Create key", dialog);
    expect(
      await screen.findByRole("dialog", { name: "Your new API key" }),
    ).toBeVisible();
  });

  it("keeps a failed create open with the server message or the limit", async () => {
    const cases = [
      [400, "invalid_request", "Name is reserved.", true],
      [409, "limit_reached", "limit", false],
      [500, "internal", "The key service is down.", false],
    ] as const;
    const { user } = await renderSettings();
    await screen.findByText("You have no API keys yet.");
    for (const [status, code, message, field] of cases) {
      let release = () => {};
      const gate = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.post("/api/me/api-keys", async () => {
          await gate;
          return failure(status, code, message);
        }),
      );
      const dialog = await openCreate(user);
      const input = await pasteName(user, dialog, "  ci-bot  ");
      await click(user, "Create key", dialog);
      expect(
        within(dialog).getByRole("button", { name: "Creating…" }),
      ).toBeDisabled();
      release();
      const expected = code === "limit_reached" ? limitMessage : message;
      expect(await within(dialog).findByRole("alert")).toHaveTextContent(
        expected,
      );
      expect(input).toHaveValue("  ci-bot  ");
      if (field) expect(input).toHaveAttribute("aria-invalid", "true");
      else expect(input).not.toHaveAttribute("aria-invalid");
      await click(user, "Cancel", dialog);
    }
  });

  it("shows a new key once, then lists it first", async () => {
    db.apiKeys = [
      apiKey({
        name: "legacy",
        prefix: "asm_leg1",
        createdAt: "2020-01-01T00:00:00.000Z",
        lastUsedAt: daysAgo(2),
      }),
    ];
    const posts = watchCreates();
    try {
      const { user, queryClient } = await renderSettings();
      await screen.findByRole("button", { name: "Delete legacy" });
      const dialog = await openCreate(user);
      await pasteName(user, dialog, "  ci-bot  ");
      await click(user, "Create key", dialog);
      const reveal = await screen.findByRole("dialog", {
        name: "Your new API key",
      });
      await posts.flush();
      expect(posts.bodies).toEqual([{ name: "ci-bot" }]);
      expect(reveal).toHaveTextContent("Copy this key now.");
      expect(within(reveal).getByRole("note")).toBeVisible();
      const created = within(reveal).getByText(/^asm_/).textContent ?? "";
      expect(created.length).toBeGreaterThan(8);
      const copy = within(reveal).getByRole("button", { name: "Copy" });
      await waitFor(() => expect(copy).toHaveFocus());
      await user.keyboard("{Escape}");
      fireEvent.pointerDown(document.body, {
        button: 0,
        bubbles: true,
        cancelable: true,
      });
      expect(
        screen.getByRole("dialog", { name: "Your new API key" }),
      ).toBeVisible();
      await click(user, "Copy", reveal);
      expect(
        await within(reveal).findByRole("button", { name: "Copied" }),
      ).toBeVisible();
      expect(await navigator.clipboard.readText()).toBe(created);
      expect(cached(queryClient)).not.toContain(created);
      expect(JSON.stringify(sessionStorage)).not.toContain(created);
      expect(JSON.stringify(localStorage)).not.toContain(created);
      await click(user, "Done", reveal);
      await waitFor(() =>
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
      );
      expect(document.body.textContent).not.toContain(created);
      const table = await screen.findByRole("table", { name: "API keys" });
      const [createdRow, legacyRow] = rows(table);
      if (!createdRow || !legacyRow) throw new Error("missing key");
      expect(createdRow).toHaveTextContent("ci-bot");
      expect(createdRow).toHaveTextContent("Never");
      expect(createdRow).toHaveTextContent(`${created.slice(0, 8)}...`);
      expect(createdRow).not.toHaveTextContent(created);
      expect(legacyRow).toHaveTextContent("legacy");
      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: "Create key" }),
        ).toHaveFocus(),
      );
    } finally {
      posts.stop();
    }
  });

  it("shows a fallback when copy fails", async () => {
    const { user } = await renderSettings();
    await screen.findByText("You have no API keys yet.");
    const write = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockRejectedValue(new Error("denied"));
    const dialog = await openCreate(user);
    await pasteName(user, dialog, "ci-bot");
    await click(user, "Create key", dialog);
    const reveal = await screen.findByRole("dialog", {
      name: "Your new API key",
    });
    await click(user, "Copy", reveal);
    const copyError = "Copy failed. Select the key and copy it yourself.";
    expect(await within(reveal).findByRole("alert")).toHaveTextContent(
      copyError,
    );
    expect(within(reveal).getByText(/^asm_/)).toBeVisible();
    write.mockRestore();
  });

  it("disables create at ten keys", async () => {
    db.apiKeys = Array.from({ length: 10 }, (_, index) =>
      apiKey({
        id: `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`,
        name: `key-${index}`,
        createdAt: new Date(Date.UTC(2026, 0, index + 1)).toISOString(),
      }),
    );
    await renderSettings();
    expect(
      await screen.findAllByRole("button", { name: /^Delete / }),
    ).toHaveLength(10);
    expect(screen.getByRole("button", { name: "Create key" })).toBeDisabled();
    expect(screen.getByText(limitMessage)).toBeVisible();
  });

  it("deletes a key, reports a missing key, and keeps a cancelled key", async () => {
    db.apiKeys = [
      apiKey(),
      apiKey({
        id: "33333333-3333-4333-8333-333333333333",
        name: "other",
        prefix: "asm_oth1",
      }),
    ];
    const { user } = await renderSettings();
    await click(
      user,
      "Delete ci-bot",
      await screen.findByRole("table", { name: "API keys" }),
    );
    let confirm = await screen.findByRole("alertdialog", {
      name: 'Delete API key "ci-bot"?',
    });
    expect(confirm).toHaveTextContent("This cannot be undone.");
    expect(
      within(confirm).getByRole("button", { name: "Delete key" }),
    ).toHaveAttribute("data-variant", "destructive");
    await click(user, "Cancel", confirm);
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Delete ci-bot" }),
      ).toHaveFocus(),
    );
    await click(user, "Delete ci-bot");
    confirm = await screen.findByRole("alertdialog");
    await click(user, "Delete key", confirm);
    expect(await screen.findByText("API key deleted")).toBeVisible();
    await waitFor(() => {
      expect(
        screen.queryByRole("button", { name: "Delete ci-bot" }),
      ).not.toBeInTheDocument();
    });
    expect(screen.getByRole("button", { name: "Delete other" })).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Create key" })).toHaveFocus(),
    );
    server.use(
      http.delete("/api/me/api-keys/:keyId", () => {
        db.apiKeys = [];
        return failure(404, "not_found", "missing");
      }),
    );
    await click(user, "Delete other");
    await click(user, "Delete key", await screen.findByRole("alertdialog"));
    expect(
      await screen.findByText("This API key no longer exists."),
    ).toBeVisible();
    expect(await screen.findByText("You have no API keys yet.")).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Create key" })).toHaveFocus(),
    );
  });

  it("keeps the delete dialog open when delete fails", async () => {
    db.apiKeys = [apiKey()];
    server.use(
      http.delete("/api/me/api-keys/:keyId", () =>
        failure(500, "internal", "The key could not be deleted."),
      ),
    );
    const { user } = await renderSettings();
    await screen.findByRole("button", { name: "Delete ci-bot" });
    await click(user, "Delete ci-bot");
    const confirm = await screen.findByRole("alertdialog");
    await click(user, "Delete key", confirm);
    expect(await within(confirm).findByRole("alert")).toHaveTextContent(
      "The key could not be deleted.",
    );
    expect(confirm).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Delete ci-bot", hidden: true }),
    ).toBeVisible();
  });
});

describe("API key mocks", () => {
  async function post(name: unknown, headers: HeadersInit = csrf) {
    return fetch("/api/me/api-keys", {
      method: "POST",
      headers,
      body: JSON.stringify({ name }),
    });
  }

  it("requires a session and rejects a bad create", async () => {
    expect((await fetch("/api/me/api-keys")).status).toBe(401);
    expect((await post("ci-bot")).status).toBe(401);
    const removed = await fetch("/api/me/api-keys/x", {
      method: "DELETE",
      headers: csrf,
    });
    expect(removed.status).toBe(401);
    db.authenticated = true;
    expect((await fetch("/api/me/api-keys")).status).toBe(200);
    const forbidden = await post("ci-bot", {
      "content-type": "application/json",
    });
    expect(forbidden.status).toBe(403);
    expect(
      (await fetch("/api/me/api-keys/x", { method: "DELETE" })).status,
    ).toBe(403);
    const bodies = [
      "{",
      "[]",
      "{}",
      '{"name":1}',
      '{"name":" "}',
      `{"name":"${"a".repeat(65)}"}`,
      `{"name":"${"😀".repeat(65)}"}`,
    ];
    for (const body of bodies) {
      const response = await fetch("/api/me/api-keys", {
        method: "POST",
        headers: csrf,
        body,
      });
      expect(response.status).toBe(400);
      expect((await response.json()).error.code).toBe("invalid_request");
    }
  });

  it("creates, lists newest first, enforces the limit, and deletes", async () => {
    db.authenticated = true;
    db.apiKeys = [
      apiKey({ name: "older", createdAt: "2020-01-01T00:00:00.000Z" }),
    ];
    const emoji = "😀".repeat(64);
    const first = (await (await post(` ${emoji} `)).json()) as CreatedApiKey;
    expect(first.secret.startsWith("asm_")).toBe(true);
    expect(first.prefix).toBe(first.secret.slice(0, 8));
    expect(first.lastUsedAt).toBeNull();
    expect(first.name).toBe(emoji);
    const second = (await (await post("  ci-bot  ")).json()) as CreatedApiKey;
    expect(second.name).toBe("ci-bot");
    const list = (await (await fetch("/api/me/api-keys")).json()) as {
      apiKeys: ApiKey[];
    };
    expect(list.apiKeys.map((key) => key.name).slice(0, 2)).toEqual([
      "ci-bot",
      emoji,
    ]);
    expect(JSON.stringify(list)).not.toContain(first.secret);
    db.apiKeys = Array.from({ length: 10 }, (_, index) =>
      apiKey({
        id: `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`,
        name: `key-${index}`,
      }),
    );
    const limited = await post("extra");
    expect(limited.status).toBe(409);
    expect((await limited.json()).error.code).toBe("limit_reached");
    const missing = await fetch("/api/me/api-keys/missing", {
      method: "DELETE",
      headers: csrf,
    });
    expect(missing.status).toBe(404);
    const id = db.apiKeys[0]?.id ?? "";
    const gone = await fetch(`/api/me/api-keys/${id}`, {
      method: "DELETE",
      headers: csrf,
    });
    expect(gone.status).toBe(204);
    expect(db.apiKeys).toHaveLength(9);
  });
});
