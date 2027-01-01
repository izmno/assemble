import { useId, useState } from "react";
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
import { ApiError } from "@/lib/api/errors";
import { useCreateLine, useUpdateLine } from "@/lib/api/lines";
import type { Line } from "@/lib/api/types";

export const lineNameLimit = 64;
export const lineCap = 20;

function codePointCount(value: string): number {
  return Array.from(value).length;
}

export function LineDialog({
  open,
  line,
  lineCount,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  line?: Line;
  lineCount: number;
  onOpenChange: (open: boolean) => void;
  onCreated?: (line: Line) => void;
}) {
  const renaming = line !== undefined;
  const create = useCreateLine();
  const update = useUpdateLine();
  const nameId = useId();
  const nameErrorId = useId();
  const noteId = useId();
  const formErrorId = useId();
  const [name, setName] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const resetKey = `${open}:${line?.id ?? ""}`;
  const [seen, setSeen] = useState(resetKey);

  if (seen !== resetKey) {
    setSeen(resetKey);
    setName(line?.name ?? "");
    setFormError(null);
  }

  const trimmedName = name.trim();
  const nameOver = codePointCount(trimmedName) > lineNameLimit;
  const pending = renaming ? update.isPending : create.isPending;
  const submitDisabled = trimmedName === "" || nameOver || pending;

  function noteError(error: unknown) {
    if (error instanceof ApiError && error.code === "name_taken") {
      setFormError("A line with this name already exists.");
      return;
    }
    if (
      !renaming &&
      lineCount >= lineCap &&
      error instanceof ApiError &&
      error.status === 400
    ) {
      setFormError("20 lines is the maximum.");
      return;
    }
    if (error instanceof ApiError && error.message) {
      setFormError(error.message);
      return;
    }
    setFormError(
      renaming ? "Could not save the line." : "Could not add the line.",
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending && !next) return;
        onOpenChange(next);
      }}
    >
      <DialogContent
        className="max-w-[min(100%-2rem,32rem)] overflow-x-hidden"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          document.getElementById("line-actions")?.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>
            {renaming ? "Rename this line" : "Add a line"}
          </DialogTitle>
          <DialogDescription className="sr-only">
            {renaming
              ? "Change the name of this line."
              : "Name is required. A new line does nothing until a project uses it."}
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex min-w-0 flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (submitDisabled) return;
            setFormError(null);
            if (line) {
              if (trimmedName === line.name) {
                onOpenChange(false);
                return;
              }
              update.mutate(
                { lineId: line.id, input: { name: trimmedName } },
                {
                  onSuccess: () => onOpenChange(false),
                  onError: noteError,
                },
              );
              return;
            }
            create.mutate(
              { name: trimmedName },
              {
                onSuccess: (created) => {
                  onCreated?.(created);
                  onOpenChange(false);
                },
                onError: noteError,
              },
            );
          }}
        >
          <div className="flex min-w-0 flex-col gap-2">
            <div className="flex items-center gap-1">
              <Label htmlFor={nameId}>Name</Label>
              <span aria-hidden="true" className="text-destructive">
                *
              </span>
            </div>
            <Input
              id={nameId}
              name="name"
              value={name}
              aria-required="true"
              aria-invalid={nameOver || formError ? true : undefined}
              aria-describedby={
                [
                  renaming ? null : noteId,
                  nameOver ? nameErrorId : null,
                  formError ? formErrorId : null,
                ]
                  .filter(Boolean)
                  .join(" ") || undefined
              }
              autoComplete="off"
              onChange={(event) => setName(event.target.value)}
            />
            {renaming ? null : (
              <p
                id={noteId}
                className="text-sm leading-6 break-words text-muted-foreground [overflow-wrap:anywhere]"
              >
                Choose this line for a project to send its items here.
              </p>
            )}
            {nameOver ? (
              <p
                id={nameErrorId}
                role="alert"
                className="text-sm break-words text-destructive [overflow-wrap:anywhere]"
              >
                Name must be 64 characters or fewer.
              </p>
            ) : null}
          </div>
          {formError ? (
            <p
              id={formErrorId}
              role="alert"
              className="text-sm break-words text-destructive [overflow-wrap:anywhere]"
            >
              {formError}
            </p>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={submitDisabled}>
              {renaming ? "Save" : "Add line"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
