import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { ClaimBadge } from "@/components/claim-badge";
import {
  DecisionPlace,
  SendBackDialog,
  useSendBackTargets,
} from "@/components/decision-bar";
import { DeleteItemDialog } from "@/components/delete-item-dialog";
import { useInspectorReview } from "@/components/inspector-panel";
import { ItemNumber, itemNumberText } from "@/components/item-number";
import { HeaderProjectLabel } from "@/components/item-project-label";
import {
  EarlierTextDialog,
  EarlierTextsDialog,
  useEarlierTexts,
} from "@/components/item-versions";
import { useLineageShown } from "@/components/lineage-strip";
import { RejectItemDialog } from "@/components/reject-item-dialog";
import { useReviewDrafts, useReviewView } from "@/components/review-session";
import { StatusChip } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { itemQueryKey, useArtifacts } from "@/lib/api/artifacts";
import { useReopenItem } from "@/lib/api/item-actions";
import { useAllStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item, ItemRevision } from "@/lib/api/types";
import { useItemStations } from "@/lib/item-line";
import { displayedProjectName, useProjectCatalog } from "@/lib/item-project";
import { resultLabel } from "@/lib/review-session";
import { useWideScreen } from "@/lib/use-wide-screen";

function byNewest(a: ArtifactSummary, b: ArtifactSummary) {
  if (a.createdAt === b.createdAt) return b.version - a.version;
  return a.createdAt < b.createdAt ? 1 : -1;
}

export function currentStationVersion(
  artifacts: ArtifactSummary[],
  stationId: string | null | undefined,
): number | null {
  if (stationId == null) return null;
  const versions = artifacts
    .filter((row) => row.stationId === stationId)
    .sort(byNewest);
  const current =
    versions.find((row) => row.status === "current") ?? versions[0] ?? null;
  return current?.version ?? null;
}

export function stationLabel(
  stationId: string | null | undefined,
  stations: { id: string; name: string }[] | undefined,
): string {
  if (stationId == null) return "Inbox";
  return (
    stations?.find((station) => station.id === stationId)?.name ??
    "this station"
  );
}

export function ItemHeader({
  item,
  viewingStationId,
  viewingVersion,
  onReturnToCurrent,
  onEdit,
  hideDecisions = false,
}: {
  item: Item;
  viewingStationId: string | null;
  viewingVersion: number | null;
  onReturnToCurrent: () => void;
  onEdit: () => void;
  hideDecisions?: boolean;
}) {
  const wide = useWideScreen();
  const reviewView = useReviewView();
  const inReview = Boolean(reviewView?.inReviewView);
  const wideReview = wide && inReview;
  const reviewEntry =
    inReview && reviewView?.entry?.itemId === item.id ? reviewView.entry : null;
  const handled = reviewEntry != null && reviewEntry.result !== "open";
  const stations = useAllStations();
  const lineStations = useItemStations(item);
  const artifacts = useArtifacts(item.id);
  const catalog = useProjectCatalog();
  const lineageShown = useLineageShown(item);
  const stationName =
    item.stationId == null
      ? "Inbox"
      : (lineStations.allStations.find(
          (station) => station.id === item.stationId,
        )?.name ?? null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [seenId, setSeenId] = useState(item.id);
  if (seenId !== item.id) {
    setSeenId(item.id);
    setActionError(null);
  }

  const currentVersion = currentStationVersion(
    artifacts.data?.artifacts ?? [],
    item.stationId,
  );
  const viewingCurrentStation = viewingStationId === (item.stationId ?? null);
  const viewingCurrentText =
    viewingCurrentStation &&
    (viewingVersion == null || viewingVersion === currentVersion);
  const awaitingReview =
    item.status === "awaiting_review" && item.stationId != null;
  const readingOther = awaitingReview && !viewingCurrentText;
  const review = useInspectorReview(item, currentVersion);
  const shownVersion = viewingVersion ?? currentVersion;
  const numberText = itemNumberText(item.number);
  const projectName =
    catalog.exists && item.project
      ? displayedProjectName(item, catalog.projects)
      : null;

  return (
    <>
      {inReview ? null : (
        <BoardPath
          wide={wide}
          numberText={numberText}
          projectName={projectName}
        />
      )}
      {handled && reviewEntry ? (
        <p className="text-sm font-medium">{resultLabel(reviewEntry)}</p>
      ) : null}
      <div
        data-slot="title-row"
        className={
          wide
            ? "sticky top-0 z-10 flex items-start justify-between gap-3 bg-background py-2"
            : "flex flex-col gap-3"
        }
      >
        <h1 className="min-w-0 text-2xl font-medium tracking-tight break-words">
          <ItemNumber number={item.number} />
          {item.title}
        </h1>
        <div
          data-slot="decision-place"
          className="flex shrink-0 flex-col items-stretch gap-2 lg:items-end"
        >
          <DecisionPlace
            item={item}
            blocking={review.blocking}
            findingsPrefill={review.prefill}
            showReview={
              !hideDecisions &&
              awaitingReview &&
              viewingCurrentText &&
              !handled &&
              !wideReview
            }
            notice={
              !hideDecisions && readingOther && !wideReview ? (
                <ReadingNotice
                  viewingCurrentStation={viewingCurrentStation}
                  shownVersion={shownVersion}
                  currentVersion={currentVersion}
                  shownStation={stationLabel(
                    viewingStationId,
                    stations.data?.stations,
                  )}
                  currentStation={stationLabel(
                    item.stationId,
                    stations.data?.stations,
                  )}
                  onReturn={onReturnToCurrent}
                />
              ) : null
            }
            menu={
              <ItemMenu
                item={item}
                viewingCurrentText={viewingCurrentText}
                hideSendBack={wideReview}
                onEdit={() => {
                  setActionError(null);
                  onEdit();
                }}
                onError={setActionError}
              />
            }
          />
        </div>
      </div>
      {actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}
      <header className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          {!lineageShown && stationName ? (
            <p className="min-w-0 text-sm break-words [overflow-wrap:anywhere] text-muted-foreground">
              {stationName}
            </p>
          ) : null}
          <HeaderProjectLabel item={item} />
          {lineageShown ? null : <StatusChip status={item.status} />}
          <ClaimBadge claim={item.claim} />
        </div>
      </header>
    </>
  );
}

function BoardPath({
  wide,
  numberText,
  projectName,
}: {
  wide: boolean;
  numberText: string | null;
  projectName: string | null;
}) {
  if (!wide) {
    return (
      <Link
        to="/board"
        className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        Board
      </Link>
    );
  }
  return (
    <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
      <ol className="flex flex-wrap items-center gap-1">
        <li>
          <Link
            to="/board"
            className="underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            Board
          </Link>
        </li>
        {projectName ? (
          <>
            <li aria-hidden="true">{">"}</li>
            <li>{projectName}</li>
          </>
        ) : null}
        {numberText ? (
          <>
            <li aria-hidden="true">{">"}</li>
            <li>{numberText}</li>
          </>
        ) : null}
      </ol>
    </nav>
  );
}

export function ReadingNotice({
  viewingCurrentStation,
  shownVersion,
  currentVersion,
  shownStation,
  currentStation,
  onReturn,
}: {
  viewingCurrentStation: boolean;
  shownVersion: number | null;
  currentVersion: number | null;
  shownStation: string;
  currentStation: string;
  onReturn: () => void;
}) {
  if (
    viewingCurrentStation &&
    shownVersion != null &&
    currentVersion != null &&
    shownVersion !== currentVersion
  ) {
    return (
      <p className="text-sm text-muted-foreground">
        {`You are reading version ${shownVersion}. `}
        <button
          type="button"
          className="text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={onReturn}
        >
          {`Go to version ${currentVersion}.`}
        </button>
      </p>
    );
  }
  return (
    <p className="text-sm text-muted-foreground">
      {`You are reading ${shownStation}. `}
      <button
        type="button"
        className="text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={onReturn}
      >
        {`Go to ${currentStation}.`}
      </button>
    </p>
  );
}

function ItemMenu({
  item,
  viewingCurrentText,
  hideSendBack = false,
  onEdit,
  onError,
}: {
  item: Item;
  viewingCurrentText: boolean;
  hideSendBack?: boolean;
  onEdit: () => void;
  onError: (message: string | null) => void;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const versions = useArtifacts(item.id);
  const reopen = useReopenItem(item.id);
  const earlier = useEarlierTexts(item);
  const reviewView = useReviewView();
  const handled =
    Boolean(reviewView?.inReviewView) &&
    reviewView?.entry?.itemId === item.id &&
    reviewView.entry.result !== "open";
  const awaitingReview =
    item.status === "awaiting_review" && item.stationId != null;
  const sendBack = useSendBackTargets(
    item,
    awaitingReview && viewingCurrentText && !handled && !hideSendBack,
  );
  const rejected = item.status === "rejected";
  const canDelete = versions.isSuccess && versions.data.artifacts.length === 0;
  const drafts = useReviewDrafts(item.id);
  const [rejectOpen, setRejectOpen] = useState(
    drafts.draft?.rejectOpen ?? false,
  );
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [sendOpen, setSendOpen] = useState(
    Boolean(drafts.draft?.sendBackOpen) && item.status === "awaiting_review",
  );
  const [picked, setPicked] = useState<ItemRevision | null>(null);
  const [earlierOpen, setEarlierOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const holdFocus = useRef(false);
  const deleted = useRef(false);

  useEffect(() => {
    const id = item.id;
    return () => {
      if (!deleted.current) return;
      const key = itemQueryKey(id);
      void queryClient.cancelQueries({ queryKey: key });
      queryClient.removeQueries({ queryKey: key });
    };
  }, [item.id, queryClient]);

  function choose(action: () => void) {
    holdFocus.current = true;
    onError(null);
    action();
  }

  return (
    <div className="shrink-0">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={triggerRef}
            type="button"
            variant="ghost"
            size="icon"
            aria-label={`Actions for ${item.title}`}
          >
            <span aria-hidden="true">⋯</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          className="min-w-44"
          onCloseAutoFocus={(event) => {
            if (!holdFocus.current) return;
            holdFocus.current = false;
            event.preventDefault();
          }}
        >
          <DropdownMenuItem onSelect={() => choose(onEdit)}>
            Edit
          </DropdownMenuItem>
          {earlier.show ? (
            <DropdownMenuItem
              onSelect={() => choose(() => setEarlierOpen(true))}
            >
              Earlier texts
            </DropdownMenuItem>
          ) : null}
          {sendBack.show ? (
            <DropdownMenuItem
              onSelect={() =>
                choose(() => {
                  setSendOpen(true);
                  drafts.save({ sendBackOpen: true });
                })
              }
            >
              Send back...
            </DropdownMenuItem>
          ) : null}
          {rejected ? (
            <DropdownMenuItem
              disabled={reopen.isPending}
              onSelect={() => {
                onError(null);
                reopen.mutate(undefined, {
                  onError: (error) => {
                    onError(
                      error instanceof Error
                        ? error.message
                        : "Could not reopen the item.",
                    );
                  },
                });
              }}
            >
              Reopen
            </DropdownMenuItem>
          ) : handled ? null : (
            <DropdownMenuItem
              onSelect={() =>
                choose(() => {
                  setRejectOpen(true);
                  drafts.save({ rejectOpen: true });
                })
              }
            >
              Reject…
            </DropdownMenuItem>
          )}
          {canDelete ? (
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => choose(() => setDeleteOpen(true))}
            >
              Delete…
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      <EarlierTextsDialog
        open={earlierOpen}
        revisions={earlier.revisions}
        onOpenChange={setEarlierOpen}
        onPick={(revision) => {
          setEarlierOpen(false);
          setPicked(revision);
        }}
      />
      <EarlierTextDialog
        picked={picked}
        onClose={() => setPicked(null)}
        restoreFocus={() => triggerRef.current?.focus()}
      />
      <SendBackDialog
        item={item}
        open={sendOpen}
        onOpenChange={(open) => {
          setSendOpen(open);
          drafts.save({ sendBackOpen: open });
        }}
      />
      <RejectItemDialog
        itemId={item.id}
        open={rejectOpen}
        onOpenChange={(open) => {
          setRejectOpen(open);
          drafts.save({ rejectOpen: open });
        }}
      />
      <DeleteItemDialog
        itemId={item.id}
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        onDeleted={() => {
          deleted.current = true;
          void navigate({ to: "/board" });
        }}
      />
    </div>
  );
}
