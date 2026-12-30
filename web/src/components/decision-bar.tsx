import { type ReactNode, useEffect, useId, useState } from "react";
import { toast } from "sonner";
import { useReviewDrafts, useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api/errors";
import { stationKey, useMessages } from "@/lib/api/messages";
import { useReviewItem } from "@/lib/api/review";
import { useStationConfig } from "@/lib/api/stations";
import type { Item, Station, StationConfig } from "@/lib/api/types";
import { useItemStations } from "@/lib/item-line";
import { setReviewDeciding } from "@/lib/review-session";

const blockingFallback =
  "A blocking inspector finding stops approval. Request changes instead.";

export function decisionError(error: unknown): string | null {
  if (!(error instanceof ApiError)) {
    return "Could not record your decision. Try again.";
  }
  if (error.status === 401) return null;
  if (error.status === 409 && error.code === "not_reviewable") {
    return "This item is no longer awaiting review.";
  }
  if (error.status === 409 && error.code === "open_questions") {
    return "Answer the open question first.";
  }
  if (error.status === 409 && error.code === "inspection_blocking") {
    return error.message.trim() === "" ? blockingFallback : error.message;
  }
  return error.message;
}

function sendBackFailure(error: unknown): string | null {
  if (!(error instanceof ApiError)) {
    return "Could not record your decision. Try again.";
  }
  if (error.status === 401) return null;
  if (error.status === 409 && error.code === "not_reviewable") {
    return "This item is no longer awaiting review.";
  }
  if (error.status === 409 && error.code === "send_back_not_allowed") {
    return "This station does not allow sending back there.";
  }
  return error.message;
}

export function earlierTargets(
  stations: Station[],
  stationId: string,
  rule: StationConfig["sendBack"] | null,
): Station[] {
  if (rule !== "any_earlier" && rule !== "previous_only") return [];
  const ordered = [...stations].sort((a, b) => a.position - b.position);
  const index = ordered.findIndex((station) => station.id === stationId);
  if (index <= 0) return [];
  const previous = ordered[index - 1];
  if (rule === "previous_only") return previous ? [previous] : [];
  return ordered.slice(0, index).reverse();
}

export function approveCopy(
  stations: Station[] | undefined,
  stationId: string,
) {
  const ordered = [...(stations ?? [])].sort((a, b) => a.position - b.position);
  const index = stations
    ? ordered.findIndex((station) => station.id === stationId)
    : -1;
  const next = index >= 0 ? ordered[index + 1] : undefined;
  if (!stations || index < 0) {
    return { label: "Approve", toast: "Approved." };
  }
  if (!next) {
    return { label: "Approve and finish", toast: "Approved. Item done." };
  }
  return {
    label: `Approve and move to ${next.name}`,
    toast: `Approved. Moved to ${next.name}.`,
  };
}

export function questionApproveReason(count: number): string {
  return count === 1
    ? "Answer 1 question to approve"
    : `Answer ${count} questions to approve`;
}

export const reasonLimitCopy = "A reason can have at most 2,000 characters.";

export function reasonLength(text: string): number {
  return Array.from(text.trim()).length;
}

export function reasonTooLong(text: string): boolean {
  return reasonLength(text) > 2000;
}

export function changesPrefill(findings: string, boxText: string): string {
  const note = boxText.trim();
  if (findings.trim() === "") return boxText;
  if (note === "") return findings;
  return `${findings}\n${boxText}`;
}

export function DecisionPlace({
  item,
  blocking = false,
  findingsPrefill = "",
  showReview = true,
  notice,
  menu,
  reasonsFirst = false,
  onReasonClick,
}: {
  item: Item;
  blocking?: boolean;
  findingsPrefill?: string;
  showReview?: boolean;
  notice?: ReactNode;
  menu?: ReactNode;
  reasonsFirst?: boolean;
  onReasonClick?: () => void;
}) {
  const stations = useItemStations(item);
  const messages = useMessages(item.id, stationKey(item));
  const review = useReviewItem(item.id);
  const reviewView = useReviewView();
  const drafts = useReviewDrafts(item.id);
  const saved = drafts.draft;
  const inReview = Boolean(
    reviewView?.inReviewView &&
      reviewView.entry?.itemId === item.id &&
      reviewView.entry.result === "open",
  );
  const [open, setOpen] = useState(saved?.changesOpen ?? false);
  const [approveError, setApproveError] = useState<string | null>(null);
  const questionsId = useId();
  const blockingId = useId();
  const visible =
    showReview && item.status === "awaiting_review" && item.stationId != null;
  const copy = approveCopy(
    stations.stationsReady ? stations.lineStations : undefined,
    item.stationId ?? "",
  );
  const openQuestions = messages.isSuccess
    ? messages.data.messages.filter(
        (message) => message.kind === "question" && !message.resolved,
      ).length
    : 0;
  const describedBy =
    [
      openQuestions > 0 ? questionsId : undefined,
      blocking ? blockingId : undefined,
    ]
      .filter((id): id is string => id != null)
      .join(" ") || undefined;
  const pending = review.isPending;
  const approving = pending && review.variables?.decision === "approve";

  function failApprove(error: unknown) {
    const text = decisionError(error);
    if (text == null) return;
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "not_reviewable"
    ) {
      toast.error(text);
      setOpen(false);
      setApproveError(null);
      if (inReview) reviewView?.markCurrentNotReviewable();
      return;
    }
    setApproveError(text);
  }

  const changesDialog = (
    <RequestChangesDialog
      item={item}
      open={open}
      findingsPrefill={findingsPrefill}
      onOpenChange={(next) => {
        setOpen(next);
        drafts.save({ changesOpen: next });
      }}
    />
  );

  const reasons =
    openQuestions > 0 || blocking ? (
      <div className="flex flex-col gap-1 text-sm text-muted-foreground">
        {openQuestions > 0 ? (
          onReasonClick ? (
            <button
              type="button"
              id={questionsId}
              className="w-fit text-left underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              onClick={onReasonClick}
            >
              {questionApproveReason(openQuestions)}
            </button>
          ) : (
            <span id={questionsId}>{questionApproveReason(openQuestions)}</span>
          )
        ) : null}
        {blocking ? (
          onReasonClick ? (
            <button
              type="button"
              id={blockingId}
              className="w-fit text-left underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              onClick={onReasonClick}
            >
              Major findings block approval
            </button>
          ) : (
            <span id={blockingId}>Major findings block approval</span>
          )
        ) : null}
      </div>
    ) : null;

  return (
    <>
      {visible ? (
        <div className="flex flex-col items-stretch gap-2 lg:items-end">
          {reasonsFirst ? reasons : null}
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => {
                setOpen(true);
                drafts.save({ changesOpen: true });
              }}
            >
              Request changes
            </Button>
            <Button
              type="button"
              disabled={
                pending || messages.isPending || openQuestions > 0 || blocking
              }
              aria-describedby={describedBy}
              onClick={() => {
                setApproveError(null);
                if (inReview) setReviewDeciding(item.id);
                review.mutate(
                  { decision: "approve" },
                  {
                    onSuccess: () => {
                      setReviewDeciding(null);
                      if (inReview) return;
                      toast.success(copy.toast);
                    },
                    onError: (error) => {
                      setReviewDeciding(null);
                      failApprove(error);
                    },
                  },
                );
              }}
            >
              {approving ? "Approving…" : copy.label}
            </Button>
            {menu}
          </div>
          {reasonsFirst ? null : reasons}
          {approveError ? (
            <p role="alert" className="text-sm text-destructive">
              {approveError}
            </p>
          ) : null}
        </div>
      ) : (
        <div className="flex flex-wrap items-center justify-end gap-2">
          {notice}
          {menu}
        </div>
      )}
      {changesDialog}
    </>
  );
}

export function RequestChangesDialog({
  item,
  open,
  findingsPrefill,
  onOpenChange,
}: {
  item: Item;
  open: boolean;
  findingsPrefill: string;
  onOpenChange: (open: boolean) => void;
}) {
  const review = useReviewItem(item.id);
  const reviewView = useReviewView();
  const drafts = useReviewDrafts(item.id);
  const saved = drafts.draft;
  const inReview = Boolean(
    reviewView?.inReviewView &&
      reviewView.entry?.itemId === item.id &&
      reviewView.entry.result === "open",
  );
  const [comment, setComment] = useState(saved?.changesComment ?? "");
  const [edited, setEdited] = useState(saved?.changesEdited ?? false);
  const [changesError, setChangesError] = useState<string | null>(null);
  const commentId = useId();
  const pending = review.isPending;
  const trimmed = comment.trim();
  if (open && !edited && comment !== findingsPrefill) {
    setComment(findingsPrefill);
  }
  const shownComment = open && !edited ? findingsPrefill : comment;
  if (open && reasonTooLong(shownComment) && changesError !== reasonLimitCopy) {
    setChangesError(reasonLimitCopy);
  }
  if (
    open &&
    !reasonTooLong(shownComment) &&
    changesError === reasonLimitCopy
  ) {
    setChangesError(null);
  }

  function persistChanges(next: {
    comment?: string;
    edited?: boolean;
    open?: boolean;
  }) {
    drafts.save({
      changesComment: next.comment ?? comment,
      changesEdited: next.edited ?? edited,
      changesOpen: next.open ?? open,
    });
  }

  function closeDialog() {
    setComment("");
    setEdited(false);
    setChangesError(null);
    drafts.save({
      changesComment: "",
      changesEdited: false,
      changesOpen: false,
    });
    onOpenChange(false);
  }

  function fail(error: unknown) {
    const text = decisionError(error);
    if (text == null) return;
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "not_reviewable"
    ) {
      toast.error(text);
      closeDialog();
      if (inReview) reviewView?.markCurrentNotReviewable();
      return;
    }
    setChangesError(text);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) closeDialog();
        else {
          persistChanges({ open: true });
          onOpenChange(true);
        }
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Request changes</DialogTitle>
          <DialogDescription className="sr-only">
            A comment is required.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (trimmed === "" || pending) return;
            if (reasonTooLong(comment)) {
              setChangesError(reasonLimitCopy);
              return;
            }
            setChangesError(null);
            if (inReview) setReviewDeciding(item.id);
            review.mutate(
              { decision: "request_changes", comment: trimmed },
              {
                onSuccess: () => {
                  closeDialog();
                  setReviewDeciding(null);
                  if (inReview) return;
                  toast.success("Changes requested.");
                },
                onError: (error) => {
                  setReviewDeciding(null);
                  fail(error);
                },
              },
            );
          }}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor={commentId}>What should the builder change?</Label>
            <Textarea
              id={commentId}
              name="comment"
              value={comment}
              aria-required="true"
              onChange={(event) => {
                setEdited(true);
                setComment(event.target.value);
                if (
                  changesError === reasonLimitCopy &&
                  !reasonTooLong(event.target.value)
                ) {
                  setChangesError(null);
                }
                persistChanges({
                  comment: event.target.value,
                  edited: true,
                  open: true,
                });
              }}
            />
          </div>
          {changesError ? (
            <p role="alert" className="text-sm text-destructive">
              {changesError}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={closeDialog}>
              Cancel
            </Button>
            <Button type="submit" disabled={trimmed === "" || pending}>
              Request changes
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function SendBackDialog({
  item,
  open,
  onOpenChange,
  prefillReason = "",
}: {
  item: Item;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  prefillReason?: string;
}) {
  const stations = useItemStations(item);
  const review = useReviewItem(item.id);
  const reviewView = useReviewView();
  const drafts = useReviewDrafts(item.id);
  const saved = drafts.draft;
  const inReview = Boolean(
    reviewView?.inReviewView &&
      reviewView.entry?.itemId === item.id &&
      reviewView.entry.result === "open",
  );
  const config = useStationConfig(item.stationId ?? null);
  const [reason, setReason] = useState(
    saved?.sendBackReason || prefillReason || "",
  );
  const [targetId, setTargetId] = useState(saved?.sendBackTarget ?? "");
  const [sendError, setSendError] = useState<string | null>(null);
  const returnId = useId();
  const whyId = useId();
  const pending = review.isPending;
  const sending = pending && review.variables?.decision === "send_back";
  const trimmedReason = reason.trim();
  const targets = earlierTargets(
    stations.stationsReady ? stations.lineStations : [],
    item.stationId ?? "",
    config.isSuccess ? config.data.sendBack : null,
  );
  const selected =
    targets.find((station) => station.id === targetId) ?? targets[0] ?? null;

  useEffect(() => {
    if (!open) return;
    setTargetId((current) => current || targets[0]?.id || "");
    setReason((current) =>
      current.trim() === "" && prefillReason !== "" ? prefillReason : current,
    );
  }, [open, prefillReason, targets]);

  useEffect(() => {
    if (!open) return;
    if (reasonTooLong(reason)) {
      setSendError(reasonLimitCopy);
      return;
    }
    setSendError((current) => (current === reasonLimitCopy ? null : current));
  }, [open, reason]);

  function closeSend() {
    setReason("");
    setTargetId("");
    setSendError(null);
    drafts.save({
      sendBackReason: "",
      sendBackTarget: "",
      sendBackOpen: false,
    });
    onOpenChange(false);
  }

  function failSend(error: unknown) {
    const text = sendBackFailure(error);
    if (text == null) return;
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "not_reviewable"
    ) {
      toast.error(text);
      closeSend();
      if (inReview) reviewView?.markCurrentNotReviewable();
      return;
    }
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "send_back_not_allowed"
    ) {
      void stations.stationsQuery.refetch();
      void config.refetch();
    }
    setSendError(text);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) closeSend();
        else {
          if (!drafts.active) {
            setTargetId(targets[0]?.id ?? "");
            setReason(prefillReason);
          } else if ((saved?.sendBackReason ?? reason).trim() === "") {
            setReason(prefillReason);
            drafts.save({
              sendBackReason: prefillReason,
              sendBackOpen: true,
            });
          }
          setSendError(null);
          drafts.save({ sendBackOpen: true });
          onOpenChange(true);
        }
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Send back to an earlier station</DialogTitle>
          <DialogDescription className="sr-only">
            Choose an earlier station and a reason.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (trimmedReason === "" || pending || !selected) return;
            if (reasonTooLong(reason)) {
              setSendError(reasonLimitCopy);
              return;
            }
            setSendError(null);
            const target = selected;
            if (inReview) setReviewDeciding(item.id);
            drafts.save({
              sendBackOpen: false,
              sendBackReason: "",
              sendBackTarget: "",
            });
            review.mutate(
              {
                decision: "send_back",
                targetStationId: target.id,
                comment: trimmedReason,
              },
              {
                onSuccess: () => {
                  closeSend();
                  setReviewDeciding(null);
                  if (inReview) return;
                  toast.success(`Sent back to ${target.name}.`);
                },
                onError: (error) => {
                  setReviewDeciding(null);
                  failSend(error);
                },
              },
            );
          }}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor={returnId}>Return to</Label>
            <select
              id={returnId}
              className="h-8 max-w-full min-w-0 rounded-lg border border-input bg-transparent px-2 text-sm"
              value={selected?.id ?? ""}
              onChange={(event) => {
                setTargetId(event.target.value);
                drafts.save({
                  sendBackTarget: event.target.value,
                  sendBackOpen: true,
                });
              }}
            >
              {targets.map((station) => (
                <option key={station.id} value={station.id}>
                  {station.name}
                </option>
              ))}
            </select>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={whyId}>Why?</Label>
            <Textarea
              id={whyId}
              name="reason"
              value={reason}
              aria-required="true"
              onChange={(event) => {
                setReason(event.target.value);
                if (
                  sendError === reasonLimitCopy &&
                  !reasonTooLong(event.target.value)
                ) {
                  setSendError(null);
                }
                drafts.save({
                  sendBackReason: event.target.value,
                  sendBackOpen: true,
                });
              }}
            />
          </div>
          {selected ? (
            <p className="text-sm text-muted-foreground">
              {`The artifacts at ${selected.name} and later become outdated.`}
            </p>
          ) : null}
          {sendError ? (
            <p role="alert" className="text-sm text-destructive">
              {sendError}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={closeSend}>
              Cancel
            </Button>
            <Button
              type="submit"
              disabled={trimmedReason === "" || pending || !selected}
            >
              {sending ? "Sending back..." : "Send back"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function useSendBackTargets(item: Item, enabled: boolean) {
  const stations = useItemStations(item);
  const config = useStationConfig(enabled ? (item.stationId ?? null) : null);
  const targets = earlierTargets(
    stations.stationsReady ? stations.lineStations : [],
    item.stationId ?? "",
    config.isSuccess ? config.data.sendBack : null,
  );
  return {
    ready: stations.stationsReady && config.isSuccess,
    targets,
    show:
      enabled &&
      stations.stationsReady &&
      config.isSuccess &&
      targets.length > 0,
  };
}
