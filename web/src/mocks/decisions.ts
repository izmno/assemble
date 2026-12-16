import { HttpResponse, http } from "msw/http";
import type { ItemDecision } from "@/lib/api/types";
import { db } from "./db";

const pageSize = 100;

function error(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

// recordDecision stores a review decision made through the mock review route.
export function recordDecision(
  itemId: string,
  decision: Omit<ItemDecision, "decidedBy">,
) {
  db.decisions = [
    { ...decision, itemId, decidedBy: db.user.displayName },
    ...db.decisions,
  ];
}

export const decisionHandlers = [
  http.get("/api/items/:itemId/decisions", ({ params, request }) => {
    if (!db.authenticated) {
      return error(401, "unauthenticated", "Sign in required");
    }
    const itemId = String(params.itemId);
    if (!db.items.some((row) => row.id === itemId)) {
      return error(404, "not_found", "item not found");
    }
    const raw = new URL(request.url).searchParams.get("cursor") ?? "0";
    const start = /^\d+$/.test(raw) ? Number(raw) : Number.NaN;
    if (!Number.isSafeInteger(start)) {
      return error(400, "invalid_request", "invalid cursor");
    }
    const rows = db.decisions
      .filter((row) => row.itemId === itemId)
      .sort((a, b) => {
        if (a.at === b.at) return 0;
        return a.at < b.at ? 1 : -1;
      });
    const end = start + pageSize;
    return HttpResponse.json({
      decisions: rows.slice(start, end).map(({ itemId: _, ...row }) => row),
      nextCursor: end < rows.length ? String(end) : null,
    });
  }),
];
