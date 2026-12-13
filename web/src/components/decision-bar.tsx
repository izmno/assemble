import { useId, useState } from "react";
import { toast } from "sonner";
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
import { useStations } from "@/lib/api/stations";
import type { Item, Station } from "@/lib/api/types";

const blockingFallback =
  "A blocking inspector finding stops approval. Request changes instead.";

function decisionError(error: unknown): string | null {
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

function approveCopy(stations: Station[] | undefined, stationId: string) {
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

export function DecisionBar({
  item,
  blocking = false,
  findingsPrefill = "",
}: {
  item: Item;
  blocking?: boolean;
  findingsPrefill?: string;
}) {
  const stations = useStations();
  const messages = useMessages(item.id, stationKey(item));
  const review = useReviewItem(item.id);
  const [open, setOpen] = useState(false);
  const [comment, setComment] = useState("");
  const [edited, setEdited] = useState(false);
  const [approveError, setApproveError] = useState<string | null>(null);
  const [changesError, setChangesError] = useState<string | null>(null);
  const headingId = useId();
  const commentId = useId();
  const reasonId = useId();
  const blockingId = useId();
  const visible = item.status === "awaiting_review" && item.stationId != null;
  // An untouched field picks up findings, including ones that arrive after open.
  if (visible && open && !edited && comment !== findingsPrefill) {
    setComment(findingsPrefill);
  }
  const copy = approveCopy(
    stations.isSuccess ? stations.data.stations : undefined,
    item.stationId ?? "",
  );
  const openQuestion =
    messages.isSuccess &&
    messages.data.messages.some(
      (message) => message.kind === "question" && !message.resolved,
    );
  const describedBy =
    [openQuestion ? reasonId : undefined, blocking ? blockingId : undefined]
      .filter((id): id is string => id != null)
      .join(" ") || undefined;
  const pending = review.isPending;
  const approving = pending && review.variables?.decision === "approve";
  const trimmed = comment.trim();

  function closeDialog() {
    setComment("");
    setEdited(false);
    setChangesError(null);
    setOpen(false);
  }

  function fail(error: unknown, where: "approve" | "changes") {
    const text = decisionError(error);
    if (text == null) return;
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "not_reviewable"
    ) {
      toast.error(text);
      closeDialog();
      setApproveError(null);
      return;
    }
    if (where === "approve") setApproveError(text);
    else setChangesError(text);
  }

  if (!visible) return null;

  return (
    <section
      aria-labelledby={headingId}
      className="flex flex-col gap-3 border-t border-border pt-4"
    >
      <h2 id={headingId} className="text-sm font-medium">
        Your review
      </h2>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={pending}
          onClick={() => {
            if (!edited) setComment(findingsPrefill);
            setOpen(true);
          }}
        >
          Request changes
        </Button>
        <Button
          type="button"
          disabled={pending || messages.isPending || openQuestion || blocking}
          aria-describedby={describedBy}
          onClick={() => {
            setApproveError(null);
            review.mutate(
              { decision: "approve" },
              {
                onSuccess: () => toast.success(copy.toast),
                onError: (error) => fail(error, "approve"),
              },
            );
          }}
        >
          {approving ? "Approving…" : copy.label}
        </Button>
        {openQuestion ? (
          <span id={reasonId} className="text-sm text-muted-foreground">
            Answer the open question first
          </span>
        ) : null}
        {blocking ? (
          <span id={blockingId} className="text-sm text-muted-foreground">
            Blocking inspector findings: request changes or send back
          </span>
        ) : null}
      </div>
      {approveError ? (
        <p role="alert" className="text-sm text-destructive">
          {approveError}
        </p>
      ) : null}
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!next) closeDialog();
          else setOpen(true);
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
              setChangesError(null);
              review.mutate(
                { decision: "request_changes", comment: trimmed },
                {
                  onSuccess: () => {
                    toast.success("Changes requested.");
                    closeDialog();
                  },
                  onError: (error) => fail(error, "changes"),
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
                maxLength={2000}
                onChange={(event) => {
                  setEdited(true);
                  setComment(event.target.value);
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
    </section>
  );
}
