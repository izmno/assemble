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
import { useStationConfig, useStations } from "@/lib/api/stations";
import type { Item, Station, StationConfig } from "@/lib/api/types";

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

function earlierTargets(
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
  const [sendOpen, setSendOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [targetId, setTargetId] = useState("");
  const [sendError, setSendError] = useState<string | null>(null);
  const headingId = useId();
  const commentId = useId();
  const reasonId = useId();
  const blockingId = useId();
  const returnId = useId();
  const whyId = useId();
  const visible = item.status === "awaiting_review" && item.stationId != null;
  const config = useStationConfig(visible ? (item.stationId ?? null) : null);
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
  const sending = pending && review.variables?.decision === "send_back";
  const trimmed = comment.trim();
  const trimmedReason = reason.trim();
  const targets = earlierTargets(
    stations.isSuccess ? stations.data.stations : [],
    item.stationId ?? "",
    config.isSuccess ? config.data.sendBack : null,
  );
  const showSendBack =
    stations.isSuccess && config.isSuccess && targets.length > 0;
  const selected =
    targets.find((station) => station.id === targetId) ?? targets[0] ?? null;

  function closeDialog() {
    setComment("");
    setEdited(false);
    setChangesError(null);
    setOpen(false);
  }

  function closeSend() {
    setReason("");
    setTargetId("");
    setSendError(null);
    setSendOpen(false);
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
      return;
    }
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "send_back_not_allowed"
    ) {
      void stations.refetch();
      void config.refetch();
    }
    setSendError(text);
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
        {showSendBack ? (
          <Button
            type="button"
            variant="outline"
            disabled={pending}
            onClick={() => {
              setTargetId(targets[0]?.id ?? "");
              setReason("");
              setSendError(null);
              setSendOpen(true);
            }}
          >
            Send back...
          </Button>
        ) : null}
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
      <Dialog
        open={sendOpen}
        onOpenChange={(next) => {
          if (!next) closeSend();
          else setSendOpen(true);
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
              setSendError(null);
              const target = selected;
              review.mutate(
                {
                  decision: "send_back",
                  targetStationId: target.id,
                  comment: trimmedReason,
                },
                {
                  onSuccess: () => {
                    toast.success(`Sent back to ${target.name}.`);
                    closeSend();
                  },
                  onError: (error) => failSend(error),
                },
              );
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor={returnId}>Return to</Label>
              <select
                id={returnId}
                className="h-8 rounded-lg border border-input bg-transparent px-2 text-sm"
                value={selected?.id ?? ""}
                onChange={(event) => setTargetId(event.target.value)}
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
                maxLength={2000}
                onChange={(event) => setReason(event.target.value)}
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
    </section>
  );
}
