import createClient, { type Middleware } from "openapi-fetch";
import { CSRF_HEADER, CSRF_VALUE } from "./csrf";
import type { paths } from "./schema";

const csrf: Middleware = {
  onRequest({ request }) {
    request.headers.set(CSRF_HEADER, CSRF_VALUE);
    return request;
  },
};

function apiOrigin(): string {
  if (typeof window !== "undefined" && window.location.origin) {
    return window.location.origin;
  }
  return "http://localhost";
}

export const api = createClient<paths>({
  baseUrl: apiOrigin(),
  credentials: "include",
  // Resolve fetch per call so test interceptors installed after import still apply.
  fetch: (request: Request) => globalThis.fetch(request),
});

api.use(csrf);

export const csrfHeader = {
  [CSRF_HEADER]: CSRF_VALUE,
} as const;
