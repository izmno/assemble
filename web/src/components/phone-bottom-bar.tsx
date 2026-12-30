import { type ReactNode, useLayoutEffect, useRef } from "react";
import { DecisionPlace } from "@/components/decision-bar";
import { useInspectorReview } from "@/components/inspector-panel";
import {
  currentStationVersion,
  ReadingNotice,
  stationLabel,
} from "@/components/item-header";
import type { ItemPhoneTab } from "@/components/item-phone-tabs";
import { useReviewView } from "@/components/review-session";
import { useArtifacts } from "@/lib/api/artifacts";
import { useAllStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";

export function PhoneBottomBar({
  item,
  tab,
  viewingStationId,
  viewingVersion,
  commentBox,
  onReturnToCurrent,
  onOpenConversation,
  onHeight,
}: {
  item: Item;
  tab: ItemPhoneTab;
  viewingStationId: string | null;
  viewingVersion: number | null;
  commentBox: ReactNode;
  onReturnToCurrent: () => void;
  onOpenConversation: () => void;
  onHeight: (height: number) => void;
}) {
  const stations = useAllStations();
  const artifacts = useArtifacts(item.id);
  const barRef = useRef<HTMLDivElement>(null);
  const currentVersion = currentStationVersion(
    artifacts.data?.artifacts ?? [],
    item.stationId,
  );
  const viewingCurrentStation = viewingStationId === (item.stationId ?? null);
  const viewingCurrentText =
    viewingCurrentStation &&
    (viewingVersion == null || viewingVersion === currentVersion);
  const reviewView = useReviewView();
  const inReview = Boolean(reviewView?.inReviewView);
  const reviewEntry =
    inReview && reviewView?.entry?.itemId === item.id ? reviewView.entry : null;
  const isOpenEntry = reviewEntry == null || reviewEntry.result === "open";
  const awaitingReview =
    item.status === "awaiting_review" && item.stationId != null;
  const readingOther = awaitingReview && !viewingCurrentText && isOpenEntry;
  const review = useInspectorReview(item, currentVersion);
  const shownVersion = viewingVersion ?? currentVersion;
  const showComposer = tab === "conversation" && commentBox != null;
  const showReview =
    !showComposer && awaitingReview && viewingCurrentText && isOpenEntry;
  const notice =
    !showComposer && readingOther ? (
      <ReadingNotice
        viewingCurrentStation={viewingCurrentStation}
        shownVersion={shownVersion}
        currentVersion={currentVersion}
        shownStation={stationLabel(viewingStationId, stations.data?.stations)}
        currentStation={stationLabel(item.stationId, stations.data?.stations)}
        onReturn={onReturnToCurrent}
      />
    ) : null;
  const visible = showComposer || showReview || notice != null;

  useLayoutEffect(() => {
    const node = barRef.current;
    if (!visible || !node) {
      onHeight(0);
      return;
    }
    const measure = () => onHeight(node.getBoundingClientRect().height);
    measure();
    const observer =
      typeof ResizeObserver === "function" ? new ResizeObserver(measure) : null;
    observer?.observe(node);
    return () => observer?.disconnect();
  }, [visible, onHeight]);

  if (!visible) return null;

  return (
    <div
      ref={barRef}
      data-slot="phone-bottom-bar"
      className="fixed inset-x-0 bottom-0 z-40 border-t border-border bg-background px-4 py-3"
    >
      {showComposer ? (
        commentBox
      ) : showReview ? (
        <DecisionPlace
          item={item}
          blocking={review.blocking}
          findingsPrefill={review.prefill}
          showReview
          reasonsFirst
          onReasonClick={onOpenConversation}
        />
      ) : (
        notice
      )}
    </div>
  );
}
