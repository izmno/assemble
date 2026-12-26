import { useId, useState } from "react";
import { MarkdownField } from "@/components/markdown-view";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useSubmitArtifact } from "@/lib/api/artifacts";
import type { Item } from "@/lib/api/types";

export function artifactSubmitReason(
  item: Item,
  allowInbox: boolean,
): string | null {
  if (item.status === "rejected") return "This item is rejected.";
  if (item.stationId == null) {
    if (allowInbox && (item.status == null || item.status === "in_progress")) {
      return null;
    }
    return "This item is in the Inbox.";
  }
  if (item.status === "awaiting_review") return "This item is awaiting review.";
  if (item.status === "done") return "This item is done.";
  return null;
}

export function SubmitArtifactDialog({
  item,
  hasVersion,
  allowInbox = false,
  buttonLabel,
  hideTrigger = false,
  open: openProp,
  onOpenChange,
}: {
  item: Item;
  hasVersion: boolean;
  allowInbox?: boolean;
  buttonLabel?: string;
  hideTrigger?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const submit = useSubmitArtifact(item.id);
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const open = openProp ?? uncontrolledOpen;
  const [content, setContent] = useState("");
  const [note, setNote] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const contentId = useId();
  const noteId = useId();
  const reasonId = useId();
  const reason = artifactSubmitReason(item, allowInbox);
  const title = hasVersion ? "Submit new version" : "Submit artifact";
  const label = buttonLabel ?? title;
  const contentMissing = content.trim() === "";

  function reset() {
    setContent("");
    setNote("");
    setFormError(null);
    submit.reset();
  }

  function handleOpenChange(next: boolean) {
    if (!next) reset();
    if (openProp === undefined) setUncontrolledOpen(next);
    onOpenChange?.(next);
  }

  const opener = (
    <Button
      type="button"
      disabled={reason !== null}
      aria-describedby={reason ? reasonId : undefined}
      onClick={() => handleOpenChange(true)}
    >
      {label}
    </Button>
  );

  return (
    <>
      {hideTrigger ? null : reason ? (
        <span title={reason} className="inline-flex">
          {opener}
          <span id={reasonId} className="sr-only">
            {reason}
          </span>
        </span>
      ) : (
        opener
      )}
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription className="sr-only">
              Content is required. Note is optional.
            </DialogDescription>
          </DialogHeader>
          <form
            className="mt-4 flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (contentMissing || submit.isPending) return;
              setFormError(null);
              submit.mutate(
                {
                  content,
                  note: note.trim() === "" ? null : note,
                },
                {
                  onSuccess: () => handleOpenChange(false),
                  onError: (error) => {
                    setFormError(
                      error instanceof Error
                        ? error.message
                        : "Could not submit the artifact. Check your connection and try again.",
                    );
                  },
                },
              );
            }}
          >
            <MarkdownField
              id={contentId}
              name="content"
              label="Content"
              required
              value={content}
              onChange={setContent}
            />
            <div className="flex flex-col gap-2">
              <Label htmlFor={noteId}>Note</Label>
              <Input
                id={noteId}
                name="note"
                value={note}
                onChange={(event) => setNote(event.target.value)}
              />
            </div>
            {formError ? (
              <p role="alert" className="text-sm text-destructive">
                {formError}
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
                disabled={contentMissing || submit.isPending}
              >
                Submit
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  );
}
