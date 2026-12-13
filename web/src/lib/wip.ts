import type { LineCounts } from "@/lib/api/types";

export type WipState = "none" | "below" | "at" | "over";

// A missing status counts as work in progress. Only "done" is finished.
export function wipCount(items: readonly { status?: string | null }[]): number {
  return items.filter((item) => item.status !== "done").length;
}

export function wipFromLineCounts(counts: LineCounts): number {
  return (
    counts.in_progress +
    counts.changes_requested +
    counts.inspecting +
    counts.awaiting_review
  );
}

export function wipState(
  count: number,
  limit: number | null | undefined,
): WipState {
  if (limit == null) return "none";
  if (count > limit) return "over";
  if (count === limit) return "at";
  return "below";
}
