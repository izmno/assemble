import { createFileRoute, Link } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { ProjectDialog } from "@/components/project-dialog";
import { ProjectRulesDialog } from "@/components/project-rules-dialog";
import { Button } from "@/components/ui/button";
import { useLines } from "@/lib/api/lines";
import { useProjects } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";
import { linePageSearchFor } from "@/lib/line-page";
import { displayedProjectLine } from "@/lib/project-line";

export const Route = createFileRoute("/_authenticated/projects")({
  staticData: { title: "Projects" },
  component: ProjectsPage,
});

function ProjectsPage() {
  const projects = useProjects();
  const linesQuery = useLines();
  const [dialog, setDialog] = useState<
    { mode: "add" } | { mode: "edit"; project: Project } | null
  >(null);
  const [rulesProject, setRulesProject] = useState<Project | null>(null);
  const restoreFocusId = useRef("add-project");
  const rows = projects.data ?? [];
  const lineRows = linesQuery.data?.lines ?? [];
  const showLine = linesQuery.isSuccess && lineRows.length > 1;

  function openAdd() {
    restoreFocusId.current = "add-project";
    setDialog({ mode: "add" });
  }

  function openEdit(project: Project) {
    restoreFocusId.current = `edit-project-${project.id}`;
    setDialog({ mode: "edit", project });
  }

  return (
    <div className="flex w-full flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-2xl font-medium tracking-tight">Projects</h1>
        <Button id="add-project" type="button" onClick={openAdd}>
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
          <Button type="button" onClick={openAdd}>
            Add project
          </Button>
        </div>
      ) : null}
      {projects.isSuccess && rows.length > 0 ? (
        <ul className="flex flex-col gap-3">
          {rows.map((project) => {
            const line = showLine
              ? displayedProjectLine(project, lineRows)
              : undefined;
            return (
              <li
                key={project.id}
                className="flex flex-col gap-3 rounded-xl px-4 py-3 ring-1 ring-foreground/10 sm:flex-row sm:items-start sm:justify-between"
              >
                <div className="min-w-0">
                  <p className="font-medium break-words [overflow-wrap:anywhere]">
                    {project.name}
                  </p>
                  <p className="mt-1 text-sm break-words text-muted-foreground [overflow-wrap:anywhere]">
                    {project.description ?? "No description"}
                  </p>
                  {line ? (
                    <Link
                      to="/line"
                      search={linePageSearchFor(line.id, lineRows.length)}
                      className="mt-1 inline-block max-w-full text-sm break-words text-muted-foreground underline underline-offset-4 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring [overflow-wrap:anywhere]"
                    >
                      {line.name}
                    </Link>
                  ) : null}
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => setRulesProject(project)}
                  >
                    Rules
                  </Button>
                  <Button
                    id={`edit-project-${project.id}`}
                    type="button"
                    variant="outline"
                    onClick={() => openEdit(project)}
                  >
                    Edit
                  </Button>
                </div>
              </li>
            );
          })}
        </ul>
      ) : null}
      <ProjectDialog
        open={dialog !== null}
        project={dialog?.mode === "edit" ? dialog.project : undefined}
        projectCount={rows.length}
        restoreFocusId={restoreFocusId.current}
        onOpenChange={(open) => {
          if (!open) setDialog(null);
        }}
      />
      <ProjectRulesDialog
        open={rulesProject !== null}
        project={rulesProject}
        onOpenChange={(open) => {
          if (!open) setRulesProject(null);
        }}
      />
    </div>
  );
}
