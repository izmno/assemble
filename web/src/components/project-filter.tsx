import { Button } from "@/components/ui/button";
import type { Project } from "@/lib/api/types";

const selectClass =
  "h-8 rounded-lg border border-input bg-transparent px-2 text-sm focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none dark:bg-input/30";

export function ProjectFilterMenu({
  value,
  projects,
  onChange,
}: {
  value: string;
  projects: Project[];
  onChange: (value: string) => void;
}) {
  const known = new Set([
    "all",
    "none",
    ...projects.map((project) => project.id),
  ]);
  return (
    <label className="flex items-center gap-2 text-sm">
      Project
      <select
        className={selectClass}
        value={known.has(value) ? value : ""}
        aria-label="Project"
        onChange={(event) => onChange(event.currentTarget.value)}
      >
        {known.has(value) ? null : <option value="">Unknown project</option>}
        <option value="all">All projects</option>
        {projects.map((project) => (
          <option key={project.id} value={project.id}>
            {project.name}
          </option>
        ))}
        <option value="none">No project</option>
      </select>
    </label>
  );
}

export function UnknownProjectNotice({ onShowAll }: { onShowAll: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="alert" className="text-sm text-destructive">
        This project does not exist
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onShowAll}>
        Show all projects
      </Button>
    </div>
  );
}

export function ProjectsLoadError({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="alert" className="text-sm text-destructive">
        Could not load projects.
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onRetry}>
        Try again
      </Button>
    </div>
  );
}
