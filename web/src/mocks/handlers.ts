import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { Station, StationConfig } from "@/lib/api/types";
import { sanitizeRedirect } from "@/lib/redirect";
import { db } from "./db";

const maxStations = 20;

function error(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function hasCsrf(request: Request): boolean {
  return request.headers.get(CSRF_HEADER) === CSRF_VALUE;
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

  http.get("/api/stations", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stations = [...db.stations].sort((a, b) => a.position - b.position);
    return HttpResponse.json({ stations });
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
    const stations = [...db.stations].sort((a, b) => a.position - b.position);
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
      createdAt: new Date().toISOString(),
    };
    const next = stations.map((station) =>
      station.position >= position
        ? { ...station, position: station.position + 1 }
        : station,
    );
    next.push(created);
    next.sort((a, b) => a.position - b.position);
    db.stations = next;
    return HttpResponse.json(created, { status: 201 });
  }),

  http.get("/api/stations/:stationId/config", ({ params }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const stationId = String(params.stationId);
    if (!db.stations.some((station) => station.id === stationId)) {
      return error(404, "not_found", "station not found");
    }
    return HttpResponse.json(db.configs[stationId] ?? defaultConfig());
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
    const current = db.configs[stationId] ?? defaultConfig();
    if (parsed.config.revision !== current.revision) {
      return error(409, "revision_conflict", "the configuration was changed");
    }
    const saved: StationConfig = {
      ...parsed.config,
      revision: current.revision + 1,
      updatedAt: new Date().toISOString(),
    };
    db.configs = { ...db.configs, [stationId]: saved };
    return HttpResponse.json(saved);
  }),
];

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

function parseCreate(
  body: unknown,
):
  | { ok: true; name: string; artifact: string; position?: number }
  | { ok: false; message: string } {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return { ok: false, message: "invalid request" };
  }
  const record = body as Record<string, unknown>;
  for (const key of Object.keys(record)) {
    if (key !== "name" && key !== "artifact" && key !== "position") {
      return { ok: false, message: "invalid request" };
    }
  }
  if (typeof record.name !== "string" || typeof record.artifact !== "string") {
    return { ok: false, message: "invalid request" };
  }
  if ("position" in record && !Number.isInteger(record.position)) {
    return { ok: false, message: "invalid request" };
  }
  return {
    ok: true,
    name: record.name,
    artifact: record.artifact,
    position: "position" in record ? (record.position as number) : undefined,
  };
}
