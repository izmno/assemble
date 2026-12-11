import { Dialog } from "radix-ui";
import { useEffect, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api/errors";
import { useCreateStation } from "@/lib/api/stations";
import type { Station } from "@/lib/api/types";

export function AddStationDialog({
  open,
  position,
  stationCount,
  restoreFocus = true,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  position: number;
  stationCount: number;
  restoreFocus?: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (station: Station) => void;
}) {
  const nameId = useId();
  const artifactId = useId();
  const positionId = useId();
  const nameErrorId = useId();
  const formErrorId = useId();
  const create = useCreateStation();
  const [name, setName] = useState("");
  const [artifact, setArtifact] = useState("");
  const [selected, setSelected] = useState(position);
  const [nameError, setNameError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const end = stationCount + 1;

  useEffect(() => {
    if (!open) return;
    setName("");
    setArtifact("");
    setSelected(position);
    setNameError(null);
    setFormError(null);
  }, [open, position]);

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-foreground/20" />
        <Dialog.Content
          className="fixed top-1/2 left-1/2 z-50 w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 text-popover-foreground shadow-lg ring-1 ring-foreground/10"
          aria-describedby={undefined}
          onCloseAutoFocus={(event) => {
            if (!restoreFocus) event.preventDefault();
          }}
        >
          <Dialog.Title className="text-base font-medium">
            Add station
          </Dialog.Title>
          <Dialog.Description className="sr-only">
            Name the station, say what it produces, and choose where it sits on
            the line.
          </Dialog.Description>
          <form
            className="mt-4 flex flex-col gap-3"
            onSubmit={(event) => {
              event.preventDefault();
              setNameError(null);
              setFormError(null);
              create.mutate(
                { name, artifact, position: selected },
                {
                  onSuccess: (station) => {
                    onCreated(station);
                    onOpenChange(false);
                  },
                  onError: (error) => {
                    if (
                      error instanceof ApiError &&
                      error.code === "name_taken"
                    ) {
                      setNameError("A station with this name already exists.");
                      return;
                    }
                    setFormError(
                      error instanceof Error
                        ? error.message
                        : "Could not add the station.",
                    );
                  },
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
              <Button type="submit" disabled={create.isPending}>
                {create.isPending ? "Adding…" : "Add"}
              </Button>
            </div>
          </form>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
