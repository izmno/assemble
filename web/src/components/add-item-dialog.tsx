import { useEffect, useId, useState } from "react";
import { MarkdownField } from "@/components/markdown-view";
import {
  ProjectSelect,
  ProjectsUnavailableNote,
} from "@/components/project-select";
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
import { useCreateItem } from "@/lib/api/items";
import { useLines } from "@/lib/api/lines";
import { useAllStations } from "@/lib/api/stations";
import { projectLineId } from "@/lib/item-line";
import { noProjectValue, useProjectCatalog } from "@/lib/item-project";
import { stationsOnLine } from "@/lib/station-label";

export function AddItemDialog({
  open,
  onOpenChange,
  defaultProjectId = noProjectValue,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  defaultProjectId?: string;
}) {
  const create = useCreateItem();
  const stations = useAllStations();
  const lines = useLines();
  const catalog = useProjectCatalog();
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [source, setSource] = useState("");
  const [startAt, setStartAt] = useState("inbox");
  const [projectId, setProjectId] = useState(defaultProjectId);
  const [formError, setFormError] = useState<string | null>(null);
  const startAtId = useId();
  const projectFieldId = useId();
  const titleMissing = title.trim() === "";
  const lineRows = lines.data?.lines ?? [];
  const startLineId = projectLineId(
    catalog.exists && projectId !== noProjectValue ? projectId : null,
    catalog.projects,
    lineRows,
  );
  const startReady =
    stations.isSuccess &&
    lines.isSuccess &&
    (projectId === noProjectValue ||
      catalog.query.isSuccess ||
      catalog.query.isError);
  const line = startReady
    ? stationsOnLine(stations.data.stations, startLineId)
    : [];

  function reset() {
    setTitle("");
    setDescription("");
    setSource("");
    setStartAt("inbox");
    setProjectId(defaultProjectId);
    setFormError(null);
  }

  useEffect(() => {
    if (open) setProjectId(defaultProjectId);
  }, [defaultProjectId, open]);

  function handleOpenChange(next: boolean) {
    if (!next) reset();
    onOpenChange(next);
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add item</DialogTitle>
          <DialogDescription className="sr-only">
            Title is required. Description and source link are optional.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (titleMissing || create.isPending) return;
            setFormError(null);
            create.mutate(
              {
                title,
                description: description === "" ? null : description,
                source: source === "" ? null : source,
                ...(startAt === "inbox" ? {} : { stationId: startAt }),
                ...(catalog.exists && projectId !== noProjectValue
                  ? { projectId }
                  : {}),
              },
              {
                onSuccess: () => handleOpenChange(false),
                onError: (error) => {
                  setFormError(
                    error instanceof Error
                      ? error.message
                      : "Could not add the item.",
                  );
                },
              },
            );
          }}
        >
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-1">
              <Label htmlFor="item-title">Title</Label>
              <span aria-hidden="true" className="text-destructive">
                *
              </span>
            </div>
            <Input
              id="item-title"
              name="title"
              value={title}
              aria-required="true"
              onChange={(event) => setTitle(event.target.value)}
            />
          </div>
          {catalog.exists ? (
            <ProjectSelect
              id={projectFieldId}
              value={projectId}
              projects={catalog.projects}
              onChange={(next) => {
                setProjectId(next);
                setStartAt("inbox");
              }}
            />
          ) : null}
          {catalog.failed ? <ProjectsUnavailableNote /> : null}
          <MarkdownField
            id="item-description"
            name="description"
            label="Description"
            value={description}
            onChange={setDescription}
          />
          <div className="flex flex-col gap-2">
            <Label htmlFor="item-source">Source link</Label>
            <Input
              id="item-source"
              name="source"
              inputMode="url"
              value={source}
              onChange={(event) => setSource(event.target.value)}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={startAtId}>Start at</Label>
            <select
              id={startAtId}
              name="startAt"
              className="h-8 w-full max-w-full min-w-0 rounded-lg border border-input bg-transparent px-2.5 text-sm"
              value={startAt}
              onChange={(event) => setStartAt(event.target.value)}
            >
              <option value="inbox">Inbox</option>
              {line.map((station) => (
                <option key={station.id} value={station.id}>
                  {station.name}
                </option>
              ))}
            </select>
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
            <Button type="submit" disabled={titleMissing || create.isPending}>
              Add item
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
