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
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api/errors";
import { useCreateProject, useUpdateProject } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";

export const projectNameLimit = 64;
export const projectDescriptionLimit = 500;
export const projectCap = 100;

function codePointCount(value: string): number {
  return Array.from(value).length;
}

export function ProjectDialog({
  open,
  project,
  projectCount,
  onOpenChange,
}: {
  open: boolean;
  project?: Project;
  projectCount: number;
  onOpenChange: (open: boolean) => void;
}) {
  const editing = project !== undefined;
  const create = useCreateProject();
  const update = useUpdateProject();
  const nameId = useId();
  const descriptionId = useId();
  const nameErrorId = useId();
  const descriptionErrorId = useId();
  const capErrorId = useId();
  const formErrorId = useId();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const resetKey = `${open}:${project?.id ?? ""}`;
  const [seen, setSeen] = useState(resetKey);

  if (seen !== resetKey) {
    setSeen(resetKey);
    setName(project?.name ?? "");
    setDescription(project?.description ?? "");
    setFormError(null);
  }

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
    };
  }

  function noteError(error: unknown) {
    if (error instanceof ApiError && error.code === "name_taken") {
      setFormError("A project with this name already exists.");
      return;
    }
    setFormError("Could not save the project.");
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{editing ? "Edit project" : "Add project"}</DialogTitle>
          <DialogDescription className="sr-only">
            Name is required. Description is optional.
          </DialogDescription>
        </DialogHeader>
        <form
          className="mt-4 flex flex-col gap-4"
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
          <div className="flex flex-col gap-2">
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
              aria-invalid={nameOver ? true : undefined}
              aria-describedby={nameOver ? nameErrorId : undefined}
              autoComplete="off"
              onChange={(event) => setName(event.target.value)}
            />
            {nameOver ? (
              <p
                id={nameErrorId}
                role="alert"
                className="text-sm text-destructive"
              >
                Name must be 64 characters or fewer.
              </p>
            ) : null}
          </div>
          <div className="flex flex-col gap-2">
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
                className="text-sm text-destructive"
              >
                Description must be 500 characters or fewer.
              </p>
            ) : null}
          </div>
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
              id={formErrorId}
              role="alert"
              className="text-sm text-destructive"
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
