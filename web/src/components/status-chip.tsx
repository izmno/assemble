import type { Item } from "@/lib/api/types";

const chipClass =
  "inline-flex w-fit items-center rounded-full px-2 py-0.5 text-xs font-medium";
const neutral = "bg-muted text-muted-foreground";
const attention = "bg-destructive/10 text-destructive";

const chips = {
  in_progress: ["In progress", neutral],
  inspecting: ["Inspecting", neutral],
  awaiting_review: ["Awaiting review", "bg-accent text-accent-foreground"],
  changes_requested: ["Changes requested", attention],
  done: ["Done", "bg-primary/10 text-primary"],
  rejected: ["Rejected", attention],
} as const;

export function InboxChip() {
  return <span className={`${chipClass} ${neutral}`}>Inbox</span>;
}

export function statusLabel(status: Item["status"]): string {
  return chips[status ?? "in_progress"][0];
}

export function StatusChip({ status }: { status: Item["status"] }) {
  const [label, tone] = chips[status ?? "in_progress"];
  return <span className={`${chipClass} ${tone}`}>{label}</span>;
}

export type ItemStatus = keyof typeof chips;

export const statusOptions = (
  Object.entries(chips) as [ItemStatus, (typeof chips)[ItemStatus]][]
).map(([value, [label]]) => ({ value, label }));
