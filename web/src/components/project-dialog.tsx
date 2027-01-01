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
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api/errors";
import { useLines } from "@/lib/api/lines";
import { useCreateProject, useUpdateProject } from "@/lib/api/projects";
import { useAllStations } from "@/lib/api/stations";
import type { Project } from "@/lib/api/types";
import { displayedProjectLine, stationCountOnLine } from "@/lib/project-line";

export const projectNameLimit = 64;
export const projectDescriptionLimit = 500;
export const projectCap = 100;

export const projectLineHelp =
  "New items and items in the Inbox use this line. Work in progress finishes on its current line.";
export const emptyLineNotice =
  "This line has no stations yet. Items wait in the Inbox until you add one.";

function codePointCount(value: string): number {
  return Array.from(value).length;
}

export function ProjectDialog({
  open,
  project,
  projectCount,
  restoreFocusId,
  onOpenChange,
}: {
  open: boolean;
  project?: Project;
  projectCount: number;
  restoreFocusId?: string;
  onOpenChange: (open: boolean) => void;
}) {
  const editing = project !== undefined;
  const create = useCreateProject();
  const update = useUpdateProject();
  const linesQuery = useLines();
  const nameId = useId();
  const descriptionId = useId();
  const lineSelectId = useId();
  const lineHelpId = useId();
  const emptyLineId = useId();
  const linesErrorId = useId();
  const nameErrorId = useId();
  const descriptionErrorId = useId();
  const capErrorId = useId();
  const formErrorId = useId();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [chosenLineId, setChosenLineId] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [focusAfterError, setFocusAfterError] = useState<
    "name" | "error" | null
  >(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const formErrorRef = useRef<HTMLParagraphElement>(null);
  const resetKey = `${open}:${project?.id ?? ""}`;
  const [seen, setSeen] = useState(resetKey);

  if (seen !== resetKey) {
    setSeen(resetKey);
    setName(project?.name ?? "");
    setDescription(project?.description ?? "");
    setChosenLineId(null);
    setFormError(null);
    setFocusAfterError(null);
  }

  useEffect(() => {
    if (!focusAfterError) return;
    if (focusAfterError === "name") {
      nameRef.current?.focus();
    } else {
      formErrorRef.current?.focus();
    }
    setFocusAfterError(null);
  }, [focusAfterError]);

  const lineRows = linesQuery.data?.lines ?? [];
  const showLine = linesQuery.isSuccess && lineRows.length > 1;
  const stationsQuery = useAllStations(open && showLine);
  const defaultLine = displayedProjectLine(project, lineRows);
  const selectedLineId = chosenLineId ?? defaultLine?.id ?? "";
  const firstLineId = lineRows[0]?.id;
  const selectedHasNoStations =
    showLine &&
    stationsQuery.isSuccess &&
    selectedLineId !== "" &&
    stationCountOnLine(
      stationsQuery.data.stations,
      selectedLineId,
      firstLineId,
    ) === 0;

  const trimmedName = name.trim();
  const trimmedDescription = description.trim();
  const nameOver = codePointCount(trimmedName) > projectNameLimit;
  const descriptionOver =
    codePointCount(trimmedDescription) > projectDescriptionLimit;
  const atCap = !editing && projectCount >= projectCap;
  const pending = editing ? update.isPending : create.isPending;
  const submitDisabled =
    trimmedName === "" || nameOver || descriptionOver || atCap || pending;

  function payload() {
    return {
      name: trimmedName,
      description: trimmedDescription === "" ? null : trimmedDescription,
      ...(showLine && selectedLineId ? { lineId: selectedLineId } : {}),
    };
  }

  function noteError(error: unknown) {
    if (error instanceof ApiError && error.code === "name_taken") {
      setFormError("A project with this name already exists.");
      setFocusAfterError("name");
      return;
    }
    if (error instanceof ApiError && error.status === 400 && error.message) {
      setFormError(error.message);
      setFocusAfterError("error");
      return;
    }
    setFormError("Could not save the project.");
    setFocusAfterError("error");
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-w-[min(100%-2rem,32rem)] overflow-x-hidden"
        onCloseAutoFocus={(event) => {
          if (!restoreFocusId) return;
          const target = document.getElementById(restoreFocusId);
          if (!target) return;
          event.preventDefault();
          target.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>{editing ? "Edit project" : "Add project"}</DialogTitle>
          <DialogDescription className="sr-only">
            Name is required. Description is optional.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex min-w-0 flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (submitDisabled) return;
            setFormError(null);
            const body = payload();
            if (project) {
              update.mutate(
                { projectId: project.id, input: body },
                {
                  onSuccess: () => onOpenChange(false),
                  onError: noteError,
                },
              );
              return;
            }
            create.mutate(body, {
              onSuccess: () => onOpenChange(false),
              onError: noteError,
            });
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
              ref={nameRef}
              id={nameId}
              name="name"
              value={name}
              aria-required="true"
              aria-invalid={
                nameOver ||
                formError === "A project with this name already exists."
                  ? true
                  : undefined
              }
              aria-describedby={
                [
                  nameOver ? nameErrorId : null,
                  formError === "A project with this name already exists."
                    ? formErrorId
                    : null,
                ]
                  .filter(Boolean)
                  .join(" ") || undefined
              }
              autoComplete="off"
              onChange={(event) => setName(event.target.value)}
            />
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
          <div className="flex min-w-0 flex-col gap-2">
            <Label htmlFor={descriptionId}>Description</Label>
            <Textarea
              id={descriptionId}
              name="description"
              value={description}
              aria-invalid={descriptionOver ? true : undefined}
              aria-describedby={
                descriptionOver ? descriptionErrorId : undefined
              }
              onChange={(event) => setDescription(event.target.value)}
            />
            {descriptionOver ? (
              <p
                id={descriptionErrorId}
                role="alert"
                className="text-sm break-words text-destructive [overflow-wrap:anywhere]"
              >
                Description must be 500 characters or fewer.
              </p>
            ) : null}
          </div>
          {showLine ? (
            <div className="flex min-w-0 flex-col gap-2">
              <Label htmlFor={lineSelectId}>Line</Label>
              <select
                id={lineSelectId}
                name="line"
                className="h-auto min-h-8 w-full max-w-full min-w-0 rounded-lg border border-input bg-transparent px-2.5 py-1 text-sm"
                value={selectedLineId}
                aria-describedby={
                  [lineHelpId, selectedHasNoStations ? emptyLineId : null]
                    .filter(Boolean)
                    .join(" ") || undefined
                }
                onChange={(event) => setChosenLineId(event.target.value)}
              >
                {lineRows.map((line) => (
                  <option key={line.id} value={line.id}>
                    {line.name}
                  </option>
                ))}
              </select>
              <p
                id={lineHelpId}
                className="text-sm leading-6 break-words text-muted-foreground [overflow-wrap:anywhere]"
              >
                {projectLineHelp}
              </p>
              {selectedHasNoStations ? (
                <p
                  id={emptyLineId}
                  className="text-sm leading-6 break-words text-muted-foreground [overflow-wrap:anywhere]"
                >
                  {emptyLineNotice}
                </p>
              ) : null}
            </div>
          ) : null}
          {linesQuery.isError ? (
            <p
              id={linesErrorId}
              role="status"
              className="text-sm break-words text-muted-foreground [overflow-wrap:anywhere]"
            >
              {editing
                ? "Could not load lines. This project's line stays as it is."
                : "Could not load lines."}
            </p>
          ) : null}
          {atCap ? (
            <p
              id={capErrorId}
              role="alert"
              className="text-sm text-destructive"
            >
              100 projects is the maximum.
            </p>
          ) : null}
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
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={submitDisabled}>
              {editing ? "Save changes" : "Add project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
