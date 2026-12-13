import { Link } from "@tanstack/react-router";
import { ClaimBadge } from "@/components/claim-badge";
import { StatusChip } from "@/components/status-chip";
import { WipMarker } from "@/components/wip-marker";
import type { Item } from "@/lib/api/types";
import { formatRelativeTime } from "@/lib/relative-time";
import { wipCount, wipState } from "@/lib/wip";

export function BoardColumn({
  headingId,
  title,
  items,
  emptyText,
  wipLimit,
}: {
  headingId: string;
  title: string;
  items: Item[];
  emptyText: string;
  wipLimit?: number | null;
}) {
  const count = wipCount(items);
  const limited = typeof wipLimit === "number";
  const heading = limited
    ? `${title} ${count} / ${wipLimit}`
    : `${title} - ${count}`;
  return (
    <section
      aria-labelledby={headingId}
      className="flex w-72 shrink-0 flex-col"
    >
      <div className="flex items-center gap-1.5">
        <h2 id={headingId} className="text-sm font-medium">
          {heading}
        </h2>
        {limited ? (
          <WipMarker
            count={count}
            limit={wipLimit}
            state={wipState(count, wipLimit)}
          />
        ) : null}
      </div>
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{emptyText}</p>
      ) : (
        <ul className="mt-3 flex max-h-[calc(100svh-12rem)] flex-col gap-3 overflow-y-auto p-1">
          {items.map((item) => (
            <li key={item.id}>
              <Link
                to="/items/$itemId"
                params={{ itemId: item.id }}
                className="flex w-full flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              >
                <span className="font-medium break-words">{item.title}</span>
                <StatusChip status={item.status} />
                <ClaimBadge claim={item.claim} />
                <span className="text-sm text-muted-foreground">
                  {item.createdBy} -{" "}
                  {formatRelativeTime(item.statusChangedAt ?? item.createdAt)}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
