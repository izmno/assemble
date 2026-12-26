import { useId, useRef, useState } from "react";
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
import { useRejectItem } from "@/lib/api/item-actions";
import { setReviewDeciding } from "@/lib/review-session";

const maxReason = 2000;

function reasonLength(value: string): number {
  return Array.from(value.trim()).length;
}

export function RejectItemDialog({
  itemId,
  open,
  onOpenChange,
}: {
  itemId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const reject = useRejectItem(itemId);
  const reviewView = useReviewView();
  const drafts = useReviewDrafts(itemId);
  const inReview = Boolean(
    reviewView?.inReviewView &&
      reviewView.entry?.itemId === itemId &&
      reviewView.entry.result === "open",
  );
  const reasonId = useId();
  const reasonRef = useRef<HTMLTextAreaElement>(null);
  const [reason, setReason] = useState(drafts.draft?.rejectReason ?? "");
  const [message, setMessage] = useState<string | null>(null);
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    if (open && !drafts.active) {
      setReason("");
      setMessage(null);
    }
  }
  const length = reasonLength(reason);
  const tooLong = length > maxReason;
  const ready = length >= 1 && !tooLong;

  function handleOpenChange(next: boolean) {
    if (!next) {
      setReason("");
      setMessage(null);
      drafts.save({ rejectReason: "", rejectOpen: false });
    }
    onOpenChange(next);
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        onOpenAutoFocus={(event) => {
          event.preventDefault();
          reasonRef.current?.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>Reject item</DialogTitle>
          <DialogDescription className="sr-only">
            A reason is required.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (!ready || reject.isPending) return;
            setMessage(null);
            if (inReview) setReviewDeciding(itemId);
            drafts.save({ rejectOpen: false, rejectReason: "" });
            reject.mutate(reason.trim(), {
              onSuccess: () => {
                handleOpenChange(false);
                setReviewDeciding(null);
              },
              onError: (error) => {
                setReviewDeciding(null);
                if (
                  error instanceof ApiError &&
                  error.status === 409 &&
                  error.code === "not_reviewable"
                ) {
                  if (inReview) reviewView?.markCurrentNotReviewable();
                }
                setMessage(
                  error instanceof Error
                    ? error.message
                    : "Could not reject the item.",
                );
              },
            });
          }}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor={reasonId}>Reason</Label>
            <Textarea
              ref={reasonRef}
              id={reasonId}
              name="reason"
              value={reason}
              aria-required="true"
              aria-invalid={tooLong || undefined}
              onChange={(event) => {
                setReason(event.target.value);
                drafts.save({
                  rejectReason: event.target.value,
                  rejectOpen: true,
                });
              }}
            />
          </div>
          {tooLong ? (
            <p role="alert" className="text-sm text-destructive">
              Reason must be at most 2,000 characters.
            </p>
          ) : null}
          {message ? (
            <p role="alert" className="text-sm text-destructive">
              {message}
            </p>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => handleOpenChange(false)}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant="destructive"
              disabled={!ready || reject.isPending}
            >
              Reject
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
