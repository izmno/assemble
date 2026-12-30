import { useEffect, useId, useState } from "react";
import { toast } from "sonner";
import {
  changesPrefill,
  decisionError,
  RequestChangesDialog,
  reasonLimitCopy,
  reasonTooLong,
  SendBackDialog,
  useSendBackTargets,
} from "@/components/decision-bar";
import { useInspectorReview } from "@/components/inspector-panel";
import { useReviewDrafts, useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import { useArtifacts } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import { stationKey, useCreateMessage, useMessages } from "@/lib/api/messages";
import { useReviewItem } from "@/lib/api/review";
import { useAllStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item } from "@/lib/api/types";
import { patchItemDraft, setReviewDeciding } from "@/lib/review-session";

const boxPlaceholder = "Write a comment, or what should change...";

function byNewest(a: ArtifactSummary, b: ArtifactSummary) {
  if (a.createdAt === b.createdAt) return b.version - a.version;
  return a.createdAt < b.createdAt ? 1 : -1;
}

function currentStationVersion(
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

function stationLabel(
  stationId: string | null | undefined,
  stations: { id: string; name: string }[] | undefined,
): string {
  if (stationId == null) return "Inbox";
  return (
    stations?.find((station) => station.id === stationId)?.name ??
    "this station"
  );
}

export function decisionBoxLine({
  openQuestions,
  major,
  minor,
  hasFindings,
  passed,
  version,
}: {
  openQuestions: number;
  major: number;
  minor: number;
  hasFindings: boolean;
  passed: boolean;
  version: number | null;
}): string {
  if (openQuestions === 1) return "Answer 1 question before you approve.";
  if (openQuestions > 1) {
    return `Answer ${openQuestions} questions before you approve.`;
  }
  if (hasFindings) return `Inspector found ${major} major, ${minor} minor.`;
  if (passed && version != null) {
    return `Inspector passed version ${version}. No open questions.`;
  }
  return "Not inspected.";
}

function commentError(error: unknown): string {
  if (error instanceof Error && error.message !== "") return error.message;
  return "Could not send the message. Check your connection and try again.";
}

export function DecisionBox({
  item,
  viewingStationId,
  viewingVersion,
  onReturnToCurrent,
}: {
  item: Item;
  viewingStationId: string | null;
  viewingVersion: number | null;
  onReturnToCurrent: () => void;
}) {
  const reviewView = useReviewView();
  const drafts = useReviewDrafts(item.id);
  const saved = drafts.draft;
  const stations = useAllStations();
  const artifacts = useArtifacts(item.id);
  const messages = useMessages(item.id, stationKey(item));
  const create = useCreateMessage(item.id);
  const review = useReviewItem(item.id);
  const currentVersion = currentStationVersion(
    artifacts.data?.artifacts ?? [],
    item.stationId,
  );
  const inspector = useInspectorReview(item, currentVersion);
  const [text, setText] = useState(saved?.composer ?? "");
  const [asking, setAsking] = useState(saved?.kind === "question");
  const [commentErrorText, setCommentErrorText] = useState<string | null>(null);
  const [approveError, setApproveError] = useState<string | null>(null);
  const [changesOpen, setChangesOpen] = useState(saved?.changesOpen ?? false);
  const [sendOpen, setSendOpen] = useState(
    Boolean(saved?.sendBackOpen) && item.status === "awaiting_review",
  );
  const lineId = useId();
  const fieldId = useId();
  const entry =
    reviewView?.inReviewView && reviewView.entry?.itemId === item.id
      ? reviewView.entry
      : null;
  const handled = entry != null && entry.result !== "open";
  const viewingCurrentStation = viewingStationId === (item.stationId ?? null);
  const viewingCurrentText =
    viewingCurrentStation &&
    (viewingVersion == null || viewingVersion === currentVersion);
  const shownVersion = viewingVersion ?? currentVersion;
  const sendBack = useSendBackTargets(
    item,
    !handled && viewingCurrentText && item.status === "awaiting_review",
  );
  const openQuestions = messages.isSuccess
    ? messages.data.messages.filter(
        (message) => message.kind === "question" && !message.resolved,
      ).length
    : 0;
  const line = decisionBoxLine({
    openQuestions,
    major: inspector.major,
    minor: inspector.minor,
    hasFindings: inspector.findings.length > 0,
    passed: inspector.passed,
    version: currentVersion,
  });
  const trimmed = text.trim();
  const pending = review.isPending || create.isPending;
  const approveBlocked =
    messages.isPending || openQuestions > 0 || inspector.blocking;
  const showDecisions = !handled && viewingCurrentText;
  const showComposer = viewingCurrentStation;
  const findingsPrefill = changesPrefill(inspector.prefill, text);

  useEffect(() => {
    if (!entry) return;
    if (
      item.status !== "awaiting_review" ||
      item.stationId !== entry.stationId
    ) {
      setText("");
      setAsking(false);
      patchItemDraft(item.id, { composer: "", kind: "comment" });
    }
  }, [entry, item.id, item.stationId, item.status]);

  function saveText(next: string) {
    setText(next);
    drafts.save({ composer: next });
  }

  function clearBox() {
    setText("");
    setAsking(false);
    drafts.save({ composer: "", kind: "comment" });
  }

  function sendComment() {
    if (trimmed === "" || create.isPending) return;
    setCommentErrorText(null);
    create.mutate(
      { kind: asking ? "question" : "comment", body: trimmed },
      {
        onSuccess: () => {
          clearBox();
          setCommentErrorText(null);
        },
        onError: (error) => setCommentErrorText(commentError(error)),
      },
    );
  }

  function approve() {
    if (reasonTooLong(text)) {
      setApproveError(reasonLimitCopy);
      return;
    }
    setApproveError(null);
    setReviewDeciding(item.id);
    review.mutate(
      trimmed === ""
        ? { decision: "approve" }
        : { decision: "approve", comment: trimmed },
      {
        onSuccess: () => {
          setReviewDeciding(null);
          clearBox();
        },
        onError: (error) => {
          setReviewDeciding(null);
          const message = decisionError(error);
          if (message == null) return;
          if (
            error instanceof ApiError &&
            error.status === 409 &&
            error.code === "not_reviewable"
          ) {
            toast.error(message);
            reviewView?.markCurrentNotReviewable();
            return;
          }
          setApproveError(message);
        },
      },
    );
  }

  const readingLine =
    viewingCurrentStation &&
    shownVersion != null &&
    currentVersion != null &&
    shownVersion !== currentVersion ? (
      <p className="text-sm text-muted-foreground">
        {`You are reading version ${shownVersion}. `}
        <button
          type="button"
          className="text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={onReturnToCurrent}
        >
          {`Go to version ${currentVersion}.`}
        </button>
      </p>
    ) : !viewingCurrentStation ? (
      <p className="text-sm text-muted-foreground">
        {`You are reading ${stationLabel(viewingStationId, stations.data?.stations)}. `}
        <button
          type="button"
          className="text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={onReturnToCurrent}
        >
          {`Go to ${stationLabel(item.stationId, stations.data?.stations)}.`}
        </button>
      </p>
    ) : null;

  return (
    <div data-slot="decision-box" className="flex flex-col gap-3">
      {showDecisions ? (
        <p id={lineId} className="text-sm text-muted-foreground">
          {line}
        </p>
      ) : (
        readingLine
      )}
      {showComposer ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            sendComment();
          }}
        >
          <Label htmlFor={fieldId} className="sr-only">
            {boxPlaceholder}
          </Label>
          <textarea
            id={fieldId}
            value={text}
            placeholder={boxPlaceholder}
            aria-label={boxPlaceholder}
            className="min-h-[calc(2lh+1rem)] w-full resize-none rounded-lg border border-input bg-transparent px-2.5 py-2 text-base leading-6 outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm dark:bg-input/30"
            onChange={(event) => saveText(event.target.value)}
          />
          {commentErrorText ? (
            <p role="alert" className="text-sm text-destructive">
              {commentErrorText}
            </p>
          ) : null}
          {approveError ? (
            <p role="alert" className="text-sm text-destructive">
              {approveError}
            </p>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" disabled={trimmed === "" || pending}>
              Comment
            </Button>
            {showDecisions ? (
              <>
                <Button
                  type="button"
                  variant="outline"
                  disabled={pending || asking}
                  onClick={() => {
                    setChangesOpen(true);
                    drafts.save({ changesOpen: true });
                  }}
                >
                  Request changes
                </Button>
                <Button
                  type="button"
                  disabled={pending || asking || approveBlocked}
                  aria-describedby={
                    openQuestions > 0 || inspector.blocking ? lineId : undefined
                  }
                  onClick={approve}
                >
                  {review.isPending && review.variables?.decision === "approve"
                    ? "Approving…"
                    : "Approve"}
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-label="Decision actions"
                    >
                      <span aria-hidden="true">⋯</span>
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="min-w-44">
                    <DropdownMenuCheckboxItem
                      checked={asking}
                      onCheckedChange={(checked) => {
                        const next = checked === true;
                        setAsking(next);
                        drafts.save({ kind: next ? "question" : "comment" });
                      }}
                    >
                      Needs an answer
                    </DropdownMenuCheckboxItem>
                    {sendBack.show ? (
                      <DropdownMenuItem
                        disabled={asking}
                        onSelect={() => {
                          setSendOpen(true);
                          drafts.save({
                            sendBackOpen: true,
                            sendBackReason:
                              saved?.sendBackReason?.trim() === "" ||
                              saved?.sendBackReason == null
                                ? text
                                : saved.sendBackReason,
                          });
                        }}
                      >
                        Send back...
                      </DropdownMenuItem>
                    ) : null}
                  </DropdownMenuContent>
                </DropdownMenu>
              </>
            ) : null}
          </div>
        </form>
      ) : approveError ? (
        <p role="alert" className="text-sm text-destructive">
          {approveError}
        </p>
      ) : null}
      <RequestChangesDialog
        item={item}
        open={changesOpen}
        findingsPrefill={findingsPrefill}
        onOpenChange={(open) => {
          setChangesOpen(open);
          drafts.save({ changesOpen: open });
          if (!open && item.status !== "awaiting_review") clearBox();
        }}
      />
      <SendBackDialog
        item={item}
        open={sendOpen}
        prefillReason={text}
        onOpenChange={(open) => {
          setSendOpen(open);
          drafts.save({ sendBackOpen: open });
        }}
      />
    </div>
  );
}
