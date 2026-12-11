import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import { sanitizeRedirect } from "@/lib/redirect";
import { db, type MockItem } from "./db";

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

  http.get("/api/items", () => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    return HttpResponse.json({
      items: db.items.map((item) => ({
        ...item,
        createdBy: db.user.displayName,
      })),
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
      if (key !== "title" && key !== "description" && key !== "source") {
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
      if ([...record.description].length > 5000) {
        return error(
          400,
          "invalid_request",
          "description must be at most 5000 characters",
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
    const item: MockItem = {
      id: crypto.randomUUID(),
      title,
      description,
      source,
      createdAt: new Date().toISOString(),
    };
    db.items = [item, ...db.items].slice(0, 200);
    return HttpResponse.json(
      { ...item, createdBy: db.user.displayName },
      { status: 201 },
    );
  }),
];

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
