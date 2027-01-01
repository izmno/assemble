import { useEffect, useId, useRef, useState } from "react";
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
import { useCreateLine, useLines, useUpdateLine } from "@/lib/api/lines";
import { useAllStations } from "@/lib/api/stations";
import type { Line } from "@/lib/api/types";
import { stationCountOnLine } from "@/lib/project-line";

export const lineNameLimit = 64;
export const lineCap = 20;

type StartWith = "none" | "copy";

function codePointCount(value: string): number {
  return Array.from(value).length;
}

export function copyStationsHelp(count: number): string {
  if (count === 1) {
    return "1 station with its settings and agents. Items are not copied.";
  }
  return `${count} stations with their settings and agents. Items are not copied.`;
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
  const linesQuery = useLines();
  const stationsQuery = useAllStations(open && !renaming);
  const nameId = useId();
  const nameErrorId = useId();
  const noteId = useId();
  const formErrorId = useId();
  const startWithName = useId();
  const copyFromId = useId();
  const copyHelpId = useId();
  const [name, setName] = useState("");
  const [startWith, setStartWith] = useState<StartWith>("none");
  const [sourceLineId, setSourceLineId] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [focusError, setFocusError] = useState(false);
  const formErrorRef = useRef<HTMLParagraphElement>(null);
  const resetKey = `${open}:${line?.id ?? ""}`;
  const [seen, setSeen] = useState(resetKey);

  if (seen !== resetKey) {
    setSeen(resetKey);
    setName(line?.name ?? "");
    setStartWith("none");
    setSourceLineId("");
    setFormError(null);
    setFocusError(false);
  }

  useEffect(() => {
    if (!focusError) return;
    formErrorRef.current?.focus();
    setFocusError(false);
  }, [focusError]);

  const lineRows = linesQuery.data?.lines ?? [];
  const firstLineId = lineRows[0]?.id ?? "";
  const selectedSourceId = sourceLineId || firstLineId;
  const copying = !renaming && startWith === "copy";
  const sourceCount =
    copying && stationsQuery.isSuccess && selectedSourceId
      ? stationCountOnLine(
          stationsQuery.data.stations,
          selectedSourceId,
          firstLineId,
        )
      : null;

  const trimmedName = name.trim();
  const nameOver = codePointCount(trimmedName) > lineNameLimit;
  const pending = renaming ? update.isPending : create.isPending;
  const copyReady =
    !copying ||
    (Boolean(selectedSourceId) &&
      lineRows.some((row) => row.id === selectedSourceId) &&
      stationsQuery.isSuccess);
  const submitDisabled =
    trimmedName === "" || nameOver || pending || !copyReady;

  function noteError(error: unknown) {
    if (error instanceof ApiError && error.code === "name_taken") {
      setFormError("A line with this name already exists.");
      setFocusError(true);
      return;
    }
    if (
      !renaming &&
      lineCount >= lineCap &&
      error instanceof ApiError &&
      error.status === 400
    ) {
      setFormError("20 lines is the maximum.");
      setFocusError(true);
      return;
    }
    if (error instanceof ApiError && error.message) {
      setFormError(error.message);
      setFocusError(true);
      return;
    }
    setFormError(
      renaming ? "Could not save the line." : "Could not add the line.",
    );
    setFocusError(true);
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
              copying
                ? { name: trimmedName, copyFrom: selectedSourceId }
                : { name: trimmedName },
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
          {renaming ? null : (
            <fieldset className="flex min-w-0 flex-col gap-2">
              <legend className="text-sm leading-none font-medium">
                Start with
              </legend>
              <label className="flex min-w-0 items-center gap-2 text-sm">
                <input
                  type="radio"
                  name={startWithName}
                  value="none"
                  checked={startWith === "none"}
                  disabled={pending}
                  onChange={() => setStartWith("none")}
                />
                No stations
              </label>
              <div className="flex min-w-0 flex-col gap-2">
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name={startWithName}
                      value="copy"
                      checked={startWith === "copy"}
                      disabled={pending}
                      onChange={() => {
                        setStartWith("copy");
                        if (!sourceLineId && firstLineId) {
                          setSourceLineId(firstLineId);
                        }
                      }}
                    />
                    A copy of
                  </label>
                  <select
                    id={copyFromId}
                    name="copyFrom"
                    aria-label="Line to copy"
                    className="h-auto min-h-8 min-w-0 max-w-full flex-1 rounded-lg border border-input bg-transparent px-2.5 py-1 text-sm break-words [overflow-wrap:anywhere] disabled:cursor-not-allowed disabled:opacity-50"
                    value={selectedSourceId}
                    disabled={!copying || pending || lineRows.length === 0}
                    aria-describedby={
                      copying && sourceCount !== null ? copyHelpId : undefined
                    }
                    onChange={(event) => setSourceLineId(event.target.value)}
                  >
                    {lineRows.map((row) => (
                      <option key={row.id} value={row.id}>
                        {row.name}
                      </option>
                    ))}
                  </select>
                </div>
                {copying && sourceCount !== null ? (
                  <p
                    id={copyHelpId}
                    className="text-sm leading-6 break-words text-muted-foreground [overflow-wrap:anywhere]"
                  >
                    {copyStationsHelp(sourceCount)}
                  </p>
                ) : null}
              </div>
            </fieldset>
          )}
          {formError ? (
            <p
              ref={formErrorRef}
              id={formErrorId}
              role="alert"
              tabIndex={-1}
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
