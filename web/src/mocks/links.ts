import { HttpResponse, http } from "msw/http";
import { CSRF_HEADER, CSRF_VALUE } from "@/lib/api/csrf";
import type { ItemFlag, ItemLinkType } from "@/lib/api/types";
import { db, type MockItem } from "./db";

const types: ItemLinkType[] = ["depends_on", "derived_from"];
type Body = { type?: unknown; targetId?: unknown } | null;

function error(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

function denied(request: Request) {
  if (!db.authenticated) return error(401, "unauthenticated", "Sign in");
  if (request.headers.get(CSRF_HEADER) === CSRF_VALUE) return null;
  return error(403, "forbidden", "X-Requested-With: assemble is required");
}

// ends lists the targets of the item's links of the type, or with back the
// items whose links of the type point at it.
function ends(itemId: string, type: ItemLinkType, back = false) {
  return db.links
    .filter((row) => row.type === type)
    .filter((row) => (back ? row.targetId : row.itemId) === itemId)
    .map((row) => (back ? row.itemId : row.targetId));
}

function liveProject(item: MockItem): MockItem["project"] {
  const current = item.project ?? null;
  if (!current) return null;
  const stored = db.projects.find((row) => row.id === current.id);
  return stored ? { id: stored.id, name: stored.name } : current;
}

// withLinks adds links, oldest first (GET of one item only), and flags to
// an item response.
export function withLinks(item: MockItem, detail: boolean) {
  const links = {
    dependsOn: ends(item.id, "depends_on"),
    dependedOnBy: ends(item.id, "depends_on", true),
    derivedFrom: ends(item.id, "derived_from"),
    derivedInto: ends(item.id, "derived_from", true),
  };
  return {
    ...item,
    links: detail ? links : null,
    flags: item.flags ?? [],
    project: liveProject(item),
  };
}

export function forgetLinks(itemId: string) {
  db.links = db.links.filter(
    (row) => row.itemId !== itemId && row.targetId !== itemId,
  );
}

function reaches(
  from: string,
  to: string,
  type: ItemLinkType,
  seen = new Set<string>(),
): boolean {
  if (from === to) return true;
  if (seen.has(from)) return false;
  seen.add(from);
  return ends(from, type).some((next) => reaches(next, to, type, seen));
}

// raiseUpstreamChanged flags every item that depends on, or was derived
// from, the item that got a new version.
export function raiseUpstreamChanged(sourceId: string, version: number) {
  const source = db.items.find((row) => row.id === sourceId);
  const affected = db.links
    .filter((row) => row.targetId === sourceId)
    .map((row) => row.itemId);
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
    const body = (await request.json().catch(() => null)) as Body;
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
    const current = ends(itemId, type);
    if (current.includes(targetId) || (type === "derived_from" && current[0])) {
      return error(409, "link_exists", "the link or a parent exists");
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
      if (!db.links.some(match)) return error(404, "not_found", "no link");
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
