import type { Item } from "@/lib/api/types";

const chipClass =
  "inline-flex w-fit items-center rounded-full px-2 py-0.5 text-xs font-medium";
const neutral = "bg-muted text-muted-foreground";

const chips = {
  in_progress: ["In progress", neutral],
  inspecting: ["Inspecting", neutral],
  awaiting_review: ["Awaiting review", "bg-accent text-accent-foreground"],
  changes_requested: [
    "Changes requested",
    "bg-destructive/10 text-destructive",
  ],
  done: ["Done", "bg-primary/10 text-primary"],
  rejected: ["Rejected", neutral],
} as const;

export function InboxChip() {
  return <span className={`${chipClass} ${neutral}`}>Inbox</span>;
}

export function StatusChip({ status }: { status: Item["status"] }) {
  const [label, tone] = chips[status ?? "in_progress"];
  return <span className={`${chipClass} ${tone}`}>{label}</span>;
}
