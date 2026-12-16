import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { ItemFlag, ItemLinkType } from "@/lib/api/types";
import { db, type MockItem } from "./db";

const types: ItemLinkType[] = ["depends_on", "derived_from"];

function error(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function denied(request: Request) {
  if (!db.authenticated) return error(401, "unauthenticated", "Sign in");
  if (request.headers.get(CSRF_HEADER) === CSRF_VALUE) return null;
  return error(403, "forbidden", "X-Requested-With: assemble is required");
}

function targets(itemId: string, type: ItemLinkType) {
  return db.links
    .filter((row) => row.itemId === itemId && row.type === type)
    .map((row) => row.targetId);
}

function sources(itemId: string, type: ItemLinkType) {
  return db.links
    .filter((row) => row.targetId === itemId && row.type === type)
    .map((row) => row.itemId);
}

// withLinks adds links, oldest first (GET of one item only), and flags to
// an item response.
export function withLinks(item: MockItem, detail: boolean) {
  const links = {
    dependsOn: targets(item.id, "depends_on"),
    dependedOnBy: sources(item.id, "depends_on"),
    derivedFrom: targets(item.id, "derived_from"),
    derivedInto: sources(item.id, "derived_from"),
  };
  return { ...item, links: detail ? links : null, flags: item.flags ?? [] };
}

export function forgetLinks(itemId: string) {
  db.links = db.links.filter(
    (row) => row.itemId !== itemId && row.targetId !== itemId,
  );
}

function reaches(from: string, to: string, type: ItemLinkType) {
  const seen = new Set<string>();
  const queue = [from];
  while (queue.length > 0) {
    const next = queue.shift() as string;
    if (next === to) return true;
    if (seen.has(next)) continue;
    seen.add(next);
    queue.push(...targets(next, type));
  }
  return false;
}

// raiseUpstreamChanged flags every item that depends on, or was derived
// from, the item that got a new version.
export function raiseUpstreamChanged(sourceId: string, version: number) {
  const source = db.items.find((row) => row.id === sourceId);
  const affected = [
    ...sources(sourceId, "depends_on"),
    ...sources(sourceId, "derived_from"),
  ];
  const flag: ItemFlag = {
    id: crypto.randomUUID(),
    kind: "upstream_changed",
    message: `"${source?.title}" has a new version (v${version})`,
    sourceItemId: sourceId,
    reason: "new_version",
    at: new Date().toISOString(),
  };
  db.items = db.items.map((row) =>
    affected.includes(row.id)
      ? { ...row, flags: [...(row.flags ?? []), { ...flag }] }
      : row,
  );
}

export const linkHandlers = [
  http.post("/api/items/:itemId/links", async ({ params, request }) => {
    const refused = denied(request);
    if (refused) return refused;
    const body = (await request.json().catch(() => null)) as {
      type?: unknown;
      targetId?: unknown;
    } | null;
    const type = types.find((name) => name === body?.type);
    const targetId = body?.targetId;
    if (!type || typeof targetId !== "string" || targetId === "") {
      return error(400, "invalid_request", "type and targetId are required");
    }
    const itemId = String(params.itemId);
    if (itemId === targetId) {
      return error(400, "invalid_request", "an item cannot link to itself");
    }
    const known = (id: string) => db.items.some((row) => row.id === id);
    if (!known(itemId) || !known(targetId)) {
      return error(404, "not_found", "item not found");
    }
    const current = targets(itemId, type);
    if (
      current.includes(targetId) ||
      (type === "derived_from" && current.length > 0)
    ) {
      return error(
        409,
        "link_exists",
        "the link exists or the item has a parent",
      );
    }
    if (reaches(targetId, itemId, type)) {
      return error(409, "link_cycle", "the link would create a cycle");
    }
    const createdAt = new Date().toISOString();
    db.links = [...db.links, { itemId, type, targetId, createdAt }];
    return HttpResponse.json({ type, targetId, createdAt }, { status: 201 });
  }),

  http.delete(
    "/api/items/:itemId/links/:type/:targetId",
    ({ params, request }) => {
      const refused = denied(request);
      if (refused) return refused;
      const type = types.find((name) => name === params.type);
      if (!type) return error(400, "invalid_request", "unknown link type");
      const itemId = String(params.itemId);
      const targetId = String(params.targetId);
      const match = (row: (typeof db.links)[number]) =>
        row.itemId === itemId && row.type === type && row.targetId === targetId;
      if (!db.links.some(match)) {
        return error(404, "not_found", "link not found");
      }
      db.links = db.links.filter((row) => !match(row));
      return new HttpResponse(null, { status: 204 });
    },
  ),

  http.delete("/api/items/:itemId/flags/:flagId", ({ params, request }) => {
    const refused = denied(request);
    if (refused) return refused;
    const itemId = String(params.itemId);
    const item = db.items.find((row) => row.id === itemId);
    const flag = item?.flags?.find((row) => row.id === params.flagId);
    if (!item || !flag) return error(404, "not_found", "flag not found");
    db.items = db.items.map((row) =>
      row.id === itemId
        ? { ...row, flags: (row.flags ?? []).filter((f) => f.id !== flag.id) }
        : row,
    );
    return new HttpResponse(null, { status: 204 });
  }),
];
