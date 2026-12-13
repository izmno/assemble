import type { WipState } from "@/lib/wip";

export function WipMarker({
  count,
  limit,
  state,
}: {
  count: number;
  limit: number | null | undefined;
  state: WipState;
}) {
  if ((state !== "at" && state !== "over") || typeof limit !== "number") {
    return null;
  }
  const label = `${count} of ${limit} items, ${state === "at" ? "at" : "over"} the WIP limit`;
  return (
    <span
      role="img"
      // biome-ignore lint/a11y/noNoninteractiveTabindex: the status image is meant to be focused
      tabIndex={0}
      title={label}
      aria-label={label}
      className={`shrink-0 rounded-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring ${state === "over" ? "text-destructive" : "text-amber-600"}`}
    >
      (!)
    </span>
  );
}
