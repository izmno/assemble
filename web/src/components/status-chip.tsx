import type { Item } from "@/lib/api/types";

const chips = {
  in_progress: ["In progress", "bg-muted text-muted-foreground"],
  inspecting: ["Inspecting", "bg-muted text-muted-foreground"],
  awaiting_review: ["Awaiting review", "bg-accent text-accent-foreground"],
  changes_requested: [
    "Changes requested",
    "bg-destructive/10 text-destructive",
  ],
  done: ["Done", "bg-primary/10 text-primary"],
} as const;

export function StatusChip({ status }: { status: Item["status"] }) {
  const [label, tone] = chips[status ?? "in_progress"];
  return (
    <span
      className={`inline-flex w-fit items-center rounded-full px-2 py-0.5 text-xs font-medium ${tone}`}
    >
      {label}
    </span>
  );
}
