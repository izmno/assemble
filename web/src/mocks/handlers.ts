import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import { sanitizeRedirect } from "@/lib/redirect";
import { db } from "./db";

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
];
