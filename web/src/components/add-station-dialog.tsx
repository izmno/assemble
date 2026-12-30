import { useQueryClient } from "@tanstack/react-query";
import { Dialog } from "radix-ui";
import { useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api/errors";
import {
  stationsQueryKey,
  type UpdateStationInput,
  useCreateStation,
  useUpdateStation,
} from "@/lib/api/stations";
import type { Station } from "@/lib/api/types";

const wipErrorText = "Use a whole number from 1 to 99, or leave it empty.";

function readWip(value: string): number | null | undefined {
  const trimmed = value.trim();
  if (trimmed === "") return null;
  if (!/^[0-9]+$/.test(trimmed)) return undefined;
  const limit = Number(trimmed);
  if (limit < 1 || limit > 99) return undefined;
  return limit;
}

export function AddStationDialog({
  open,
  position,
  stationCount,
  station,
  lineId,
  restoreFocus = true,
  onOpenChange,
  onCreated,
  onUpdated,
  onRestoreFocus,
}: {
  open: boolean;
  position: number;
  stationCount: number;
  station?: Station;
  lineId?: string;
  restoreFocus?: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated?: (station: Station) => void;
  onUpdated?: (station: Station) => void;
  onRestoreFocus?: () => void;
}) {
  const nameId = useId();
  const artifactId = useId();
  const positionId = useId();
  const wipId = useId();
  const nameErrorId = useId();
  const wipErrorId = useId();
  const formErrorId = useId();
  const queryClient = useQueryClient();
  const create = useCreateStation();
  const update = useUpdateStation();
  const [name, setName] = useState("");
  const [artifact, setArtifact] = useState("");
  const [selected, setSelected] = useState(position);
  const [wip, setWip] = useState("");
  const [nameError, setNameError] = useState<string | null>(null);
  const [wipError, setWipError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const resetKey = `${open}:${station?.id ?? ""}:${position}`;
  const [seen, setSeen] = useState(resetKey);
  const editing = station !== undefined;
  const end = editing ? stationCount : stationCount + 1;
  const pending = editing ? update.isPending : create.isPending;

  if (seen !== resetKey) {
    setSeen(resetKey);
    setName(station?.name ?? "");
    setArtifact(station?.artifact ?? "");
    setSelected(station ? station.position : position);
    setWip(station?.wipLimit == null ? "" : String(station.wipLimit));
    setNameError(null);
    setWipError(null);
    setFormError(null);
  }

  function submitLabel() {
    if (editing) return pending ? "Saving…" : "Save";
    return pending ? "Adding…" : "Add";
  }

  function noteError(error: unknown, fallback: string) {
    if (error instanceof ApiError && error.code === "name_taken") {
      setNameError("A station with this name already exists.");
      return;
    }
    if (
      error instanceof ApiError &&
      error.status === 404 &&
      error.code === "not_found"
    ) {
      toast.error("That station no longer exists.");
      void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
      void queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === "stations" && query.queryKey[1] === "of-line",
      });
      onOpenChange(false);
      return;
    }
    setFormError(error instanceof Error ? error.message : fallback);
  }

  function saveEdit(current: Station, limit: number | null) {
    const input: UpdateStationInput = {};
    if (name !== current.name) input.name = name;
    if (artifact !== current.artifact) input.artifact = artifact;
    if (selected !== current.position) input.position = selected;
    if (limit !== (current.wipLimit ?? null)) input.wipLimit = limit;
    if (Object.keys(input).length === 0) {
      onUpdated?.(current);
      onOpenChange(false);
      return;
    }
    update.mutate(
      { id: current.id, input },
      {
        onSuccess: (saved) => {
          onUpdated?.(saved);
          onOpenChange(false);
        },
        onError: (error) => noteError(error, "Could not save the station."),
      },
    );
  }

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-foreground/20" />
        <Dialog.Content
          className="fixed top-1/2 left-1/2 z-50 w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 text-popover-foreground shadow-lg ring-1 ring-foreground/10"
          aria-describedby={undefined}
          onCloseAutoFocus={(event) => {
            if (!restoreFocus) {
              event.preventDefault();
              return;
            }
            if (!onRestoreFocus) return;
            event.preventDefault();
            onRestoreFocus();
          }}
        >
          <Dialog.Title className="text-base font-medium">
            {editing ? "Edit station" : "Add station"}
          </Dialog.Title>
          <Dialog.Description className="sr-only">
            {editing
              ? "Change the station name, what it produces, where it sits on the line, or its WIP limit."
              : "Name the station, say what it produces, choose where it sits on the line, and set an optional WIP limit."}
          </Dialog.Description>
          <form
            className="mt-4 flex flex-col gap-3"
            onSubmit={(event) => {
              event.preventDefault();
              setNameError(null);
              setWipError(null);
              setFormError(null);
              const limit = readWip(wip);
              if (limit === undefined) {
                setWipError(wipErrorText);
                return;
              }
              if (station) {
                saveEdit(station, limit);
                return;
              }
              create.mutate(
                {
                  name,
                  artifact,
                  position: selected,
                  ...(limit === null ? {} : { wipLimit: limit }),
                  ...(lineId ? { lineId } : {}),
                },
                {
                  onSuccess: (created) => {
                    onCreated?.(created);
                    onOpenChange(false);
                  },
                  onError: (error) =>
                    noteError(error, "Could not add the station."),
                },
              );
            }}
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={nameId}>Name</Label>
              <Input
                id={nameId}
                value={name}
                autoComplete="off"
                aria-invalid={nameError ? true : undefined}
                aria-describedby={nameError ? nameErrorId : undefined}
                onChange={(event) => setName(event.target.value)}
              />
              {nameError ? (
                <p
                  id={nameErrorId}
                  role="alert"
                  className="text-sm text-destructive"
                >
                  {nameError}
                </p>
              ) : null}
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={artifactId}>Artifact</Label>
              <Input
                id={artifactId}
                value={artifact}
                autoComplete="off"
                onChange={(event) => setArtifact(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={positionId}>Position</Label>
              <select
                id={positionId}
                className="h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
                value={selected}
                onChange={(event) => setSelected(Number(event.target.value))}
              >
                {Array.from({ length: end }, (_, index) => {
                  const value = index + 1;
                  return (
                    <option key={value} value={value}>
                      {value === end ? `${value} (end)` : value}
                    </option>
                  );
                })}
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={wipId}>
                WIP limit{" "}
                <span className="font-normal text-muted-foreground">
                  (optional)
                </span>
              </Label>
              <Input
                id={wipId}
                value={wip}
                autoComplete="off"
                inputMode="numeric"
                aria-invalid={wipError ? true : undefined}
                aria-describedby={wipError ? wipErrorId : undefined}
                onChange={(event) => setWip(event.target.value)}
              />
              {wipError ? (
                <p
                  id={wipErrorId}
                  role="alert"
                  className="text-sm text-destructive"
                >
                  {wipError}
                </p>
              ) : null}
            </div>
            {formError ? (
              <p
                id={formErrorId}
                role="alert"
                className="text-sm text-destructive"
              >
                {formError}
              </p>
            ) : null}
            <div className="mt-2 flex justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={pending}>
                {submitLabel()}
              </Button>
            </div>
          </form>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
