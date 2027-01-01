import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import { moveStation, removeStation } from "@/lib/api/stations";
import type {
  Agent,
  ApiKey,
  Line,
  LineCounts,
  LineWorker,
  Project,
  ProjectRules,
  Station,
  StationConfig,
} from "@/lib/api/types";
import { sanitizeRedirect } from "@/lib/redirect";
import {
  db,
  type MockArtifact,
  type MockItem,
  type MockMcpSession,
  type MockMessage,
  type MockStoredDocument,
} from "./db";
import { decisionHandlers, recordDecision } from "./decisions";
import {
  forgetLinks,
  linkHandlers,
  raiseUpstreamChanged,
  withLinks,
} from "./links";

const maxStations = 20;
const maxLines = 20;
const maxLineName = 64;
const maxApiKeys = 10;
const maxProjects = 100;
const maxAgents = 100;
const maxAgentName = 80;
const maxAgentInstructions = 10_000;
const maxArtifactBytes = 10_485_760;
const builtinMarkdownTypeId = "00000000-0000-4000-8000-000000000001";
const builtinHtmlTypeId = "00000000-0000-4000-8000-000000000002";
const builtinPdfTypeId = "00000000-0000-4000-8000-000000000003";
const mockPdfBytes = `%PDF-1.1
1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj
2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj
3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources<< /Font<< /F1 5 0 R >> >> >>endobj
4 0 obj<< /Length 44 >>stream
BT /F1 24 Tf 72 720 Td (Pan the map) Tj ET
endstream
endobj
5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj
trailer<< /Root 1 0 R >>
%%EOF
`;
const maxProjectName = 64;
const maxProjectDescription = 500;
const maxProjectRules = 10_000;
const itemStatuses = new Set([
  "in_progress",
  "inspecting",
  "awaiting_review",
  "changes_requested",
  "done",
  "rejected",
]);

let reviewGate: Promise<void> | null = null;

export function holdReview(gate: Promise<void> | null) {
  reviewGate = gate;
}

function error(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function hasCsrf(request: Request): boolean {
  return request.headers.get(CSRF_HEADER) === CSRF_VALUE;
}

function session(request: Request | null) {
  if (!db.authenticated) {
    return error(401, "unauthenticated", "Sign in required");
  }
  if (request && !hasCsrf(request)) {
    return error(403, "forbidden", "X-Requested-With: assemble is required");
  }
  return null;
}

function byNewest(a: ApiKey, b: ApiKey) {
  if (a.createdAt === b.createdAt) return 0;
  return a.createdAt < b.createdAt ? 1 : -1;
}

const activeWindowMs = 5 * 60 * 1000;

function byLatestActivity(a: MockMcpSession, b: MockMcpSession) {
  if (a.lastActivityAt === b.lastActivityAt) return 0;
  return a.lastActivityAt < b.lastActivityAt ? 1 : -1;
}

function mcpSessionStatus(lastActivityAt: string, now = Date.now()) {
  const elapsed = now - new Date(lastActivityAt).getTime();
  return elapsed <= activeWindowMs ? "active" : "idle";
}

async function readKeyName(request: Request) {
  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return null;
  }
  if (!body || typeof body !== "object" || Array.isArray(body)) return null;
  const name = (body as { name?: unknown }).name;
  if (typeof name !== "string") return null;
  const trimmed = name.trim();
  if ([...trimmed].length < 1 || [...trimmed].length > 64) return null;
  return trimmed;
}

function makeSecret() {
  const alphabet =
    "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789";
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  let rest = "";
  for (const byte of bytes) {
    rest += alphabet[byte % alphabet.length] ?? "a";
  }
  return `asm_${rest}`;
}

function gate(request: Request) {
  if (!db.authenticated) {
    return error(401, "unauthenticated", "Sign in required");
  }
  if (!hasCsrf(request)) {
    return error(403, "forbidden", "X-Requested-With: assemble is required");
  }
  return null;
}

export const handlers = [
  http.get("/auth/login", ({ request }) => {
    const redirect = sanitizeRedirect(
      new URL(request.url).searchParams.get("redirect"),
    );
    db.authenticated = true;
    return HttpResponse.redirect(
      new URL(redirect, request.url).toString(),
      302,
    );
  }),

  http.post("/auth/logout", ({ request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "X-Requested-With: assemble is required");
    }
    db.authenticated = false;
    return new HttpResponse(null, { status: 204 });
  }),

  http.get("/api/version", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({ version: "v0.1.5" });
  }),

  http.get("/api/me", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json(db.user);
  }),

  http.patch("/api/me", async ({ request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "X-Requested-With: assemble is required");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      body = undefined;
    }
    const displayName =
      body && typeof body === "object" && "displayName" in body
        ? body.displayName
        : undefined;
    if (typeof displayName !== "string") {
      return error(400, "invalid", "displayName is required");
    }
    db.user = { ...db.user, displayName };
    return HttpResponse.json(db.user);
  }),

  http.get("/api/me/api-keys", () => {
    const denied = session(null);
    if (denied) return denied;
    const apiKeys = [...db.apiKeys].sort(byNewest);
    return HttpResponse.json({ apiKeys });
  }),

  http.post("/api/me/api-keys", async ({ request }) => {
    const denied = session(request);
    if (denied) return denied;
    const name = await readKeyName(request);
    if (!name) return error(400, "invalid_request", "invalid request");
    if (db.apiKeys.length >= maxApiKeys) {
      return error(409, "limit_reached", "you have 10 of 10 keys");
    }
    const secret = makeSecret();
    const created: ApiKey = {
      id: crypto.randomUUID(),
      name,
      prefix: secret.slice(0, 8),
      createdAt: new Date().toISOString(),
      expiresAt: new Date(Date.now() + 90 * 24 * 60 * 60 * 1000).toISOString(),
      lastUsedAt: null,
    };
    db.apiKeys = [created, ...db.apiKeys];
    return HttpResponse.json({ ...created, secret }, { status: 201 });
  }),

  http.delete("/api/me/api-keys/:keyId", ({ params, request }) => {
    const denied = session(request);
    if (denied) return denied;
    const keyId = String(params.keyId);
    if (!db.apiKeys.some((key) => key.id === keyId)) {
      return error(404, "not_found", "API key not found");
    }
    db.apiKeys = db.apiKeys.filter((key) => key.id !== keyId);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get("/api/me/mcp-sessions", () => {
    const denied = session(null);
    if (denied) return denied;
    const sessions = [...db.mcpSessions]
      .sort(byLatestActivity)
      .map((row) => ({ ...row, status: mcpSessionStatus(row.lastActivityAt) }));
    return HttpResponse.json({ sessions });
  }),

  http.delete("/api/me/mcp-sessions/:sessionId", ({ params, request }) => {
    const denied = session(request);
    if (denied) return denied;
    const sessionId = String(params.sessionId);
    if (!db.mcpSessions.some((row) => row.id === sessionId)) {
      return error(404, "not_found", "session not found");
    }
    db.mcpSessions = db.mcpSessions.filter((row) => row.id !== sessionId);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get("/api/events", () => {
    const denied = session(null);
    if (denied) return denied;
    // Stay open. A finished 200 makes the browser reconnect every few seconds.
    const stream = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode("retry: 3000\n\n"));
      },
    });
    return new HttpResponse(stream, {
      headers: {
        "Content-Type": "text/event-stream",
        "Cache-Control": "no-cache",
      },
    });
  }),

  http.get("/api/lines", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({ lines: listedLines() });
  }),

  http.post("/api/lines", async ({ request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const parsed = await readLineBody(request, true);
    if (!parsed.ok || parsed.name === undefined) {
      return error(400, "invalid_request", "invalid request");
    }
    const lines = persistListedLines();
    if (lines.length >= maxLines) {
      return error(400, "invalid_request", "invalid request");
    }
    if (lineNameTaken(lines, parsed.name)) {
      return error(409, "name_taken", "a line with this name already exists");
    }
    if (parsed.copyFrom && !lines.some((line) => line.id === parsed.copyFrom)) {
      return error(400, "invalid_request", "invalid request");
    }
    const created: Line = {
      id: crypto.randomUUID(),
      name: parsed.name,
      createdAt: new Date().toISOString(),
    };
    db.lines = [...lines, created];
    if (parsed.copyFrom) {
      copyStationsFrom(parsed.copyFrom, created.id, created.createdAt);
    }
    return HttpResponse.json(created, { status: 201 });
  }),

  http.patch("/api/lines/:lineId", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const parsed = await readLineBody(request, false);
    if (!parsed.ok) return error(400, "invalid_request", "invalid request");
    const lines = persistListedLines();
    const current = lines.find((row) => row.id === String(params.lineId));
    if (!current) {
      return error(404, "not_found", "line not found");
    }
    const name = parsed.name ?? current.name;
    if (lineNameTaken(lines, name, current.id)) {
      return error(409, "name_taken", "a line with this name already exists");
    }
    const updated: Line = { ...current, name };
    db.lines = lines.map((row) => (row.id === current.id ? updated : row));
    return HttpResponse.json(updated);
  }),

  http.get("/api/stations", ({ request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const lineId = new URL(request.url).searchParams.get("lineId");
    const lines = listedLines();
    const firstId = lines[0]?.id;
    const stations = [...db.stations].map(withStationDefaults);
    if (!lineId) {
      return HttpResponse.json({
        stations: stations
          .filter((station) => station.lineId === firstId)
          .sort((a, b) => a.position - b.position),
      });
    }
    if (lineId === "all") {
      const order = new Map(lines.map((line, index) => [line.id, index]));
      return HttpResponse.json({
        stations: stations.sort((a, b) => {
          const lineDiff =
            (order.get(a.lineId ?? "") ?? 0) - (order.get(b.lineId ?? "") ?? 0);
          if (lineDiff !== 0) return lineDiff;
          return a.position - b.position;
        }),
      });
    }
    if (!lines.some((line) => line.id === lineId)) {
      return error(404, "not_found", "line not found");
    }
    return HttpResponse.json({
      stations: stations
        .filter((station) => station.lineId === lineId)
        .sort((a, b) => a.position - b.position),
    });
  }),

  http.post("/api/stations", async ({ request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "X-Requested-With: assemble is required");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid request");
    }
    const parsed = parseCreate(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const lines = listedLines();
    const firstId = lines[0]?.id;
    const lineId =
      parsed.lineId === undefined || parsed.lineId === null
        ? firstId
        : parsed.lineId;
    if (!lineId || !lines.some((line) => line.id === lineId)) {
      return error(400, "invalid_request", "invalid request");
    }
    const all = [...db.stations].map(withStationDefaults);
    const stations = all
      .filter((station) => station.lineId === lineId)
      .sort((a, b) => a.position - b.position);
    const others = all.filter((station) => station.lineId !== lineId);
    const name = parsed.name.trim();
    const artifact = parsed.artifact.trim();
    if (
      [...name].length < 1 ||
      [...name].length > 64 ||
      [...artifact].length < 1 ||
      [...artifact].length > 64
    ) {
      return error(
        400,
        "invalid_request",
        "name and artifact must be 1 to 64 characters",
      );
    }
    if (
      stations.some(
        (station) => station.name.toLowerCase() === name.toLowerCase(),
      )
    ) {
      return error(
        409,
        "name_taken",
        "a station with this name already exists",
      );
    }
    if (stations.length >= maxStations) {
      return error(400, "invalid_request", "the line already has 20 stations");
    }
    const position = parsed.position ?? stations.length + 1;
    if (
      !Number.isInteger(position) ||
      position < 1 ||
      position > stations.length + 1
    ) {
      return error(400, "invalid_request", "position is out of range");
    }
    const created: Station = {
      id: crypto.randomUUID(),
      name,
      artifact,
      position,
      lineId,
      wipLimit: parsed.wipLimit ?? null,
      worker: null,
      createdAt: new Date().toISOString(),
    };
    const next = stations.map((station) =>
      station.position >= position
        ? { ...station, position: station.position + 1 }
        : station,
    );
    next.push(created);
    next.sort((a, b) => a.position - b.position);
    db.stations = [...others, ...next];
    return HttpResponse.json(withStationDefaults(created), { status: 201 });
  }),

  http.patch("/api/stations/:stationId", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid request");
    }
    const parsed = parseUpdate(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const name = parsed.name === undefined ? undefined : parsed.name.trim();
    const artifact =
      parsed.artifact === undefined ? undefined : parsed.artifact.trim();
    const stationId = String(params.stationId);
    const all = [...db.stations].map(withStationDefaults);
    const current = all.find((station) => station.id === stationId);
    if (!current) return error(404, "not_found", "station not found");
    const lineId = current.lineId;
    const stations = all
      .filter((station) => station.lineId === lineId)
      .sort((a, b) => a.position - b.position);
    const others = all.filter((station) => station.lineId !== lineId);
    if (
      name !== undefined &&
      stations.some(
        (station) =>
          station.id !== stationId &&
          station.name.toLowerCase() === name.toLowerCase(),
      )
    ) {
      return error(
        409,
        "name_taken",
        "a station with this name already exists",
      );
    }
    const position = parsed.position ?? current.position;
    if (position < 1 || position > stations.length) {
      return error(400, "invalid_request", "position is out of range");
    }
    const moved = moveStation({ stations }, stationId, position).stations.map(
      (station) => {
        if (station.id !== stationId) return station;
        const next: Station = {
          ...station,
          name: name ?? station.name,
          artifact: artifact ?? station.artifact,
        };
        if (parsed.wipLimit !== undefined) next.wipLimit = parsed.wipLimit;
        return next;
      },
    );
    if (parsed.workerId !== undefined) {
      const assigned = assignWorker(moved, stationId, parsed.workerId);
      if (!assigned.ok) return error(400, "invalid_request", assigned.message);
      db.stations = [...others, ...assigned.stations];
    } else {
      db.stations = [...others, ...moved];
    }
    const saved = db.stations.find((station) => station.id === stationId);
    if (!saved) return error(404, "not_found", "station not found");
    return HttpResponse.json(withStationDefaults(saved));
  }),

  http.delete("/api/stations/:stationId", ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const stationId = String(params.stationId);
    const all = [...db.stations].map(withStationDefaults);
    const current = all.find((station) => station.id === stationId);
    if (!current) {
      return error(404, "not_found", "station not found");
    }
    const lineStations = all.filter(
      (station) => station.lineId === current.lineId,
    );
    const others = all.filter((station) => station.lineId !== current.lineId);
    db.stations = [
      ...others,
      ...removeStation({ stations: lineStations }, stationId).stations,
    ];
    const configs = db.configs;
    delete configs[stationId];
    db.configs = configs;
    const history = db.history;
    delete history[stationId];
    db.history = history;
    return new HttpResponse(null, { status: 204 });
  }),

  http.get("/api/stations/:stationId/config", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stationId = String(params.stationId);
    if (!db.stations.some((station) => station.id === stationId)) {
      return error(404, "not_found", "station not found");
    }
    return HttpResponse.json(configFor(stationId));
  }),

  http.put("/api/stations/:stationId/config", async ({ params, request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "X-Requested-With: assemble is required");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stationId = String(params.stationId);
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid request");
    }
    const parsed = parseConfig(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    if (!db.stations.some((station) => station.id === stationId)) {
      return error(404, "not_found", "station not found");
    }
    const current = configFor(stationId);
    if (parsed.config.revision !== current.revision) {
      return error(409, "revision_conflict", "the configuration was changed");
    }
    const written = writeBuilder(stationId, parsed.config.builder.instructions);
    if (!written.ok) return error(400, "invalid_request", written.message);
    const saved: StationConfig = {
      ...parsed.config,
      builder: { instructions: parsed.config.builder.instructions },
      revision: current.revision + 1,
      updatedAt: new Date().toISOString(),
    };
    db.configs = { ...db.configs, [stationId]: saved };
    recordRevision(stationId, current, saved);
    propagateSharedBuilder(stationId, saved);
    return HttpResponse.json(configFor(stationId));
  }),

  http.get("/api/stations/:stationId/config/history", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stationId = String(params.stationId);
    if (!db.stations.some((station) => station.id === stationId)) {
      return error(404, "not_found", "station not found");
    }
    const revisions = [...(db.history[stationId] ?? [])]
      .reverse()
      .slice(0, 100)
      .map((row) => ({
        revision: row.config.revision,
        savedBy: row.savedBy,
        savedAt: row.savedAt,
        changed: row.changed,
      }));
    return HttpResponse.json({ revisions });
  }),

  http.get(
    "/api/stations/:stationId/config/history/:revision",
    ({ params }) => {
      if (!db.authenticated) {
        return error(401, "unauthenticated", "Sign in required");
      }
      const stationId = String(params.stationId);
      if (!db.stations.some((station) => station.id === stationId)) {
        return error(404, "not_found", "station not found");
      }
      const revision = Number(params.revision);
      if (!Number.isInteger(revision)) {
        return error(400, "invalid_request", "invalid request");
      }
      const row = (db.history[stationId] ?? []).find(
        (item) => item.config.revision === revision,
      );
      if (!row) return error(404, "not_found", "revision not found");
      return HttpResponse.json(row.config);
    },
  ),

  http.get("/api/items", ({ request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const params = new URL(request.url).searchParams;
    const q = (params.get("q") ?? "").trim().toLowerCase();
    const statuses = (params.get("status") ?? "").split(",").filter(Boolean);
    if (statuses.some((status) => !itemStatuses.has(status))) {
      return error(400, "invalid_request", "invalid status");
    }
    const stationId = params.get("stationId");
    const projectId = params.get("projectId");
    const matches = db.items.filter((item) => {
      if (stationId === "inbox" && item.stationId != null) return false;
      if (stationId && stationId !== "inbox" && item.stationId !== stationId) {
        return false;
      }
      if (projectId === "none" && item.project) return false;
      if (projectId && projectId !== "none" && item.project?.id !== projectId) {
        return false;
      }
      if (
        statuses.length > 0 &&
        !statuses.includes(item.status ?? "in_progress")
      ) {
        return false;
      }
      if (!q) return true;
      const text = `${item.title}\n${item.description ?? ""}`.toLowerCase();
      return text.includes(q) || (/^\d+$/.test(q) && String(item.number) === q);
    });
    const paged = params.has("limit") || params.has("cursor");
    const limit = Number(params.get("limit") ?? 200);
    const start = Number(params.get("cursor") ?? 0);
    if (!Number.isInteger(limit) || limit < 1 || limit > 200) {
      return error(400, "invalid_request", "invalid limit");
    }
    if (!Number.isInteger(start) || start < 0) {
      return error(400, "invalid_request", "invalid cursor");
    }
    const end = start + limit;
    return HttpResponse.json({
      items: matches.slice(start, end).map((item) => ({
        ...withLinks(item, false),
        createdBy: db.user.displayName,
      })),
      nextCursor: paged && end < matches.length ? String(end) : null,
    });
  }),

  http.post("/api/items", async ({ request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "missing X-Requested-With header");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    if (!body || typeof body !== "object" || Array.isArray(body)) {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const record = body as Record<string, unknown>;
    for (const key of Object.keys(record)) {
      if (
        key !== "title" &&
        key !== "description" &&
        key !== "source" &&
        key !== "stationId" &&
        key !== "projectId"
      ) {
        return error(400, "invalid_request", "invalid request");
      }
    }
    if (typeof record.title !== "string" || record.title.trim() === "") {
      return error(400, "invalid_request", "title is required");
    }
    const title = record.title.trim();
    if ([...title].length > 200) {
      return error(
        400,
        "invalid_request",
        "title must be at most 200 characters",
      );
    }
    let description: string | null = null;
    if (record.description != null && record.description !== "") {
      if (typeof record.description !== "string") {
        return error(400, "invalid_request", "invalid request");
      }
      if ([...record.description].length > 50000) {
        return error(
          400,
          "invalid_request",
          "description must be at most 50000 characters",
        );
      }
      description = record.description;
    }
    let source: string | null = null;
    if (typeof record.source === "string" && record.source.trim() !== "") {
      source = record.source.trim();
      if (!validSource(source)) {
        return error(
          400,
          "invalid_request",
          "source must be an absolute http or https URL",
        );
      }
    } else if (record.source != null && record.source !== "") {
      return error(400, "invalid_request", "invalid request");
    }
    let stationId: string | null = null;
    if (record.stationId != null) {
      if (typeof record.stationId !== "string" || record.stationId === "") {
        return error(400, "invalid_request", "stationId must be a station id");
      }
      const known = db.stations.some(
        (station) => station.id === record.stationId,
      );
      if (!known) {
        return error(
          400,
          "invalid_request",
          "stationId must be a station on the line",
        );
      }
      stationId = record.stationId;
    }
    const assigned = assignedProject(record.projectId);
    if (!assigned.ok) {
      return error(
        400,
        "invalid_request",
        "projectId must name a stored project",
      );
    }
    const createdAt = new Date().toISOString();
    const item: MockItem = {
      id: crypto.randomUUID(),
      number: nextItemNumber(),
      title,
      description,
      source,
      createdAt,
      stationId,
      status: "in_progress",
      statusChangedAt: createdAt,
      revision: 1,
      properties: {},
      project: assigned.project,
    };
    db.items = [item, ...db.items].slice(0, 200);
    return HttpResponse.json(
      { ...withLinks(item, false), createdBy: db.user.displayName },
      { status: 201 },
    );
  }),

  http.get("/api/items/:itemId", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const key = String(params.itemId);
    if (rejectedItemNumber(key)) {
      return error(
        400,
        "invalid_request",
        "item number must be a positive integer without leading zeros",
      );
    }
    const item = itemByRouteKey(key);
    if (!item) return error(404, "not_found", "item not found");
    return HttpResponse.json({
      ...withLinks(item, true),
      createdBy: db.user.displayName,
    });
  }),

  http.put("/api/items/:itemId/properties", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const parsed = propertiesPatch(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    const merged = mergeProperties(item.properties ?? {}, parsed.patch);
    if (!merged.ok) return error(400, "invalid_request", merged.message);
    const updated: MockItem = { ...item, properties: merged.properties };
    db.items = db.items.map((row) => (row.id === itemId ? updated : row));
    return HttpResponse.json({ ...updated, createdBy: db.user.displayName });
  }),

  http.post("/api/items/:itemId/reject", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const parsed = parsedReason(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    if ((item.status ?? "in_progress") === "rejected") {
      return error(409, "already_rejected", "item is already rejected");
    }
    const now = new Date().toISOString();
    db.priorStatus = {
      ...db.priorStatus,
      [itemId]: item.status ?? "in_progress",
    };
    const updated: MockItem = {
      ...item,
      status: "rejected",
      statusChangedAt: now,
      rejectedAt: now,
      claim: null,
    };
    db.items = db.items.map((row) => (row.id === itemId ? updated : row));
    const note: MockMessage = {
      id: crypto.randomUUID(),
      stationId: item.stationId ?? null,
      kind: "comment",
      role: "human",
      author: db.user.displayName,
      body: `Rejected: ${parsed.reason}`,
      replyTo: null,
      resolved: false,
      createdAt: now,
    };
    db.messages = {
      ...db.messages,
      [itemId]: [...(db.messages[itemId] ?? []), note],
    };
    return HttpResponse.json({ ...updated, createdBy: db.user.displayName });
  }),

  http.post("/api/items/:itemId/reopen", ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    if ((item.status ?? "in_progress") !== "rejected") {
      return error(409, "not_rejected", "item is not rejected");
    }
    const now = new Date().toISOString();
    const status = db.priorStatus[itemId] ?? "in_progress";
    const prior = { ...db.priorStatus };
    delete prior[itemId];
    db.priorStatus = prior;
    const updated: MockItem = {
      ...item,
      status,
      statusChangedAt: now,
      rejectedAt: null,
    };
    db.items = db.items.map((row) => (row.id === itemId ? updated : row));
    return HttpResponse.json({ ...updated, createdBy: db.user.displayName });
  }),

  http.delete("/api/items/:itemId", ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    if ((db.artifacts[itemId] ?? []).length > 0) {
      return error(409, "has_history", "item has history; reject it instead");
    }
    forgetItem(itemId);
    return new HttpResponse(null, { status: 204 });
  }),

  http.patch("/api/items/:itemId", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    if (!body || typeof body !== "object" || Array.isArray(body)) {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const record = body as Record<string, unknown>;
    for (const key of Object.keys(record)) {
      if (
        key !== "revision" &&
        key !== "title" &&
        key !== "description" &&
        key !== "source" &&
        key !== "projectId"
      ) {
        return error(400, "invalid_request", "invalid request");
      }
    }
    if (
      typeof record.revision !== "number" ||
      !Number.isInteger(record.revision) ||
      record.revision < 1
    ) {
      return error(400, "invalid_request", "revision is required");
    }
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    const current = textRevision(item);
    if (record.revision !== current) {
      return error(409, "stale_revision", "item was changed by someone else");
    }
    const next = editedText(item, record);
    if (!next.ok) return error(400, "invalid_request", next.message);
    const assigned =
      "projectId" in record
        ? assignedProject(record.projectId)
        : { ok: true as const, project: item.project ?? null };
    if (!assigned.ok) {
      return error(
        400,
        "invalid_request",
        "projectId must name a stored project",
      );
    }
    const projectChanged =
      "projectId" in record &&
      (assigned.project?.id ?? null) !== (item.project?.id ?? null);
    if (!next.changed && !projectChanged) {
      return HttpResponse.json({
        ...withLinks({ ...item, revision: current }, false),
        createdBy: db.user.displayName,
      });
    }
    const now = new Date().toISOString();
    if (next.changed) {
      db.itemRevisions = {
        ...db.itemRevisions,
        [itemId]: [
          {
            revision: current,
            title: item.title,
            description: item.description ?? null,
            source: item.source ?? null,
            editedBy: db.user.displayName,
            editedAt: now,
          },
          ...(db.itemRevisions[itemId] ?? []),
        ],
      };
    }
    const updated: MockItem = {
      ...item,
      title: next.title,
      description: next.description,
      source: next.source,
      revision: next.changed ? current + 1 : current,
      project: assigned.project,
    };
    db.items = db.items.map((row) => (row.id === itemId ? updated : row));
    return HttpResponse.json({
      ...withLinks(updated, false),
      createdBy: db.user.displayName,
    });
  }),

  http.get("/api/items/:itemId/revisions", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    const revisions = [...(db.itemRevisions[itemId] ?? [])]
      .sort((a, b) => b.revision - a.revision)
      .slice(0, 100);
    return HttpResponse.json({ revisions });
  }),

  http.get("/api/items/:itemId/send-backs", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    const sendBacks = db.sendBacks
      .filter((row) => row.itemId === itemId)
      .sort((a, b) => {
        if (a.at === b.at) return 0;
        return a.at < b.at ? 1 : -1;
      })
      .map((row) => ({
        fromStationId: row.fromStationId,
        targetStationId: row.toStationId,
        at: row.at,
      }));
    return HttpResponse.json({ sendBacks });
  }),

  http.get("/api/artifact-types", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({
      types: [
        {
          id: builtinMarkdownTypeId,
          name: "markdown",
          kind: "markdown",
          version: 1,
          mediaType: "text/markdown",
          maxBytes: null,
          createdBy: null,
          createdAt: "2026-01-01T00:00:00.000Z",
        },
        {
          id: builtinHtmlTypeId,
          name: "html",
          kind: "html",
          version: 1,
          mediaType: "text/html",
          maxBytes: null,
          createdBy: null,
          createdAt: "2026-01-01T00:00:00.000Z",
        },
        {
          id: builtinPdfTypeId,
          name: "pdf",
          kind: "pdf",
          version: 1,
          mediaType: "application/pdf",
          maxBytes: null,
          createdBy: null,
          createdAt: "2026-01-01T00:00:00.000Z",
        },
      ],
    });
  }),

  http.post("/api/artifacts", async ({ request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "missing X-Requested-With header");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const mediaTypeHeader = request.headers.get("content-type") ?? "";
    const mediaTypeName = mediaTypeHeader.split(";")[0]?.trim().toLowerCase();
    if (mediaTypeName === "application/pdf") {
      const bytes = new Uint8Array(await request.arrayBuffer());
      if (bytes.byteLength > maxArtifactBytes) {
        return error(413, "too_large", `limit ${maxArtifactBytes} bytes`);
      }
      const prefix = new TextDecoder().decode(bytes.subarray(0, 5));
      if (prefix !== "%PDF-") {
        return error(400, "invalid_request", "invalid request");
      }
      const stored: MockStoredDocument = {
        id: crypto.randomUUID(),
        version: 1,
        typeId: builtinPdfTypeId,
        mediaType: "application/pdf",
        content: "Pan the map",
        sizeBytes: bytes.byteLength,
        createdBy: db.user.displayName,
        createdAt: new Date().toISOString(),
      };
      db.documents = [...db.documents, stored];
      return HttpResponse.json(
        {
          id: stored.id,
          version: stored.version,
          typeId: stored.typeId,
          typeVersion: 1,
          mediaType: stored.mediaType,
          sizeBytes: stored.sizeBytes,
          sha256: "0".repeat(64),
          createdBy: stored.createdBy,
          createdAt: stored.createdAt,
        },
        { status: 201 },
      );
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    if (!body || typeof body !== "object" || Array.isArray(body)) {
      return error(400, "invalid_request", "invalid request");
    }
    const record = body as Record<string, unknown>;
    if (typeof record.content !== "string") {
      return error(400, "invalid_request", "invalid request");
    }
    const sizeBytes = new TextEncoder().encode(record.content).length;
    if (sizeBytes > maxArtifactBytes) {
      return error(413, "too_large", `limit ${maxArtifactBytes} bytes`);
    }
    const typeId =
      typeof record.typeId === "string" && record.typeId !== ""
        ? record.typeId
        : builtinMarkdownTypeId;
    const mediaType =
      typeId === builtinHtmlTypeId
        ? "text/html"
        : typeId === builtinPdfTypeId
          ? "application/pdf"
          : typeId === builtinMarkdownTypeId
            ? "text/markdown"
            : null;
    if (mediaType == null) {
      return error(404, "not_found", "artifact type not found");
    }
    if (mediaType === "application/pdf") {
      return error(400, "unsupported_kind", "unsupported kind");
    }
    const stored: MockStoredDocument = {
      id: crypto.randomUUID(),
      version: 1,
      typeId,
      mediaType,
      content: record.content,
      sizeBytes,
      createdBy: db.user.displayName,
      createdAt: new Date().toISOString(),
    };
    db.documents = [...db.documents, stored];
    return HttpResponse.json(
      {
        id: stored.id,
        version: stored.version,
        typeId: stored.typeId,
        typeVersion: 1,
        mediaType: stored.mediaType,
        sizeBytes: stored.sizeBytes,
        sha256: "0".repeat(64),
        createdBy: stored.createdBy,
        createdAt: stored.createdAt,
      },
      { status: 201 },
    );
  }),

  http.get("/api/items/:itemId/artifacts", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    const artifacts = [...(db.artifacts[itemId] ?? [])]
      .sort(byNewestArtifact)
      .slice(0, 500)
      .map(toArtifactSummary);
    return HttpResponse.json({ artifacts });
  }),

  http.get("/api/items/:itemId/artifacts/:version", ({ params, request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stationId = new URL(request.url).searchParams.get("stationId");
    if (stationId == null || stationId.trim() === "") {
      return error(400, "invalid_request", "stationId must be a station id");
    }
    const version = versionNumber(String(params.version));
    if (version == null) {
      return error(
        400,
        "invalid_request",
        "version must be a positive integer",
      );
    }
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    const row = (db.artifacts[itemId] ?? []).find(
      (artifact) =>
        artifact.stationId === stationId && artifact.version === version,
    );
    if (!row) return error(404, "not_found", "artifact not found");
    return HttpResponse.json(toArtifact(row));
  }),

  http.get(
    "/api/artifacts/:artifactId/versions/:version/rendered",
    ({ params }) => {
      if (!db.authenticated) {
        return error(401, "unauthenticated", "Sign in required");
      }
      const version = versionNumber(String(params.version));
      if (version == null) {
        return error(
          400,
          "invalid_request",
          "version must be a positive integer",
        );
      }
      const row = findStoredDocument(String(params.artifactId), version);
      if (!row) return error(404, "not_found", "artifact not found");
      if (row.mediaType === "application/pdf") {
        return error(
          400,
          "unsupported_kind",
          "PDF documents cannot be rendered",
        );
      }
      const html =
        row.documentHtml ??
        `<!doctype html><html><body><p>${row.content}</p></body></html>`;
      return new HttpResponse(html, {
        headers: { "content-type": "text/html; charset=utf-8" },
      });
    },
  ),

  http.get(
    "/api/artifacts/:artifactId/versions/:version/raw",
    ({ params, request }) => {
      if (!db.authenticated) {
        return error(401, "unauthenticated", "Sign in required");
      }
      const version = versionNumber(String(params.version));
      if (version == null) {
        return error(
          400,
          "invalid_request",
          "version must be a positive integer",
        );
      }
      const download = new URL(request.url).searchParams.get("download");
      if (download != null && download !== "true" && download !== "false") {
        return error(400, "invalid_request", "download must be true or false");
      }
      const row = findStoredDocument(String(params.artifactId), version);
      if (!row) return error(404, "not_found", "artifact not found");
      if (row.mediaType === "application/pdf") {
        const headers: Record<string, string> = {
          "content-type": "application/pdf",
          "content-security-policy": "frame-ancestors 'self'",
        };
        if (download === "true") {
          headers["content-disposition"] =
            `attachment; filename="artifact-${params.artifactId}-v${version}.pdf"`;
        }
        return new HttpResponse(row.documentPdf ?? mockPdfBytes, { headers });
      }
      const body =
        row.mediaType === "text/html"
          ? (row.documentHtml ?? row.content)
          : row.content;
      const headers: Record<string, string> = {
        "content-type":
          row.mediaType === "text/html"
            ? "text/plain; charset=utf-8"
            : "text/markdown; charset=utf-8",
      };
      if (download === "true") {
        const ext = row.mediaType === "text/html" ? "html" : "md";
        headers["content-disposition"] =
          `attachment; filename="artifact-${params.artifactId}-v${version}.${ext}"`;
      }
      return new HttpResponse(body, { headers });
    },
  ),

  http.post(
    "/api/items/:itemId/artifacts/:version/inspection",
    async ({ params, request }) => {
      if (!hasCsrf(request)) {
        return error(403, "forbidden", "missing X-Requested-With header");
      }
      if (!db.authenticated) {
        return error(401, "unauthenticated", "Sign in required");
      }
      let body: unknown;
      try {
        body = await request.json();
      } catch {
        return error(400, "invalid_request", "invalid JSON body");
      }
      if (!body || typeof body !== "object" || Array.isArray(body)) {
        return error(400, "invalid_request", "invalid request");
      }
      const record = body as {
        verdict?: unknown;
        findings?: unknown;
        summary?: unknown;
      };
      if (record.verdict !== "pass" && record.verdict !== "findings") {
        return error(
          400,
          "invalid_request",
          "verdict must be pass or findings",
        );
      }
      const verdict: "pass" | "findings" = record.verdict;
      const findings = Array.isArray(record.findings) ? record.findings : [];
      const parsedFindings: { severity: "major" | "minor"; text: string }[] =
        [];
      for (const row of findings) {
        if (!row || typeof row !== "object" || Array.isArray(row)) {
          return error(400, "invalid_request", "invalid request");
        }
        const finding = row as { severity?: unknown; text?: unknown };
        if (
          (finding.severity !== "major" && finding.severity !== "minor") ||
          typeof finding.text !== "string" ||
          finding.text.trim() === ""
        ) {
          return error(400, "invalid_request", "invalid request");
        }
        parsedFindings.push({
          severity: finding.severity,
          text: finding.text,
        });
      }
      const summary =
        typeof record.summary === "string" && record.summary.trim() !== ""
          ? record.summary.trim()
          : null;
      const itemId = String(params.itemId);
      const item = db.items.find((row) => row.id === itemId);
      if (!item) return error(404, "not_found", "item not found");
      const version = versionNumber(String(params.version));
      if (version == null) {
        return error(
          400,
          "invalid_request",
          "version must be a positive integer",
        );
      }
      const stationId = item.stationId;
      if (stationId == null) {
        return error(404, "not_found", "artifact not found");
      }
      const rows = db.artifacts[itemId] ?? [];
      const current = rows.find(
        (artifact) =>
          artifact.stationId === stationId && artifact.version === version,
      );
      if (!current) return error(404, "not_found", "artifact not found");
      const inspection = {
        by: db.user.displayName,
        userId: db.user.id,
        kind: "human" as const,
        verdict,
        findings: parsedFindings,
        summary,
        at: new Date().toISOString(),
      };
      const nextArtifact = {
        ...current,
        inspections: [
          ...(current.inspections ?? []).filter(
            (row) => row.userId !== db.user.id,
          ),
          inspection,
        ],
      };
      db.artifacts = {
        ...db.artifacts,
        [itemId]: rows.map((row) => (row === current ? nextArtifact : row)),
      };
      let messageBody = `Inspection of v${version} (human): ${verdict}.`;
      if (summary) messageBody += `\n\n${summary}`;
      if (parsedFindings.length > 0) {
        messageBody += `\n\n${parsedFindings
          .map((finding) => `- ${finding.severity}: ${finding.text}`)
          .join("\n")}`;
      }
      const stored = {
        id: crypto.randomUUID(),
        stationId,
        kind: "comment" as const,
        role: "inspector" as const,
        author: db.user.displayName,
        body: messageBody,
        replyTo: null,
        resolved: false,
        createdAt: inspection.at,
      };
      db.messages = {
        ...db.messages,
        [itemId]: [...(db.messages[itemId] ?? []), stored],
      };
      if ((item.status ?? "in_progress") === "inspecting") {
        db.items = db.items.map((row) =>
          row.id === itemId
            ? {
                ...row,
                status: "awaiting_review",
                statusChangedAt: inspection.at,
              }
            : row,
        );
      }
      return HttpResponse.json(toArtifact(nextArtifact));
    },
  ),

  http.post("/api/items/:itemId/artifacts", async ({ params, request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "missing X-Requested-With header");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const parsed = parseArtifact(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    const status = item.status ?? "in_progress";
    if (status !== "in_progress" && status !== "changes_requested") {
      return error(
        409,
        "not_accepting_artifact",
        "item is not accepting an artifact",
      );
    }
    let place = item.stationId;
    if (place == null) {
      if (status !== "in_progress") {
        return error(
          409,
          "not_accepting_artifact",
          "item is not accepting an artifact",
        );
      }
      const first = [...db.stations].sort((a, b) => a.position - b.position)[0];
      if (!first) {
        return error(409, "no_stations", "the line has no stations");
      }
      place = first.id;
    }
    const stored = storeArtifact(
      itemId,
      place,
      parsed.content,
      parsed.note,
      parsed.document,
    );
    db.items = db.items.map((row) =>
      row.id === itemId
        ? {
            ...row,
            stationId: place,
            status: "awaiting_review",
            statusChangedAt: stored.createdAt,
          }
        : row,
    );
    raiseUpstreamChanged(itemId, stored.version);
    return HttpResponse.json(toArtifact(stored), { status: 201 });
  }),

  http.get("/api/items/:itemId/messages", ({ params, request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const item = db.items.find((row) => row.id === String(params.itemId));
    if (!item) return error(404, "not_found", "item not found");
    const stationId = messageStation(request, item);
    if (stationId === "invalid") {
      return error(
        400,
        "invalid_request",
        "stationId must be a station id or inbox",
      );
    }
    const messages = (db.messages[item.id] ?? [])
      .filter((message) => message.stationId === stationId)
      .sort(byOldestMessage);
    return HttpResponse.json({ messages });
  }),

  http.post("/api/items/:itemId/messages", async ({ params, request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "X-Requested-With: assemble is required");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const parsed = parseMessage(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    const existing = db.messages[itemId] ?? [];
    let stationId = item.stationId ?? null;
    let replyTo: string | null = null;
    if (parsed.kind === "answer") {
      const question = existing.find(
        (message) => message.id === parsed.replyTo,
      );
      if (question?.kind !== "question") {
        return error(400, "invalid_request", "replyTo must be a question");
      }
      stationId = question.stationId;
      replyTo = question.id;
    }
    const stored: MockMessage = {
      id: crypto.randomUUID(),
      stationId,
      kind: parsed.kind,
      role: "human",
      author: db.user.displayName,
      body: parsed.body,
      replyTo,
      resolved: false,
      createdAt: new Date().toISOString(),
    };
    const next = existing.map((message) =>
      replyTo !== null && message.id === replyTo
        ? { ...message, resolved: true }
        : message,
    );
    next.push(stored);
    db.messages = { ...db.messages, [itemId]: next };
    return HttpResponse.json(stored, { status: 201 });
  }),

  http.post("/api/items/:itemId/review", async ({ params, request }) => {
    if (!hasCsrf(request)) {
      return error(403, "forbidden", "missing X-Requested-With header");
    }
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid JSON body");
    }
    const parsed = parseReview(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    if (!item) return error(404, "not_found", "item not found");
    const stationId = item.stationId;
    if (
      stationId == null ||
      (item.status ?? "in_progress") !== "awaiting_review"
    ) {
      return error(409, "not_reviewable", "item is not awaiting review");
    }
    if (
      parsed.decision === "approve" &&
      (db.messages[itemId] ?? []).some(
        (message) =>
          message.stationId === stationId &&
          message.kind === "question" &&
          !message.resolved,
      )
    ) {
      return error(409, "open_questions", "answer the open question first");
    }
    const line = [...db.stations].sort((a, b) => a.position - b.position);
    if (parsed.decision === "send_back") {
      const targetId = parsed.targetStationId ?? "";
      const fromIndex = line.findIndex((station) => station.id === stationId);
      if (fromIndex < 0) {
        return error(409, "not_reviewable", "item is not awaiting review");
      }
      const targetIndex = line.findIndex((station) => station.id === targetId);
      if (targetIndex < 0 || targetIndex >= fromIndex) {
        return error(
          400,
          "invalid_request",
          "target must be an earlier station on the line",
        );
      }
      const rule = (db.configs[stationId] ?? defaultConfig()).sendBack;
      const allowed =
        rule === "any_earlier" ||
        (rule === "previous_only" && targetIndex === fromIndex - 1);
      if (!allowed) {
        return error(
          409,
          "send_back_not_allowed",
          "this station does not allow sending back to that station",
        );
      }
      if (reviewGate) await reviewGate;
      return applySendBack(
        item,
        itemId,
        stationId,
        targetId,
        parsed.comment ?? "",
        line,
        targetIndex,
      );
    }
    if (reviewGate) await reviewGate;
    const version = (db.artifacts[itemId] ?? [])
      .filter((row) => row.stationId === stationId)
      .reduce((max, row) => Math.max(max, row.version), 0);
    const index = line.findIndex((station) => station.id === stationId);
    const next =
      parsed.decision === "approve" && index >= 0 ? line[index + 1] : undefined;
    const now = new Date().toISOString();
    const updated: MockItem = {
      ...item,
      stationId: next?.id ?? stationId,
      status:
        parsed.decision === "request_changes"
          ? "changes_requested"
          : next
            ? "in_progress"
            : "done",
      statusChangedAt: now,
    };
    db.items = db.items.map((row) => (row.id === itemId ? updated : row));
    recordDecision(itemId, {
      decision: parsed.decision,
      stationId,
      targetStationId: null,
      artifactVersion: version,
      comment: parsed.comment || null,
      at: now,
    });
    const lead =
      parsed.decision === "approve"
        ? `Approved v${version}.`
        : `Requested changes on v${version}.`;
    const note: MockMessage = {
      id: crypto.randomUUID(),
      stationId,
      kind: "comment",
      role: "human",
      author: db.user.displayName,
      body: parsed.comment ? `${lead}\n\n${parsed.comment}` : lead,
      replyTo: null,
      resolved: false,
      createdAt: now,
    };
    db.messages = {
      ...db.messages,
      [itemId]: [...(db.messages[itemId] ?? []), note],
    };
    return HttpResponse.json({ ...updated, createdBy: db.user.displayName });
  }),

  http.get("/api/line/summary", ({ request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const params = new URL(request.url).searchParams;
    const days = params.get("days");
    if (days !== null && !validDays(days)) {
      return error(
        400,
        "invalid_request",
        "days must be an integer from 1 to 30",
      );
    }
    const lineId = params.get("lineId");
    const lines = listedLines();
    if (lineId && !lines.some((line) => line.id === lineId)) {
      return error(404, "not_found", "line not found");
    }
    return HttpResponse.json(
      lineSummary(days === null ? 7 : Number(days), lineId ?? lines[0]?.id),
    );
  }),

  http.get("/api/line/send-backs", ({ request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const params = new URL(request.url).searchParams;
    const fromStationId = params.get("fromStationId");
    const toStationId = params.get("toStationId");
    if (!fromStationId || !toStationId) {
      return error(
        400,
        "invalid_request",
        "fromStationId and toStationId are required",
      );
    }
    const days = params.get("days");
    if (days !== null && !validDays(days)) {
      return error(
        400,
        "invalid_request",
        "days must be an integer from 1 to 30",
      );
    }
    return HttpResponse.json({
      sendBacks: listSendBacks(
        fromStationId,
        toStationId,
        days === null ? 7 : Number(days),
      ),
    });
  }),

  http.get("/api/agents", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({ agents: listedAgents() });
  }),

  http.post("/api/agents", async ({ request }) => {
    const denied = session(request);
    if (denied) return denied;
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid request");
    }
    const parsed = parseCreateAgent(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    if (db.agents.length >= maxAgents) {
      return error(400, "invalid_request", "invalid request");
    }
    if (agentNameTaken(parsed.name)) {
      return error(409, "name_taken", "an agent with this name already exists");
    }
    const created: Agent = {
      id: crypto.randomUUID(),
      name: parsed.name,
      instructions: parsed.instructions,
      revision: 1,
      updatedAt: new Date().toISOString(),
    };
    db.agents = [...db.agents, created];
    return HttpResponse.json(created, { status: 201 });
  }),

  http.patch("/api/agents/:agentId", async ({ params, request }) => {
    const denied = session(request);
    if (denied) return denied;
    const agentId = String(params.agentId);
    let body: unknown;
    try {
      body = await request.json();
    } catch {
      return error(400, "invalid_request", "invalid request");
    }
    const parsed = parseUpdateAgent(body);
    if (!parsed.ok) return error(400, "invalid_request", parsed.message);
    const current = db.agents.find((agent) => agent.id === agentId);
    if (!current) return error(404, "not_found", "agent not found");
    if (parsed.revision !== current.revision) {
      return error(409, "revision_conflict", "the agent was changed");
    }
    const name = parsed.name ?? current.name;
    if (parsed.name !== undefined && agentNameTaken(name, current.id)) {
      return error(409, "name_taken", "an agent with this name already exists");
    }
    const instructions = parsed.instructions ?? current.instructions;
    if (name === current.name && instructions === current.instructions) {
      return HttpResponse.json(current);
    }
    const saved: Agent = {
      ...current,
      name,
      instructions,
      revision: current.revision + 1,
      updatedAt: new Date().toISOString(),
    };
    db.agents = db.agents.map((agent) =>
      agent.id === agentId ? saved : agent,
    );
    if (parsed.name !== undefined) refreshWorkerNames(agentId, name);
    if (instructions !== current.instructions) {
      applyAgentInstructions(agentId, instructions);
    }
    return HttpResponse.json(saved);
  }),

  http.get("/api/projects", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({ projects: listedProjects() });
  }),

  http.post("/api/projects", async ({ request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const parsed = await readProjectBody(request, true);
    if (!parsed.ok || parsed.name === undefined) {
      return error(400, "invalid_request", "invalid request");
    }
    const projects = listedProjects();
    if (projects.length >= maxProjects) {
      return error(400, "invalid_request", "invalid request");
    }
    if (nameTaken(projects, parsed.name)) {
      return error(409, "name_taken", "name taken");
    }
    const created: Project = {
      id: crypto.randomUUID(),
      name: parsed.name,
      description: parsed.description ?? null,
      lineId: parsed.lineId === undefined ? null : parsed.lineId,
      createdAt: new Date().toISOString(),
    };
    db.projects = [...projects, created];
    return HttpResponse.json(created, { status: 201 });
  }),

  http.patch("/api/projects/:projectId", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const parsed = await readProjectBody(request, false);
    if (!parsed.ok) return error(400, "invalid_request", "invalid request");
    const projects = listedProjects();
    const current = projects.find((row) => row.id === String(params.projectId));
    if (!current) {
      return error(404, "not_found", "project not found");
    }
    const name = parsed.name ?? current.name;
    if (nameTaken(projects, name, current.id)) {
      return error(409, "name_taken", "name taken");
    }
    const updated: Project = {
      ...current,
      name,
      description:
        parsed.description === undefined
          ? current.description
          : parsed.description,
      lineId: parsed.lineId === undefined ? current.lineId : parsed.lineId,
    };
    db.projects = projects.map((row) =>
      row.id === current.id ? updated : row,
    );
    return HttpResponse.json(updated);
  }),

  http.get("/api/projects/:projectId/rules", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const projectId = String(params.projectId);
    if (!db.projects.some((row) => row.id === projectId)) {
      return error(404, "not_found", "project not found");
    }
    return HttpResponse.json(currentProjectRules(projectId));
  }),

  http.put("/api/projects/:projectId/rules", async ({ params, request }) => {
    const denied = gate(request);
    if (denied) return denied;
    const parsed = await readProjectRulesBody(request);
    if (!parsed.ok) return error(400, "invalid_request", "invalid request");
    const projectId = String(params.projectId);
    if (!db.projects.some((row) => row.id === projectId)) {
      return error(404, "not_found", "project not found");
    }
    const current = currentProjectRules(projectId);
    if (parsed.revision !== current.revision) {
      return error(409, "stale_revision", "rules were changed by someone else");
    }
    if (parsed.rules === current.rules) {
      return HttpResponse.json(current);
    }
    const saved: ProjectRules = {
      rules: parsed.rules,
      revision: current.revision + 1,
    };
    db.projectRules = { ...db.projectRules, [projectId]: saved };
    const history = db.projectRulesHistory[projectId] ?? [];
    db.projectRulesHistory = {
      ...db.projectRulesHistory,
      [projectId]: [
        ...history,
        {
          revision: saved.revision,
          savedBy: db.user.displayName,
          savedAt: new Date().toISOString(),
          rules: saved.rules,
        },
      ],
    };
    return HttpResponse.json(saved);
  }),

  http.get("/api/projects/:projectId/rules/history", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const projectId = String(params.projectId);
    if (!db.projects.some((row) => row.id === projectId)) {
      return error(404, "not_found", "project not found");
    }
    const revisions = [...(db.projectRulesHistory[projectId] ?? [])]
      .reverse()
      .slice(0, 100)
      .map((row) => ({
        revision: row.revision,
        savedBy: row.savedBy,
        savedAt: row.savedAt,
      }));
    return HttpResponse.json({ revisions });
  }),

  http.get("/api/projects/:projectId/rules/history/:revision", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const projectId = String(params.projectId);
    if (!db.projects.some((row) => row.id === projectId)) {
      return error(404, "not_found", "project not found");
    }
    const revision = Number(params.revision);
    if (!Number.isInteger(revision)) {
      return error(400, "invalid_request", "invalid request");
    }
    const row = (db.projectRulesHistory[projectId] ?? []).find(
      (item) => item.revision === revision,
    );
    if (!row) return error(404, "not_found", "revision not found");
    return HttpResponse.json({ rules: row.rules, revision: row.revision });
  }),

  ...decisionHandlers,
  ...linkHandlers,
];

function assignedProject(
  value: unknown,
): { ok: true; project: MockItem["project"] } | { ok: false } {
  if (value == null) return { ok: true, project: null };
  if (typeof value !== "string" || value === "") return { ok: false };
  const stored = db.projects.find((row) => row.id === value);
  if (!stored) return { ok: false };
  return { ok: true, project: { id: stored.id, name: stored.name } };
}

function listedProjects(): Project[] {
  return [...db.projects].sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: "accent" }),
  );
}

function currentProjectRules(projectId: string): ProjectRules {
  return db.projectRules[projectId] ?? { rules: "", revision: 0 };
}

async function readProjectRulesBody(
  request: Request,
): Promise<{ ok: true; rules: string; revision: number } | { ok: false }> {
  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return { ok: false };
  }
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false };
  }
  const record = body as { rules?: unknown; revision?: unknown };
  for (const key of Object.keys(record)) {
    if (key !== "rules" && key !== "revision") return { ok: false };
  }
  if (typeof record.rules !== "string") return { ok: false };
  if (
    typeof record.revision !== "number" ||
    !Number.isInteger(record.revision) ||
    record.revision < 0
  ) {
    return { ok: false };
  }
  if (Array.from(record.rules).length > maxProjectRules) return { ok: false };
  return { ok: true, rules: record.rules, revision: record.revision };
}

function nameTaken(projects: Project[], name: string, exceptId?: string) {
  const needle = name.toLowerCase();
  return projects.some(
    (row) => row.id !== exceptId && row.name.toLowerCase() === needle,
  );
}

async function readProjectBody(
  request: Request,
  requireName: boolean,
): Promise<
  | {
      ok: true;
      name: string | undefined;
      description: string | null | undefined;
      lineId: string | null | undefined;
    }
  | { ok: false }
> {
  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return { ok: false };
  }
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false };
  }
  const record = body as {
    name?: unknown;
    description?: unknown;
    lineId?: unknown;
  };
  for (const key of Object.keys(record)) {
    if (key !== "name" && key !== "description" && key !== "lineId") {
      return { ok: false };
    }
  }
  let name: string | undefined;
  if ("name" in record) {
    if (typeof record.name !== "string") return { ok: false };
    name = record.name.trim();
    if ([...name].length < 1 || [...name].length > maxProjectName) {
      return { ok: false };
    }
  } else if (requireName) {
    return { ok: false };
  }
  let description: string | null | undefined;
  if ("description" in record) {
    if (record.description === null) {
      description = null;
    } else if (typeof record.description === "string") {
      if (record.description === "") {
        description = null;
      } else if ([...record.description].length > maxProjectDescription) {
        return { ok: false };
      } else {
        description = record.description;
      }
    } else {
      return { ok: false };
    }
  } else if (requireName) {
    description = null;
  }
  let lineId: string | null | undefined;
  if ("lineId" in record) {
    if (record.lineId === null) {
      lineId = null;
    } else if (typeof record.lineId === "string" && record.lineId !== "") {
      const lines = persistListedLines();
      if (!lines.some((line) => line.id === record.lineId)) {
        return { ok: false };
      }
      lineId = record.lineId;
    } else {
      return { ok: false };
    }
  }
  return { ok: true, name, description, lineId };
}

function emptyCounts(): LineCounts {
  return {
    in_progress: 0,
    changes_requested: 0,
    inspecting: 0,
    awaiting_review: 0,
    done: 0,
  };
}

function countStatus(status: string | undefined): keyof LineCounts {
  if (
    status === "in_progress" ||
    status === "changes_requested" ||
    status === "inspecting" ||
    status === "awaiting_review" ||
    status === "done"
  ) {
    return status;
  }
  return "in_progress";
}

function validDays(days: string) {
  return /^(?:[1-9]|[12]\d|30)$/.test(days);
}

function windowStart(days: number) {
  return Date.now() - days * 24 * 60 * 60 * 1000;
}

function rejectedItem(item: MockItem) {
  return item.status === "rejected" || item.rejectedAt != null;
}

function activeClaim(item: MockItem, now: number) {
  const claim = item.claim;
  if (!claim) return false;
  const end = Date.parse(claim.expiresAt);
  return Number.isFinite(end) && end > now;
}

function workingStatus(status: string | undefined) {
  const value = status ?? "in_progress";
  return value !== "done" && value !== "rejected";
}

function itemStartLineId(item: MockItem): string | undefined {
  const first = listedLines()[0]?.id;
  const projectId = item.project?.id;
  if (!projectId) return first;
  const project = db.projects.find((row) => row.id === projectId);
  return project?.lineId ?? first;
}

function lineSummary(days: number, lineId?: string) {
  const stations = [...db.stations]
    .map(withStationDefaults)
    .filter((station) => !lineId || station.lineId === lineId)
    .sort((a, b) => a.position - b.position);
  const counts = new Map(
    stations.map((station) => [station.id, emptyCounts()]),
  );
  const working = new Map(
    stations.map((station) => [station.id, [] as LineWorker[]]),
  );
  const now = Date.now();
  let waiting = 0;
  for (const item of db.items) {
    const stationId = item.stationId;
    if (!stationId) {
      if (!rejectedItem(item) && itemStartLineId(item) === lineId) {
        if (stations.length === 0 || !activeClaim(item, now)) waiting += 1;
      }
      continue;
    }
    const row = counts.get(stationId);
    if (!row) continue;
    row[countStatus(item.status)] += 1;
  }
  for (const item of db.items) {
    if (rejectedItem(item) || !activeClaim(item, now)) continue;
    if (!workingStatus(item.status)) continue;
    const claim = item.claim;
    if (!claim) continue;
    let stationId = item.stationId ?? null;
    if (stationId == null) {
      if (itemStartLineId(item) !== lineId) continue;
      const first = stations[0];
      if (!first) continue;
      stationId = first.id;
    }
    const list = working.get(stationId);
    if (!list) continue;
    list.push({
      itemId: item.id,
      itemNumber: item.number ?? 1,
      by: claim.by,
      agent: claim.agent ?? null,
      role: claim.role,
      expiresAt: claim.expiresAt,
    });
  }
  for (const list of working.values()) {
    list.sort((a, b) => a.itemNumber - b.itemNumber);
  }
  return {
    inbox: { waiting },
    stations: stations.map((station) => ({
      stationId: station.id,
      counts: counts.get(station.id) ?? emptyCounts(),
      working: working.get(station.id) ?? [],
    })),
    sendBacks: summarySendBacks(stations, days),
  };
}

function summarySendBacks(stations: Station[], days: number) {
  const since = windowStart(days);
  const index = new Map(
    stations.map((station, position) => [station.id, position]),
  );
  const counts = new Map<string, { from: string; to: string; count: number }>();
  for (const row of db.sendBacks) {
    if (!index.has(row.fromStationId) || !index.has(row.toStationId)) continue;
    const at = Date.parse(row.at);
    if (!Number.isFinite(at) || at < since) continue;
    const key = `${row.fromStationId}\0${row.toStationId}`;
    const existing = counts.get(key);
    if (existing) existing.count += 1;
    else {
      counts.set(key, {
        from: row.fromStationId,
        to: row.toStationId,
        count: 1,
      });
    }
  }
  return [...counts.values()]
    .sort((a, b) => {
      const from = (index.get(a.from) ?? 0) - (index.get(b.from) ?? 0);
      if (from !== 0) return from;
      return (index.get(a.to) ?? 0) - (index.get(b.to) ?? 0);
    })
    .map((row) => ({
      fromStationId: row.from,
      toStationId: row.to,
      count: row.count,
    }));
}

function listSendBacks(
  fromStationId: string,
  toStationId: string,
  days: number,
) {
  const since = windowStart(days);
  return db.sendBacks
    .filter((row) => {
      if (
        row.fromStationId !== fromStationId ||
        row.toStationId !== toStationId
      ) {
        return false;
      }
      const at = Date.parse(row.at);
      return Number.isFinite(at) && at >= since;
    })
    .sort((a, b) => {
      if (a.at === b.at) return 0;
      return a.at < b.at ? 1 : -1;
    })
    .map((row) => ({
      itemId: row.itemId,
      title: row.title,
      status: row.status,
      at: row.at,
    }));
}

function messageStation(
  request: Request,
  item: MockItem,
): string | null | "invalid" {
  const params = new URL(request.url).searchParams;
  if (!params.has("stationId")) return item.stationId ?? null;
  const value = params.get("stationId") ?? "";
  if (value === "") return "invalid";
  if (value === "inbox") return null;
  return value;
}

function byOldestMessage(a: MockMessage, b: MockMessage) {
  if (a.createdAt === b.createdAt) return 0;
  return a.createdAt < b.createdAt ? -1 : 1;
}

function parseMessage(body: unknown):
  | {
      ok: true;
      kind: MockMessage["kind"];
      body: string;
      replyTo: string | null;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid JSON body" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (
      key !== "kind" &&
      key !== "body" &&
      key !== "replyTo" &&
      key !== "role"
    ) {
      return { ok: false, message: "invalid request" };
    }
  }
  if (
    record.kind !== "comment" &&
    record.kind !== "question" &&
    record.kind !== "answer"
  ) {
    return { ok: false, message: "invalid request" };
  }
  if ("role" in record && record.role !== "human") {
    return {
      ok: false,
      message: "role must be human for a browser session",
    };
  }
  if (typeof record.body !== "string" || record.body.trim() === "") {
    return { ok: false, message: "body is required" };
  }
  if (codePoints(record.body) > 10000) {
    return { ok: false, message: "body must be at most 10000 characters" };
  }
  if (record.kind === "answer") {
    if (typeof record.replyTo !== "string" || record.replyTo === "") {
      return { ok: false, message: "replyTo must be a question" };
    }
    return {
      ok: true,
      kind: record.kind,
      body: record.body,
      replyTo: record.replyTo,
    };
  }
  if ("replyTo" in record && record.replyTo != null) {
    return { ok: false, message: "replyTo is only allowed for an answer" };
  }
  return { ok: true, kind: record.kind, body: record.body, replyTo: null };
}

function applySendBack(
  item: MockItem,
  itemId: string,
  fromStationId: string,
  targetStationId: string,
  comment: string,
  line: { id: string }[],
  targetIndex: number,
) {
  const version = (db.artifacts[itemId] ?? [])
    .filter((row) => row.stationId === fromStationId)
    .reduce((max, row) => Math.max(max, row.version), 0);
  const later = new Set(
    line.slice(targetIndex + 1).map((station) => station.id),
  );
  const rows = db.artifacts[itemId];
  if (rows) {
    db.artifacts = {
      ...db.artifacts,
      [itemId]: rows.map((row) =>
        row.status === "current" && later.has(row.stationId)
          ? { ...row, status: "outdated" }
          : row,
      ),
    };
  }
  const now = new Date().toISOString();
  const updated: MockItem = {
    ...item,
    stationId: targetStationId,
    status: "changes_requested",
    statusChangedAt: now,
  };
  db.items = db.items.map((row) => (row.id === itemId ? updated : row));
  recordDecision(itemId, {
    decision: "send_back",
    stationId: fromStationId,
    targetStationId,
    artifactVersion: version,
    comment: comment || null,
    at: now,
  });
  const note: MockMessage = {
    id: crypto.randomUUID(),
    stationId: targetStationId,
    kind: "comment",
    role: "human",
    author: db.user.displayName,
    body: `Sent back from station ${fromStationId} after v${version}.\n\n${comment}`,
    replyTo: null,
    resolved: false,
    createdAt: now,
  };
  db.messages = {
    ...db.messages,
    [itemId]: [...(db.messages[itemId] ?? []), note],
  };
  db.sendBacks = [
    {
      itemId,
      title: item.title,
      status: "changes_requested",
      fromStationId,
      toStationId: targetStationId,
      at: now,
    },
    ...db.sendBacks,
  ];
  return HttpResponse.json({ ...updated, createdBy: db.user.displayName });
}

function parseReview(body: unknown):
  | {
      ok: true;
      decision: "approve" | "request_changes" | "send_back";
      comment: string | null;
      targetStationId: string | null;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid JSON body" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (key !== "decision" && key !== "comment" && key !== "targetStationId") {
      return { ok: false, message: "invalid request" };
    }
  }
  const decision = record.decision;
  if (
    decision !== "approve" &&
    decision !== "request_changes" &&
    decision !== "send_back"
  ) {
    return {
      ok: false,
      message: "decision must be approve, request_changes or send_back",
    };
  }
  let comment: string | null = null;
  if ("comment" in record && record.comment != null) {
    if (typeof record.comment !== "string") {
      return { ok: false, message: "invalid request" };
    }
    const trimmed = record.comment.trim();
    if (trimmed !== "") {
      if (codePoints(trimmed) > 2000) {
        return {
          ok: false,
          message: "comment must be at most 2000 characters",
        };
      }
      comment = trimmed;
    }
  }
  if (decision === "send_back") {
    if (comment == null) return { ok: false, message: "comment is required" };
    if (
      typeof record.targetStationId !== "string" ||
      record.targetStationId === ""
    ) {
      return {
        ok: false,
        message: "targetStationId is required for send_back",
      };
    }
    return {
      ok: true,
      decision,
      comment,
      targetStationId: record.targetStationId,
    };
  }
  if ("targetStationId" in record && record.targetStationId != null) {
    return {
      ok: false,
      message: "targetStationId is only allowed with send_back",
    };
  }
  if (decision === "request_changes" && comment == null) {
    return { ok: false, message: "comment is required" };
  }
  return { ok: true, decision, comment, targetStationId: null };
}

function byNewestArtifact(a: MockArtifact, b: MockArtifact) {
  if (a.createdAt === b.createdAt) return b.version - a.version;
  return a.createdAt < b.createdAt ? 1 : -1;
}

function toArtifactSummary(row: MockArtifact) {
  return {
    version: row.version,
    stationId: row.stationId,
    type: row.type,
    status: row.status,
    note: row.note,
    createdBy: row.createdBy,
    createdAt: row.createdAt,
    agent: row.agent ?? null,
    artifactId: row.artifactId ?? null,
    artifactVersion: row.artifactVersion ?? null,
    mediaType: row.mediaType ?? null,
  };
}

function findStoredDocument(artifactId: string, version: number) {
  for (const rows of Object.values(db.artifacts)) {
    const found = rows.find(
      (row) => row.artifactId === artifactId && row.artifactVersion === version,
    );
    if (found) return found;
  }
  const stored = db.documents.find(
    (row) => row.id === artifactId && row.version === version,
  );
  if (!stored) return undefined;
  return {
    version: stored.version,
    stationId: "",
    type: "text",
    status: "current",
    content: stored.content,
    note: null,
    createdBy: stored.createdBy,
    createdAt: stored.createdAt,
    artifactId: stored.id,
    artifactVersion: stored.version,
    mediaType: stored.mediaType,
    documentHtml: stored.mediaType === "text/html" ? stored.content : undefined,
  } satisfies MockArtifact;
}

function toArtifact(row: MockArtifact) {
  return {
    ...toArtifactSummary(row),
    content: row.content,
    inspections: row.inspections ?? [],
  };
}

function versionNumber(raw: string): number | null {
  if (!/^[1-9]\d*$/.test(raw)) return null;
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value > 4294967295) return null;
  return value;
}

function parseNote(
  record: Record<string, unknown>,
): { ok: true; note: string | null } | { ok: false; message: string } {
  if (record.note == null) return { ok: true, note: null };
  if (typeof record.note !== "string") {
    return { ok: false, message: "invalid request" };
  }
  const trimmed = record.note.trim();
  if (trimmed === "") return { ok: true, note: null };
  if ([...trimmed].length > 2000) {
    return {
      ok: false,
      message: "note must be at most 2000 characters",
    };
  }
  return { ok: true, note: trimmed };
}

function parseArtifact(body: unknown):
  | {
      ok: true;
      content: string;
      note: string | null;
      document: MockStoredDocument | null;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid JSON body" };
  }
  const record = body as Record<string, unknown>;
  const hasContent = record.content != null;
  const hasReference =
    record.artifactId != null || record.artifactVersion != null;
  if (hasContent === hasReference) {
    return {
      ok: false,
      message: "submit either content or artifactId with artifactVersion",
    };
  }
  const parsedNote = parseNote(record);
  if (!parsedNote.ok) return parsedNote;
  if (record.type != null && record.type !== "text") {
    return { ok: false, message: "type must be text" };
  }
  if (hasReference) {
    if (
      typeof record.artifactId !== "string" ||
      record.artifactId === "" ||
      typeof record.artifactVersion !== "number" ||
      !Number.isInteger(record.artifactVersion) ||
      record.artifactVersion < 1
    ) {
      return {
        ok: false,
        message: "artifactId and artifactVersion are required",
      };
    }
    const document = db.documents.find(
      (row) =>
        row.id === record.artifactId && row.version === record.artifactVersion,
    );
    if (!document) {
      return { ok: false, message: "invalid request" };
    }
    return {
      ok: true,
      content: document.content,
      note: parsedNote.note,
      document,
    };
  }
  if (record.content == null || record.content === "") {
    return { ok: false, message: "content is required" };
  }
  if (typeof record.content !== "string") {
    return { ok: false, message: "invalid request" };
  }
  if (record.content.trim() === "") {
    return { ok: false, message: "content is required" };
  }
  if ([...record.content].length > 100000) {
    return {
      ok: false,
      message: "content must be at most 100000 characters",
    };
  }
  return {
    ok: true,
    content: record.content,
    note: parsedNote.note,
    document: null,
  };
}

function storeArtifact(
  itemId: string,
  stationId: string,
  content: string,
  note: string | null,
  document: MockStoredDocument | null = null,
): MockArtifact {
  const existing = db.artifacts[itemId] ?? [];
  const latest = existing.reduce(
    (max, row) =>
      row.stationId === stationId ? Math.max(max, row.version) : max,
    0,
  );
  const created: MockArtifact = {
    version: latest + 1,
    stationId,
    type: "text",
    status: "current",
    content,
    note,
    createdBy: db.user.displayName,
    createdAt: new Date().toISOString(),
    inspections: [],
    artifactId: document?.id ?? null,
    artifactVersion: document?.version ?? null,
    mediaType: document?.mediaType ?? null,
    documentHtml:
      document?.mediaType === "text/html" ? document.content : undefined,
  };
  db.artifacts = {
    ...db.artifacts,
    [itemId]: [
      ...existing.map((row) =>
        row.stationId === stationId && row.status === "current"
          ? { ...row, status: "superseded" }
          : row,
      ),
      created,
    ],
  };
  return created;
}

function validSource(value: string): boolean {
  try {
    const url = new URL(value);
    return (
      (url.protocol === "http:" || url.protocol === "https:") && url.host !== ""
    );
  } catch {
    return false;
  }
}

function recordRevision(
  stationId: string,
  previous: StationConfig,
  saved: StationConfig,
) {
  const history = db.history;
  const rows = history[stationId] ?? [];
  rows.push({
    savedBy: db.user.displayName,
    savedAt: saved.updatedAt ?? new Date().toISOString(),
    changed: changedSections(previous, saved),
    config: saved,
  });
  history[stationId] = rows;
  db.history = history;
}

function changedSections(
  previous: StationConfig,
  next: StationConfig,
): string[] {
  const changed: string[] = [];
  if (previous.guidelines !== next.guidelines) changed.push("guidelines");
  if (previous.builder.instructions !== next.builder.instructions) {
    changed.push("builder");
  }
  if (
    previous.inspector.enabled !== next.inspector.enabled ||
    previous.inspector.instructions !== next.inspector.instructions ||
    previous.inspector.blocksApproval !== next.inspector.blocksApproval
  ) {
    changed.push("inspector");
  }
  if (previous.sendBack !== next.sendBack) changed.push("sendBack");
  return changed;
}

function defaultConfig(): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled: false, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: 0,
    updatedAt: null,
  };
}

function codePoints(value: string): number {
  return Array.from(value).length;
}

function parsedReason(
  body: unknown,
): { ok: true; reason: string } | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  if (Object.keys(record).some((key) => key !== "reason")) {
    return { ok: false, message: "invalid request" };
  }
  if (typeof record.reason !== "string") {
    return { ok: false, message: "reason is required" };
  }
  const reason = record.reason.trim();
  if (reason === "") return { ok: false, message: "reason is required" };
  if (codePoints(reason) > 2000) {
    return { ok: false, message: "reason must be at most 2000 characters" };
  }
  return { ok: true, reason };
}

const propertyKeyPattern = /^[a-z][a-zA-Z0-9]{0,39}$/;

function nextItemNumber(): number {
  let max = 0;
  for (const item of db.items) {
    if (item.number != null && item.number > max) max = item.number;
  }
  return max + 1;
}

function rejectedItemNumber(key: string): boolean {
  return key.length > 0 && key.length <= 19 && /^0\d*$/.test(key);
}

function itemNumberKey(key: string): number | null {
  if (!/^[1-9]\d*$/.test(key) || key.length > 19) return null;
  const number = Number(key);
  if (!Number.isSafeInteger(number)) return null;
  return number;
}

function itemByRouteKey(key: string): MockItem | undefined {
  const number = itemNumberKey(key);
  if (number != null) return db.items.find((row) => row.number === number);
  return db.items.find((row) => row.id === key);
}

function propertiesPatch(
  body: unknown,
):
  | { ok: true; patch: Record<string, unknown> }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid JSON body" };
  }
  const record = body as Record<string, unknown>;
  if (Object.keys(record).some((key) => key !== "properties")) {
    return { ok: false, message: "invalid request" };
  }
  const properties = record.properties;
  if (
    !properties ||
    typeof properties !== "object" ||
    Array.isArray(properties)
  ) {
    return { ok: false, message: "properties is required" };
  }
  return { ok: true, patch: properties as Record<string, unknown> };
}

function urlValue(value: unknown): string | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record);
  if (
    keys.length !== 1 ||
    keys[0] !== "url" ||
    typeof record.url !== "string"
  ) {
    return null;
  }
  return record.url;
}

function propertyValueError(value: unknown): string | null {
  if (typeof value === "string") {
    const size = codePoints(value);
    if (size < 1 || size > 500) return "must be 1 to 500 characters";
    return null;
  }
  if (typeof value === "number") {
    return Number.isFinite(value) ? null : "must be a finite number";
  }
  if (typeof value === "boolean") return null;
  const url = urlValue(value);
  if (url == null) return "must be a string, number, boolean or {url}";
  if (!validSource(url) || codePoints(url) > 2000) {
    return "must be an absolute http or https URL of at most 2000 characters";
  }
  return null;
}

function mergeProperties(
  current: Record<string, unknown>,
  patch: Record<string, unknown>,
):
  | { ok: true; properties: Record<string, unknown> }
  | { ok: false; message: string } {
  const keys = Object.keys(patch).sort();
  for (const key of keys) {
    if (!propertyKeyPattern.test(key)) {
      return { ok: false, message: `property ${key}: invalid key` };
    }
    if (patch[key] === null) continue;
    const reason = propertyValueError(patch[key]);
    if (reason) return { ok: false, message: `property ${key}: ${reason}` };
  }
  const next = { ...current };
  for (const key of keys) {
    if (patch[key] === null) delete next[key];
    else next[key] = patch[key];
  }
  if (Object.keys(next).length > 30) {
    return { ok: false, message: "at most 30 properties per item" };
  }
  return { ok: true, properties: next };
}

function textRevision(item: MockItem): number {
  return item.revision != null && item.revision >= 1 ? item.revision : 1;
}

function editedText(
  item: MockItem,
  record: Record<string, unknown>,
):
  | {
      ok: true;
      changed: boolean;
      title: string;
      description: string | null;
      source: string | null;
    }
  | { ok: false; message: string } {
  let title = item.title;
  if ("title" in record) {
    if (typeof record.title !== "string" || record.title.trim() === "") {
      return { ok: false, message: "title is required" };
    }
    title = record.title.trim();
    if (codePoints(title) > 200) {
      return { ok: false, message: "title must be at most 200 characters" };
    }
  }
  let description = item.description ?? null;
  if ("description" in record) {
    if (record.description == null || record.description === "") {
      description = null;
    } else if (typeof record.description !== "string") {
      return { ok: false, message: "invalid request" };
    } else if (codePoints(record.description) > 50000) {
      return {
        ok: false,
        message: "description must be at most 50000 characters",
      };
    } else {
      description = record.description;
    }
  }
  let source = item.source ?? null;
  if ("source" in record) {
    if (record.source == null || record.source === "") {
      source = null;
    } else if (
      typeof record.source !== "string" ||
      !validSource(record.source.trim())
    ) {
      return {
        ok: false,
        message: "source must be an absolute http or https URL",
      };
    } else {
      source = record.source.trim();
    }
  }
  const changed =
    title !== item.title ||
    description !== (item.description ?? null) ||
    source !== (item.source ?? null);
  return { ok: true, changed, title, description, source };
}

function forgetItem(itemId: string) {
  db.items = db.items.filter((row) => row.id !== itemId);
  const artifacts = { ...db.artifacts };
  delete artifacts[itemId];
  db.artifacts = artifacts;
  const revisions = { ...db.itemRevisions };
  delete revisions[itemId];
  db.itemRevisions = revisions;
  const messages = { ...db.messages };
  delete messages[itemId];
  db.messages = messages;
  const prior = { ...db.priorStatus };
  delete prior[itemId];
  db.priorStatus = prior;
  db.sendBacks = db.sendBacks.filter((row) => row.itemId !== itemId);
  forgetLinks(itemId);
}

function parseConfig(
  body: unknown,
): { ok: true; config: StationConfig } | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (
      key !== "guidelines" &&
      key !== "builder" &&
      key !== "inspector" &&
      key !== "sendBack" &&
      key !== "revision" &&
      key !== "updatedAt"
    ) {
      return { ok: false, message: "invalid request" };
    }
  }
  if (typeof record.guidelines !== "string") {
    return { ok: false, message: "invalid request" };
  }
  const builder = objectField(record.builder, ["instructions"]);
  const inspector = objectField(record.inspector, [
    "enabled",
    "instructions",
    "blocksApproval",
  ]);
  if (!builder || typeof builder.instructions !== "string") {
    return { ok: false, message: "invalid request" };
  }
  if (
    !inspector ||
    typeof inspector.enabled !== "boolean" ||
    typeof inspector.instructions !== "string" ||
    typeof inspector.blocksApproval !== "boolean"
  ) {
    return { ok: false, message: "invalid request" };
  }
  if (
    record.sendBack !== "any_earlier" &&
    record.sendBack !== "previous_only" &&
    record.sendBack !== "none"
  ) {
    return { ok: false, message: "invalid request" };
  }
  if (
    typeof record.revision !== "number" ||
    !Number.isInteger(record.revision) ||
    record.revision < 0
  ) {
    return { ok: false, message: "invalid request" };
  }
  if (codePoints(record.guidelines) > 20000) {
    return { ok: false, message: "guidelines is too long" };
  }
  if (
    codePoints(builder.instructions) > 10000 ||
    codePoints(inspector.instructions) > 10000
  ) {
    return { ok: false, message: "instructions are too long" };
  }
  return {
    ok: true,
    config: {
      guidelines: record.guidelines,
      builder: { instructions: builder.instructions },
      inspector: {
        enabled: inspector.enabled,
        instructions: inspector.instructions,
        blocksApproval: inspector.blocksApproval,
      },
      sendBack: record.sendBack,
      revision: record.revision,
      updatedAt: null,
    },
  };
}

function objectField(
  value: unknown,
  keys: string[],
): Record<string, unknown> | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const record = value as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (!keys.includes(key)) return null;
  }
  return record;
}

const firstLineId = "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46";
const firstLineCreatedAt = "2026-12-11T21:00:00.000Z";

function listedLines(): Line[] {
  if (db.lines.length > 0) return db.lines;
  return [
    {
      id: firstLineId,
      name: "Main line",
      createdAt: firstLineCreatedAt,
    },
  ];
}

function persistListedLines(): Line[] {
  const lines = listedLines();
  if (db.lines.length === 0) db.lines = lines;
  return db.lines;
}

function lineNameTaken(lines: Line[], name: string, exceptId?: string) {
  const key = name.toLowerCase();
  return lines.some(
    (line) => line.id !== exceptId && line.name.toLowerCase() === key,
  );
}

async function readLineBody(
  request: Request,
  creating: boolean,
): Promise<{ ok: true; name?: string; copyFrom?: string } | { ok: false }> {
  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return { ok: false };
  }
  const record = objectField(body, creating ? ["name", "copyFrom"] : ["name"]);
  if (!record) return { ok: false };
  let copyFrom: string | undefined;
  if (creating && record.copyFrom !== undefined && record.copyFrom !== null) {
    if (typeof record.copyFrom !== "string" || record.copyFrom === "") {
      return { ok: false };
    }
    copyFrom = record.copyFrom;
  }
  if (record.name === undefined) {
    return creating ? { ok: false } : { ok: true };
  }
  if (typeof record.name !== "string") return { ok: false };
  const name = record.name.trim();
  if (name.length === 0 || codePoints(name) > maxLineName) {
    return { ok: false };
  }
  return { ok: true, name, copyFrom };
}

function copyStationsFrom(sourceId: string, destId: string, createdAt: string) {
  const source = [...db.stations]
    .map(withStationDefaults)
    .filter((station) => station.lineId === sourceId)
    .sort((a, b) => a.position - b.position);
  const configs = { ...db.configs };
  const history = { ...db.history };
  const copied: Station[] = [];
  for (const row of source) {
    const id = crypto.randomUUID();
    copied.push({
      ...row,
      id,
      lineId: destId,
      createdAt,
      worker: row.worker ? { ...row.worker } : row.worker,
      wipLimit: row.wipLimit ?? null,
    });
    const stored = configs[row.id] ?? defaultConfig();
    const saved = {
      ...stored,
      revision: 1,
      updatedAt: createdAt,
    };
    configs[id] = saved;
    history[id] = [
      {
        savedBy: null,
        savedAt: createdAt,
        changed: [],
        config: saved,
      },
    ];
  }
  db.stations = [...db.stations.map(withStationDefaults), ...copied];
  db.configs = configs;
  db.history = history;
}

function withStationDefaults(station: Station): Station {
  const worker = station.worker
    ? {
        id: station.worker.id,
        name:
          db.agents.find((agent) => agent.id === station.worker?.id)?.name ??
          station.worker.name,
      }
    : null;
  return {
    ...station,
    lineId: station.lineId ?? listedLines()[0]?.id,
    wipLimit: station.wipLimit ?? null,
    worker,
  };
}

function listedAgents(): Agent[] {
  return [...db.agents].sort((a, b) => {
    const byName = a.name.localeCompare(b.name, undefined, {
      sensitivity: "accent",
    });
    return byName !== 0 ? byName : a.id.localeCompare(b.id);
  });
}

function agentNameTaken(name: string, exceptId?: string) {
  const needle = name.toLowerCase();
  return db.agents.some(
    (agent) => agent.id !== exceptId && agent.name.toLowerCase() === needle,
  );
}

function configFor(stationId: string): StationConfig {
  const stored = db.configs[stationId] ?? defaultConfig();
  const station = db.stations.find((row) => row.id === stationId);
  if (!station?.worker) {
    return { ...stored, builder: { instructions: "" } };
  }
  const agent = db.agents.find((row) => row.id === station.worker?.id);
  return {
    ...stored,
    builder: { instructions: agent?.instructions ?? "" },
  };
}

function builderText(stationId: string): string {
  return configFor(stationId).builder.instructions;
}

function assignWorker(
  stations: Station[],
  stationId: string,
  workerId: string | null,
): { ok: true; stations: Station[] } | { ok: false; message: string } {
  let worker: Station["worker"] = null;
  if (workerId !== null) {
    const agent = db.agents.find((row) => row.id === workerId);
    if (!agent) return { ok: false, message: "invalid request" };
    worker = { id: agent.id, name: agent.name };
  }
  const previous = builderText(stationId);
  const next = stations.map((station) =>
    station.id === stationId ? { ...station, worker } : station,
  );
  db.stations = next;
  const updated = builderText(stationId);
  if (updated !== previous) recordWorkerConfig(stationId, updated);
  else {
    const stored = db.configs[stationId];
    if (stored) {
      db.configs = {
        ...db.configs,
        [stationId]: { ...stored, builder: { instructions: updated } },
      };
    }
  }
  return { ok: true, stations: next };
}

function recordWorkerConfig(stationId: string, instructions: string) {
  const current = db.configs[stationId] ?? defaultConfig();
  const saved: StationConfig = {
    ...current,
    builder: { instructions },
    revision:
      current.revision === 0 && !db.configs[stationId]
        ? 1
        : current.revision + 1,
    updatedAt: new Date().toISOString(),
  };
  if (current.revision === 0 && !db.configs[stationId]) {
    saved.revision = 1;
  }
  db.configs = { ...db.configs, [stationId]: saved };
  recordRevision(stationId, current, saved);
}

function writeBuilder(
  stationId: string,
  instructions: string,
): { ok: true } | { ok: false; message: string } {
  const stations = [...db.stations];
  const index = stations.findIndex((station) => station.id === stationId);
  const station = stations[index];
  if (!station) return { ok: false, message: "station not found" };
  if (station.worker) {
    const agent = db.agents.find((row) => row.id === station.worker?.id);
    if (agent && agent.instructions !== instructions) {
      const saved: Agent = {
        ...agent,
        instructions,
        revision: agent.revision + 1,
        updatedAt: new Date().toISOString(),
      };
      db.agents = db.agents.map((row) => (row.id === agent.id ? saved : row));
    }
    return { ok: true };
  }
  if (instructions === "") return { ok: true };
  if (db.agents.length >= maxAgents) {
    return { ok: false, message: "invalid request" };
  }
  const name = autoWorkerName(station.name);
  const created: Agent = {
    id: crypto.randomUUID(),
    name,
    instructions,
    revision: 1,
    updatedAt: new Date().toISOString(),
  };
  db.agents = [...db.agents, created];
  stations[index] = {
    ...station,
    worker: { id: created.id, name: created.name },
  };
  db.stations = stations;
  return { ok: true };
}

function autoWorkerName(station: string): string {
  const taken = (name: string) => agentNameTaken(name);
  const base = `${station.trim()} worker`;
  if (!taken(base)) return clipName(base);
  for (let n = 2; ; n++) {
    const candidate = clipName(`${base} ${n}`);
    if (!taken(candidate)) return candidate;
  }
}

function clipName(value: string): string {
  const chars = Array.from(value);
  return chars.length <= maxAgentName
    ? value
    : chars.slice(0, maxAgentName).join("");
}

function propagateSharedBuilder(stationId: string, saved: StationConfig) {
  const workerId = db.stations.find((row) => row.id === stationId)?.worker?.id;
  if (!workerId) return;
  for (const station of db.stations) {
    if (station.id === stationId || station.worker?.id !== workerId) continue;
    const current = db.configs[station.id] ?? defaultConfig();
    if (current.builder.instructions === saved.builder.instructions) continue;
    const next: StationConfig = {
      ...current,
      builder: { instructions: saved.builder.instructions },
      revision: current.revision + 1,
      updatedAt: saved.updatedAt,
    };
    db.configs = { ...db.configs, [station.id]: next };
    recordRevision(station.id, current, next);
  }
}

function refreshWorkerNames(agentId: string, name: string) {
  db.stations = db.stations.map((station) =>
    station.worker?.id === agentId
      ? { ...station, worker: { id: agentId, name } }
      : station,
  );
}

function applyAgentInstructions(agentId: string, instructions: string) {
  for (const station of db.stations) {
    if (station.worker?.id !== agentId) continue;
    recordWorkerConfig(station.id, instructions);
  }
}

function parseCreateAgent(
  body: unknown,
):
  | { ok: true; name: string; instructions: string }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (key !== "name" && key !== "instructions") {
      return { ok: false, message: "invalid request" };
    }
  }
  if (typeof record.name !== "string") {
    return { ok: false, message: "invalid request" };
  }
  const name = record.name.trim();
  if ([...name].length < 1 || [...name].length > maxAgentName) {
    return { ok: false, message: "invalid request" };
  }
  let instructions = "";
  if ("instructions" in record && record.instructions != null) {
    if (typeof record.instructions !== "string") {
      return { ok: false, message: "invalid request" };
    }
    instructions = record.instructions;
  }
  if ([...instructions].length > maxAgentInstructions) {
    return { ok: false, message: "invalid request" };
  }
  return { ok: true, name, instructions };
}

function parseUpdateAgent(body: unknown):
  | {
      ok: true;
      revision: number;
      name?: string;
      instructions?: string;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (key !== "revision" && key !== "name" && key !== "instructions") {
      return { ok: false, message: "invalid request" };
    }
  }
  if (
    typeof record.revision !== "number" ||
    !Number.isInteger(record.revision) ||
    record.revision < 1
  ) {
    return { ok: false, message: "invalid request" };
  }
  const parsed: {
    ok: true;
    revision: number;
    name?: string;
    instructions?: string;
  } = { ok: true, revision: record.revision };
  if ("name" in record) {
    if (typeof record.name !== "string") {
      return { ok: false, message: "invalid request" };
    }
    const name = record.name.trim();
    if ([...name].length < 1 || [...name].length > maxAgentName) {
      return { ok: false, message: "invalid request" };
    }
    parsed.name = name;
  }
  if ("instructions" in record) {
    if (record.instructions === null) parsed.instructions = "";
    else if (typeof record.instructions === "string") {
      if ([...record.instructions].length > maxAgentInstructions) {
        return { ok: false, message: "invalid request" };
      }
      parsed.instructions = record.instructions;
    } else return { ok: false, message: "invalid request" };
  }
  return parsed;
}

function parseWipLimit(
  value: unknown,
): { ok: true; wipLimit: number | null } | { ok: false; message: string } {
  if (value === null) return { ok: true, wipLimit: null };
  if (
    typeof value === "number" &&
    Number.isInteger(value) &&
    value >= 1 &&
    value <= 99
  ) {
    return { ok: true, wipLimit: value };
  }
  return { ok: false, message: "wipLimit must be 1 to 99" };
}

function parseUpdate(body: unknown):
  | {
      ok: true;
      name?: string;
      artifact?: string;
      position?: number;
      wipLimit?: number | null;
      workerId?: string | null;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  const parsed: {
    ok: true;
    name?: string;
    artifact?: string;
    position?: number;
    wipLimit?: number | null;
    workerId?: string | null;
  } = { ok: true };
  for (const key of Object.keys(record)) {
    const value = record[key];
    if ((key === "name" || key === "artifact") && typeof value === "string") {
      parsed[key] = value;
    } else if (key === "position" && Number.isInteger(value)) {
      parsed.position = value as number;
    } else if (key === "wipLimit") {
      const limit = parseWipLimit(value);
      if (!limit.ok) return limit;
      parsed.wipLimit = limit.wipLimit;
    } else if (key === "workerId") {
      if (value !== null && typeof value !== "string") {
        return { ok: false, message: "invalid request" };
      }
      parsed.workerId = value;
    } else return { ok: false, message: "invalid request" };
  }
  return parsed;
}

function parseCreate(body: unknown):
  | {
      ok: true;
      name: string;
      artifact: string;
      position?: number;
      wipLimit?: number | null;
      lineId?: string | null;
    }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (
      key !== "name" &&
      key !== "artifact" &&
      key !== "position" &&
      key !== "wipLimit" &&
      key !== "lineId"
    ) {
      return { ok: false, message: "invalid request" };
    }
  }
  if (
    "lineId" in record &&
    record.lineId !== null &&
    typeof record.lineId !== "string"
  ) {
    return { ok: false, message: "invalid request" };
  }
  if (typeof record.name !== "string" || typeof record.artifact !== "string") {
    return { ok: false, message: "invalid request" };
  }
  if ("position" in record && !Number.isInteger(record.position)) {
    return { ok: false, message: "invalid request" };
  }
  let wipLimit: number | null | undefined;
  if ("wipLimit" in record) {
    const limit = parseWipLimit(record.wipLimit);
    if (!limit.ok) return limit;
    wipLimit = limit.wipLimit;
  }
  return {
    ok: true,
    name: record.name,
    artifact: record.artifact,
    position: "position" in record ? (record.position as number) : undefined,
    ...("wipLimit" in record ? { wipLimit } : {}),
    ...("lineId" in record ? { lineId: record.lineId as string | null } : {}),
  };
}
