import { Link } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";
import { ClaimBadge } from "@/components/claim-badge";
import { FlagBadge } from "@/components/item-flags";
import { ItemNumber } from "@/components/item-number";
import { BoardProjectLabel } from "@/components/item-project-label";
import { InboxChip, StatusChip } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import { WipMarker } from "@/components/wip-marker";
import { useItemSendBacks } from "@/lib/api/send-backs";
import { useAllStations, useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";
import { columnFades } from "@/lib/board-column-fades";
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
      className="board-column flex w-[304px] shrink-0 flex-col"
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
        <ColumnCardList headingId={headingId} items={items} inbox={inbox} />
      )}
    </section>
  );
}

function ColumnCardList({
  headingId,
  items,
  inbox,
}: {
  headingId: string;
  items: Item[];
  inbox: boolean;
}) {
  const listRef = useRef<HTMLUListElement>(null);
  const [fades, setFades] = useState({ top: false, bottom: false });

  useLayoutEffect(() => {
    const list = listRef.current;
    if (!list) return;

    let frame = 0;
    const update = () => {
      frame = 0;
      const next = columnFades(
        list.scrollTop,
        list.clientHeight,
        list.scrollHeight,
      );
      setFades((current) =>
        current.top === next.top && current.bottom === next.bottom
          ? current
          : next,
      );
    };
    const onScroll = () => {
      if (frame !== 0) return;
      frame = window.requestAnimationFrame(update);
    };

    update();
    list.addEventListener("scroll", onScroll, { passive: true });
    const observer =
      typeof ResizeObserver === "function" ? new ResizeObserver(update) : null;
    observer?.observe(list);
    for (const child of list.children) observer?.observe(child);
    return () => {
      list.removeEventListener("scroll", onScroll);
      observer?.disconnect();
      if (frame !== 0) window.cancelAnimationFrame(frame);
    };
  }, []);

  useLayoutEffect(() => {
    const list = listRef.current;
    if (!list || items.length === 0) return;
    setFades(columnFades(list.scrollTop, list.clientHeight, list.scrollHeight));
  }, [items]);

  return (
    <div className="relative mt-3 min-h-0 flex-1">
      <div
        aria-hidden="true"
        data-slot="column-fade-top"
        data-visible={fades.top ? "true" : "false"}
        className="board-column-fade board-column-fade-top"
      />
      <ul
        ref={listRef}
        data-slot="board-column-list"
        aria-labelledby={headingId}
        className="board-column-list flex h-full max-h-[calc(100svh-12rem)] flex-col gap-3 overflow-y-auto p-1"
      >
        {items.map((item) => (
          <li key={item.id}>
            <Link
              to="/items/$itemId"
              params={{ itemId: item.id }}
              className="flex w-[280px] min-w-0 flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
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
      <div
        aria-hidden="true"
        data-slot="column-fade-bottom"
        data-visible={fades.bottom ? "true" : "false"}
        className="board-column-fade board-column-fade-bottom"
      />
    </div>
  );
}

function SentBackLine({ item }: { item: Item }) {
  const history = useItemSendBacks(item.id);
  const stations = useStations();
  const newest = history.data?.sendBacks[0];
  const onFirstLine = Boolean(
    newest &&
      stations.data?.stations.some(
        (station) => station.id === newest.targetStationId,
      ),
  );
  const allStations = useAllStations(
    Boolean(newest && stations.isSuccess && !onFirstLine),
  );
  if (!history.isSuccess || !stations.isSuccess) return null;
  if (!newest || newest.targetStationId !== item.stationId) return null;
  const name = (
    onFirstLine ? stations.data.stations : allStations.data?.stations
  )?.find((station) => station.id === newest.targetStationId)?.name;
  if (!name) return null;
  return (
    <span className="text-sm text-muted-foreground">
      <span aria-hidden="true">↩ </span>
      <span className="sr-only">Sent back to </span>
      {name}
    </span>
  );
}
