import { Link } from "@tanstack/react-router";
import { ClaimBadge } from "@/components/claim-badge";
import { FlagBadge } from "@/components/item-flags";
import { ItemNumber } from "@/components/item-number";
import { BoardProjectLabel } from "@/components/item-project-label";
import { InboxChip, StatusChip } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import { WipMarker } from "@/components/wip-marker";
import { useItemSendBacks } from "@/lib/api/send-backs";
import { useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";
import { formatRelativeTime } from "@/lib/relative-time";
import { columnReviewLabel, columnReviewName } from "@/lib/review-queue";
import { wipCount, wipState } from "@/lib/wip";

export function BoardColumn({
  headingId,
  title,
  items,
  emptyText,
  wipLimit,
  inbox = false,
  wipTotal,
  showVisibleCount = false,
  reviewCount,
  onReview,
}: {
  headingId: string;
  title: string;
  items: Item[];
  emptyText: string;
  wipLimit?: number | null;
  inbox?: boolean;
  wipTotal?: number;
  showVisibleCount?: boolean;
  reviewCount?: number;
  onReview?: () => void;
}) {
  const count = wipTotal ?? wipCount(items);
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
      {limited && showVisibleCount ? (
        <p className="text-sm text-muted-foreground">{items.length} shown</p>
      ) : null}
      {!inbox &&
      typeof reviewCount === "number" &&
      reviewCount >= 1 &&
      onReview ? (
        <Button
          type="button"
          variant="outline"
          className="mt-2 w-fit"
          aria-label={columnReviewName(reviewCount, title)}
          onClick={onReview}
        >
          {columnReviewLabel(reviewCount)}
        </Button>
      ) : null}
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{emptyText}</p>
      ) : (
        <ul className="mt-3 flex max-h-[calc(100svh-12rem)] flex-col gap-3 overflow-y-auto p-1">
          {items.map((item) => (
            <li key={item.id}>
              <Link
                to="/items/$itemId"
                params={{ itemId: item.id }}
                className="flex w-full min-w-0 flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              >
                <BoardProjectLabel item={item} />
                <span className="font-medium break-words">
                  <ItemNumber number={item.number} />
                  {item.title}
                </span>
                {inbox && item.status !== "rejected" ? (
                  <InboxChip />
                ) : (
                  <StatusChip status={item.status} />
                )}
                {item.status === "changes_requested" ? (
                  <SentBackLine item={item} />
                ) : null}
                <ClaimBadge claim={item.claim} />
                <FlagBadge flags={item.flags} />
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

function SentBackLine({ item }: { item: Item }) {
  const history = useItemSendBacks(item.id);
  const stations = useStations();
  if (!history.isSuccess || !stations.isSuccess) return null;
  const newest = history.data.sendBacks[0];
  if (!newest || newest.targetStationId !== item.stationId) return null;
  const name = stations.data.stations.find(
    (station) => station.id === newest.targetStationId,
  )?.name;
  if (!name) return null;
  return (
    <span className="text-sm text-muted-foreground">
      <span aria-hidden="true">↩ </span>
      <span className="sr-only">Sent back to </span>
      {name}
    </span>
  );
}
