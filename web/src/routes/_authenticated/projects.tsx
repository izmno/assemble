import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { ProjectDialog } from "@/components/project-dialog";
import { Button } from "@/components/ui/button";
import { useProjects } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";

export const Route = createFileRoute("/_authenticated/projects")({
  staticData: { title: "Projects" },
  component: ProjectsPage,
});

function ProjectsPage() {
  const projects = useProjects();
  const [dialog, setDialog] = useState<
    { mode: "add" } | { mode: "edit"; project: Project } | null
  >(null);
  const rows = projects.data ?? [];

  return (
    <div className="flex w-full flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-2xl font-medium tracking-tight">Projects</h1>
        <Button type="button" onClick={() => setDialog({ mode: "add" })}>
          Add project
        </Button>
      </div>
      {projects.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          Loading projects…
        </p>
      ) : null}
      {projects.isError ? (
        <div className="flex flex-col items-start gap-3">
          <p role="alert" className="text-sm text-destructive">
            Could not load projects.
          </p>
          <Button
            type="button"
            variant="outline"
            onClick={() => void projects.refetch()}
          >
            Try again
          </Button>
        </div>
      ) : null}
      {projects.isSuccess && rows.length === 0 ? (
        <div className="flex flex-col items-start gap-3">
          <p className="text-sm text-muted-foreground">
            No projects yet. Add the first one.
          </p>
          <Button type="button" onClick={() => setDialog({ mode: "add" })}>
            Add project
          </Button>
        </div>
      ) : null}
      {projects.isSuccess && rows.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {rows.map((project) => (
            <li
              key={project.id}
              className="flex flex-wrap items-start justify-between gap-3 rounded-xl px-4 py-3 ring-1 ring-foreground/10"
            >
              <div className="min-w-0">
                <p className="font-medium break-words">{project.name}</p>
                <p className="mt-1 text-sm break-words text-muted-foreground">
                  {project.description ?? "No description"}
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                onClick={() => setDialog({ mode: "edit", project })}
              >
                Edit
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <ProjectDialog
        open={dialog !== null}
        project={dialog?.mode === "edit" ? dialog.project : undefined}
        projectCount={rows.length}
        onOpenChange={(open) => {
          if (!open) setDialog(null);
        }}
      />
    </div>
  );
}
