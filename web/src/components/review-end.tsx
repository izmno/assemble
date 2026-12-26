import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { itemHeadingText } from "@/components/item-number";
import { useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import { useWaitingItems, waitingItemsQueryKey } from "@/lib/api/items";
import { useStations } from "@/lib/api/stations";
import { groupWaitingByStation, waitingNowItems } from "@/lib/review-queue";
import {
  approvedEndEntries,
  backToStartLabel,
  finishedHeading,
  handledEndEntries,
  resultLabel,
  reviewIsFinished,
  skippedActionLabel,
  skippedEntries,
  visibleResultCounts,
  waitingNowActionLabel,
  waitingNowLine,
} from "@/lib/review-session";

function EndEntryButton({
  number,
  title,
  result,
  onOpen,
}: {
  number: number | null;
  title: string;
  result: string;
  onOpen: () => void;
}) {
  return (
    <li>
      <button
        type="button"
        className="flex w-full min-w-0 flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={onOpen}
      >
        <span className="font-medium break-words">
          {itemHeadingText(number, title)}
        </span>
        <span className="text-sm text-muted-foreground">{result}</span>
      </button>
    </li>
  );
}

export function ReviewEndPage() {
  const view = useReviewView();
  const queryClient = useQueryClient();
  const waiting = useWaitingItems();
  const stations = useStations();
  const [approvedOpen, setApprovedOpen] = useState(false);
  const session = view?.session ?? null;

  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: waitingItemsQueryKey });
  }, [queryClient]);

  const skipped = session ? skippedEntries(session.entries) : [];
  const waitingNow = useMemo(() => {
    if (!session || !waiting.isSuccess || !waiting.data) return [];
    return waitingNowItems(waiting.data, {
      startProject: session.startProject,
      startStationId: session.startStationId,
      startQuery: session.startQuery,
      skippedItemIds: skippedEntries(session.entries).map(
        (entry) => entry.itemId,
      ),
    });
  }, [session, waiting.data, waiting.isSuccess]);

  if (!view?.onEndPage || !session || !reviewIsFinished(session.entries)) {
    return null;
  }

  const counts = visibleResultCounts(session.entries);
  const handled = handledEndEntries(session.entries);
  const approved = approvedEndEntries(session.entries);
  const showWaitingNow =
    waiting.isSuccess && stations.isSuccess && waitingNow.length >= 1;

  const openEntry = (itemId: string) => {
    const index = session.entries.findIndex((entry) => entry.itemId === itemId);
    if (index < 0) return;
    void view.openPosition(index + 1);
  };

  const reviewWaitingNow = () => {
    if (!stations.data || waitingNow.length === 0) return;
    const groups = groupWaitingByStation(
      waitingNow,
      stations.data.stations,
      session.startProject ?? "all",
    );
    void view.startReview(
      groups,
      session.startProject,
      session.startStationId,
      {
        startPage: session.startPage,
        startStationId: session.startStationId,
        startQuery: session.startQuery,
        startBoardSearch: session.startBoardSearch,
      },
    );
  };

  return (
    <div className="flex w-full flex-col gap-6">
      <h1 className="text-2xl font-medium tracking-tight">
        {finishedHeading(session.entries.length)}
      </h1>
      {counts.length > 0 ? (
        <p className="text-sm text-muted-foreground">{counts.join(" ")}</p>
      ) : null}
      {skipped.length >= 1 ? (
        <Button
          type="button"
          className="w-fit"
          onClick={() => void view.openSkipped()}
        >
          {skippedActionLabel(skipped.length)}
        </Button>
      ) : null}
      {showWaitingNow ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-muted-foreground">
            {waitingNowLine(waitingNow.length)}
          </p>
          <Button type="button" variant="outline" onClick={reviewWaitingNow}>
            {waitingNowActionLabel(waitingNow.length)}
          </Button>
        </div>
      ) : null}
      {handled.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {handled.map((entry) => (
            <EndEntryButton
              key={entry.itemId}
              number={entry.number}
              title={entry.title}
              result={resultLabel(entry)}
              onOpen={() => openEntry(entry.itemId)}
            />
          ))}
        </ul>
      ) : null}
      {approved.length >= 1 ? (
        <div className="flex flex-col gap-3">
          <Button
            type="button"
            variant="outline"
            className="w-fit"
            aria-expanded={approvedOpen}
            onClick={() => setApprovedOpen((current) => !current)}
          >
            {`Show ${approved.length} approved`}
          </Button>
          {approvedOpen ? (
            <ul className="flex flex-col gap-3">
              {approved.map((entry) => (
                <EndEntryButton
                  key={entry.itemId}
                  number={entry.number}
                  title={entry.title}
                  result={resultLabel(entry)}
                  onOpen={() => openEntry(entry.itemId)}
                />
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
      <Button
        type="button"
        variant="outline"
        className="w-fit"
        onClick={() => view.requestLeave("end")}
      >
        {backToStartLabel(session.startPage)}
      </Button>
    </div>
  );
}
