import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { MarkdownField } from "@/components/markdown-view";
import { ProjectSelect } from "@/components/project-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getItem, itemQueryKey } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import { itemRevisionsQueryKey, useUpdateItem } from "@/lib/api/item-actions";
import { invalidateItemLists, itemsQueryKey } from "@/lib/api/items";
import type { Item } from "@/lib/api/types";
import {
  itemProjectId,
  noProjectValue,
  useProjectCatalog,
} from "@/lib/item-project";

const descriptionLimit = 50_000;

function codePointCount(value: string): number {
  return Array.from(value).length;
}

function formatCount(value: number): string {
  return value.toLocaleString("en-US");
}

function loadedRevision(item: Item): number {
  if (item.revision != null && item.revision >= 1) return item.revision;
  return 1;
}

function isStale(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.status === 409 &&
    error.code === "stale_revision"
  );
}

export function ItemEditForm({
  item,
  onClose,
}: {
  item: Item;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const save = useUpdateItem(item.id);
  const catalog = useProjectCatalog();
  const titleId = `edit-title-${item.id}`;
  const descriptionId = `edit-description-${item.id}`;
  const projectFieldId = `edit-project-${item.id}`;
  const counterId = `edit-description-count-${item.id}`;
  const [revision] = useState(() => loadedRevision(item));
  const [title, setTitle] = useState(item.title);
  const [description, setDescription] = useState(item.description ?? "");
  const [projectId, setProjectId] = useState(() => itemProjectId(item));
  const loadedProjectId = itemProjectId(item);
  const [conflict, setConflict] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [reloading, setReloading] = useState(false);
  const descriptionCount = codePointCount(description);
  const titleMissing = title.trim() === "";
  const overLimit = descriptionCount > descriptionLimit;
  const blocked = titleMissing || overLimit || save.isPending || reloading;

  async function reload() {
    setReloading(true);
    setFormError(null);
    try {
      const next = await getItem(item.id);
      queryClient.setQueryData(itemQueryKey(item.id), next);
      queryClient.setQueryData<Item[]>(itemsQueryKey, (current) =>
        current?.map((row) => (row.id === next.id ? next : row)),
      );
      void invalidateItemLists(queryClient);
      void queryClient.invalidateQueries({
        queryKey: itemRevisionsQueryKey(item.id),
      });
      onClose();
    } catch (error) {
      setFormError(
        error instanceof Error ? error.message : "Could not load the item.",
      );
    } finally {
      setReloading(false);
    }
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (blocked) return;
        setFormError(null);
        save.mutate(
          {
            revision,
            title: title.trim(),
            description: description === "" ? null : description,
            ...(catalog.exists && projectId !== loadedProjectId
              ? {
                  projectId: projectId === noProjectValue ? null : projectId,
                }
              : {}),
          },
          {
            onSuccess: () => onClose(),
            onError: (error) => {
              if (isStale(error)) {
                setConflict(true);
                setFormError(null);
                return;
              }
              setConflict(false);
              setFormError(
                error instanceof Error
                  ? error.message
                  : "Could not save the item.",
              );
            },
          },
        );
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor={titleId}>Title</Label>
        <Input
          id={titleId}
          name="title"
          value={title}
          autoFocus
          aria-required="true"
          aria-invalid={titleMissing || undefined}
          onChange={(event) => setTitle(event.target.value)}
        />
      </div>
      {catalog.exists ? (
        <ProjectSelect
          id={projectFieldId}
          value={projectId}
          projects={catalog.projects}
          onChange={setProjectId}
        />
      ) : null}
      <MarkdownField
        id={descriptionId}
        name="description"
        label="Description"
        value={description}
        invalid={overLimit}
        describedBy={counterId}
        onChange={setDescription}
      />
      <p
        id={counterId}
        className={
          overLimit
            ? "text-right text-xs text-destructive"
            : "text-right text-xs text-muted-foreground"
        }
      >
        {formatCount(descriptionCount)} / {formatCount(descriptionLimit)}
      </p>
      {conflict ? (
        <div
          role="alert"
          className="flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p>Someone else changed this item. Reload to see their version.</p>
          <div>
            <Button
              type="button"
              variant="outline"
              disabled={reloading}
              onClick={() => void reload()}
            >
              Reload
            </Button>
          </div>
        </div>
      ) : null}
      {formError ? (
        <p role="alert" className="text-sm text-destructive">
          {formError}
        </p>
      ) : null}
      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={onClose}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={blocked}>
          Save
        </Button>
      </div>
    </form>
  );
}
