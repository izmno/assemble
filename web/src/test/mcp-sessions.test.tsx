import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, describe, expect, it } from "vitest";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import { mcpSessionsQueryKey } from "@/lib/api/mcp-sessions";
import type { McpSession, McpSessionList } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { formatRelativeTime } from "@/lib/relative-time";
import { db, type MockMcpSession } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const assistantId = "a1111111-1111-4111-8111-111111111111";
const editorId = "b2222222-2222-4222-8222-222222222222";
const missingId = "d4444444-4444-4444-8444-444444444444";
const assistantButton = "Disconnect Example Assistant";
const loadError = "Could not load MCP sessions.";

afterEach(() => {
  toast.dismiss();
});

function session(overrides: Partial<MockMcpSession> = {}): MockMcpSession {
  return {
    id: assistantId,
    clientName: "Example Assistant",
    clientVersion: "1.2.3",
    connectedAt: "2026-12-01T15:04:00.000Z",
    lastActivityAt: new Date(Date.now() - 2 * 60_000).toISOString(),
    ...overrides,
  };
}
function listed(row: MockMcpSession, status: McpSession["status"]): McpSession {
  return { ...row, status };
}
function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}
function ago(ms: number) {
  return new Date(Date.now() - ms).toISOString();
}
function editorRow() {
  return session({
    id: editorId,
    clientName: "Sample Editor",
    clientVersion: "0.9.0",
  });
}
async function renderSettings() {
  db.authenticated = true;
  const view = renderApp("/settings");
  const user = userEvent.setup();
  await screen.findByRole("heading", { name: "Settings" });
  return { user, ...view };
}
async function openAssistant(user: UserEvent) {
  await user.click(
    await screen.findByRole("button", { name: assistantButton }),
  );
  return screen.findByRole("alertdialog", {
    name: "Disconnect Example Assistant?",
  });
}
function watchDeletes() {
  let count = 0;
  const listener = (event: { request: Request }) => {
    if (event.request.method === "DELETE") count += 1;
  };
  server.events.on("request:start", listener);
  return {
    get count() {
      return count;
    },
    stop: () => server.events.removeListener("request:start", listener),
  };
}
describe("MCP sessions card", () => {
  it("sits under the profile and API keys cards", async () => {
    await renderSettings();
    const profile = screen.getByText("Profile");
    const keys = screen.getByText("API keys");
    const title = screen.getByRole("heading", { name: "MCP sessions" });
    const order = Node.DOCUMENT_POSITION_FOLLOWING;
    expect(profile.compareDocumentPosition(keys) & order).toBeTruthy();
    expect(keys.compareDocumentPosition(title) & order).toBeTruthy();
    expect(screen.getByText(/Names are reported by the tool/)).toBeVisible();
    expect(screen.getByLabelText("Display name")).toHaveValue("Ada Lovelace");
    expect(screen.getByText("ada@assemble.dev")).toBeVisible();
  });
  it("lists reported names, versions, and server status", async () => {
    const editor = session({
      id: editorId,
      clientName: "Sample Editor",
      clientVersion: null,
      connectedAt: "2026-11-01T08:30:00.000Z",
      lastActivityAt: ago(3 * 24 * 60 * 60 * 1000),
    });
    const unknown = session({
      id: "c3333333-3333-4333-8333-333333333333",
      clientName: "   ",
      clientVersion: null,
      lastActivityAt: ago(5 * 60 * 60 * 1000),
    });
    server.use(
      http.get("/api/me/mcp-sessions", () =>
        HttpResponse.json({
          sessions: [
            listed(editor, "active"),
            listed(session(), "idle"),
            listed(unknown, "idle"),
          ],
        }),
      ),
    );
    await renderSettings();
    const list = await screen.findByRole("list", { name: "MCP sessions" });
    const rows = within(list).getAllByRole("listitem");
    const first = rows[0];
    const second = rows[1];
    const third = rows[2];
    if (!first || !second || !third) throw new Error("missing session");
    expect(first).toHaveTextContent("Sample Editor");
    expect(first).toHaveTextContent("Active");
    expect(first).not.toHaveTextContent(/\d+\.\d+/);
    expect(first).toHaveClass("flex-col", "sm:flex-row");
    const times = within(first).getAllByRole("time");
    const connected = times[0];
    const activity = times[1];
    if (!connected || !activity) throw new Error("missing time");
    expect(connected).toHaveTextContent(
      `Connected ${formatLastSaved(editor.connectedAt)}`,
    );
    expect(connected).toHaveAttribute("dateTime", editor.connectedAt);
    expect(connected).toHaveAttribute(
      "title",
      new Date(editor.connectedAt).toLocaleString(),
    );
    expect(activity).toHaveTextContent(
      `last activity ${formatRelativeTime(editor.lastActivityAt)}`,
    );
    expect(activity).toHaveAttribute("dateTime", editor.lastActivityAt);
    expect(activity).toHaveAttribute(
      "title",
      new Date(editor.lastActivityAt).toLocaleString(),
    );
    expect(second).toHaveTextContent("Example Assistant");
    expect(second).toHaveTextContent("Idle");
    expect(within(second).getByText("1.2.3")).toHaveClass(
      "text-muted-foreground",
    );
    expect(within(third).getByTitle("Reported by the tool")).toHaveTextContent(
      "Unknown client",
    );
    expect(screen.getByText("Updated just now")).toBeVisible();
    expect(list.textContent ?? "").not.toMatch(/agent|human|oauth|api key/i);
  });
  it("shows placeholders, then the empty state", async () => {
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/me/mcp-sessions", async () => {
        await gate;
        return HttpResponse.json({ sessions: [] });
      }),
    );
    await renderSettings();
    const status = screen.getByText("Loading MCP sessions");
    expect(status).toHaveAttribute("role", "status");
    expect(status).toHaveClass("sr-only");
    const card = status.closest("[data-slot=card]");
    expect(card?.querySelectorAll(".animate-pulse.bg-muted")).toHaveLength(2);
    release();
    expect(await screen.findByText("No MCP sessions yet.")).toBeVisible();
    expect(screen.getByText(/When an AI tool connects/)).toHaveClass(
      "text-muted-foreground",
    );
    expect(screen.queryByText("Loading MCP sessions")).not.toBeInTheDocument();
  });
  it("retries a load error and follows 401 to sign-in", async () => {
    let calls = 0;
    server.use(
      http.get("/api/me/mcp-sessions", () => {
        calls += 1;
        if (calls === 1) return failure(500, "unavailable", "nope");
        return HttpResponse.json({ sessions: [listed(session(), "active")] });
      }),
    );
    const { user } = await renderSettings();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(loadError);
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Example Assistant")).toBeVisible();
    expect(calls).toBe(2);
    cleanup();
    server.use(
      http.get("/api/me/mcp-sessions", () =>
        failure(401, "unauthenticated", "Sign in required"),
      ),
    );
    db.authenticated = true;
    renderApp("/settings");
    const link = await screen.findByRole("link", { name: "Sign in" });
    const href = decodeURIComponent(link.getAttribute("href") ?? "");
    expect(href).toContain("redirect=/settings");
    expect(screen.queryByRole("heading", { name: "Settings" })).toBeNull();
    expect(screen.queryByText(loadError)).toBeNull();
  });
  it("polls in the foreground and keeps the last list", async () => {
    db.mcpSessions = [session()];
    const { queryClient } = await renderSettings();
    await screen.findByRole("list", { name: "MCP sessions" });
    const options = queryClient
      .getQueryCache()
      .find({ queryKey: mcpSessionsQueryKey })?.observers[0]?.options;
    expect(options?.refetchInterval).toBe(30_000);
    expect(options?.refetchIntervalInBackground).not.toBe(true);
    db.mcpSessions = [session(), editorRow()];
    await queryClient.refetchQueries({ queryKey: mcpSessionsQueryKey });
    expect(await screen.findByText("Sample Editor")).toBeVisible();
    expect(screen.queryByText("Loading MCP sessions")).toBeNull();
    server.use(
      http.get("/api/me/mcp-sessions", () =>
        failure(500, "unavailable", "nope"),
      ),
    );
    await queryClient
      .refetchQueries({ queryKey: mcpSessionsQueryKey })
      .catch(() => undefined);
    expect(screen.getByText("Example Assistant")).toBeVisible();
    expect(screen.getByText("Sample Editor")).toBeVisible();
    expect(screen.queryByText(loadError)).toBeNull();
  });
  it("closes on Escape or cancel without a request", async () => {
    db.mcpSessions = [session()];
    const { user } = await renderSettings();
    const deletes = watchDeletes();
    try {
      const dialog = await openAssistant(user);
      expect(dialog).toHaveTextContent(/must be approved again/);
      await user.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
      const again = await openAssistant(user);
      await user.click(within(again).getByRole("button", { name: "Cancel" }));
      await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
      expect(deletes.count).toBe(0);
      expect(
        screen.getByRole("button", { name: assistantButton }),
      ).toHaveFocus();
    } finally {
      deletes.stop();
    }
  });
  it("disconnects one session and leaves the others", async () => {
    db.mcpSessions = [session(), editorRow()];
    const seen: { id?: string; header?: string | null } = {};
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.delete(
        "/api/me/mcp-sessions/:sessionId",
        async ({ params, request }) => {
          seen.id = String(params.sessionId);
          seen.header = request.headers.get(CSRF_HEADER);
          await gate;
          const id = String(params.sessionId);
          db.mcpSessions = db.mcpSessions.filter((row) => row.id !== id);
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    const { user } = await renderSettings();
    const dialog = await openAssistant(user);
    await user.click(
      within(dialog).getByRole("button", { name: "Disconnect" }),
    );
    const pending = await within(dialog).findByRole("button", {
      name: "Disconnecting…",
    });
    expect(pending).toBeDisabled();
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }),
    ).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(dialog).toBeVisible();
    expect(seen).toMatchObject({ id: assistantId, header: CSRF_VALUE });
    release();
    expect(
      await screen.findByText("Disconnected Example Assistant"),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: assistantButton })).toBeNull();
    expect(
      screen.getByRole("button", { name: "Disconnect Sample Editor" }),
    ).toBeVisible();
    expect(screen.getByRole("heading", { name: "MCP sessions" })).toHaveFocus();
  });
  it("treats a missing session as already disconnected", async () => {
    db.mcpSessions = [session()];
    server.use(
      http.delete("/api/me/mcp-sessions/:sessionId", ({ params }) => {
        const id = String(params.sessionId);
        db.mcpSessions = db.mcpSessions.filter((row) => row.id !== id);
        return failure(404, "not_found", "session not found");
      }),
    );
    const { user } = await renderSettings();
    const dialog = await openAssistant(user);
    await user.click(
      within(dialog).getByRole("button", { name: "Disconnect" }),
    );
    expect(await screen.findByText("Already disconnected")).toBeVisible();
    expect(screen.queryByRole("button", { name: assistantButton })).toBeNull();
    expect(screen.getByText("No MCP sessions yet.")).toBeVisible();
  });
  it("keeps the row when disconnect fails", async () => {
    db.mcpSessions = [session()];
    server.use(
      http.delete("/api/me/mcp-sessions/:sessionId", () =>
        failure(500, "internal", "nope"),
      ),
    );
    const { user } = await renderSettings();
    const dialog = await openAssistant(user);
    await user.click(
      within(dialog).getByRole("button", { name: "Disconnect" }),
    );
    expect(
      await screen.findByText("Could not disconnect. Try again."),
    ).toBeVisible();
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByRole("button", { name: assistantButton })).toHaveFocus();
  });
});
describe("MCP session mocks", () => {
  it("requires a session, a header, and a known id", async () => {
    expect((await fetch("/api/me/mcp-sessions")).status).toBe(401);
    db.authenticated = true;
    db.mcpSessions = [
      session({
        id: editorId,
        clientName: "Old Tool",
        lastActivityAt: ago(10 * 60_000),
      }),
      session({
        clientName: "Future Tool",
        lastActivityAt: new Date(Date.now() + 60_000).toISOString(),
      }),
    ];
    const body = (await (
      await fetch("/api/me/mcp-sessions")
    ).json()) as McpSessionList;
    expect(body.sessions.map((row) => [row.clientName, row.status])).toEqual([
      ["Future Tool", "active"],
      ["Old Tool", "idle"],
    ]);
    const forbidden = await fetch(`/api/me/mcp-sessions/${editorId}`, {
      method: "DELETE",
    });
    expect(forbidden.status).toBe(403);
    const missing = await fetch(`/api/me/mcp-sessions/${missingId}`, {
      method: "DELETE",
      headers: { [CSRF_HEADER]: CSRF_VALUE },
    });
    expect(missing.status).toBe(404);
    expect((await missing.json()).error.message).toBe("session not found");
    const removed = await fetch(`/api/me/mcp-sessions/${editorId}`, {
      method: "DELETE",
      headers: { [CSRF_HEADER]: CSRF_VALUE },
    });
    expect(removed.status).toBe(204);
    expect(db.mcpSessions).toHaveLength(1);
  });
});
