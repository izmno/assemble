import { Label } from "@/components/ui/label";
import type { Project } from "@/lib/api/types";
import { noProjectValue } from "@/lib/item-project";

const selectClass =
  "h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm";

export function ProjectSelect({
  id,
  value,
  projects,
  onChange,
}: {
  id: string;
  value: string;
  projects: Project[];
  onChange: (value: string) => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>Project</Label>
      <select
        id={id}
        name="project"
        className={selectClass}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value={noProjectValue}>No project</option>
        {projects.map((project) => (
          <option key={project.id} value={project.id}>
            {project.name}
          </option>
        ))}
      </select>
    </div>
  );
}

export function ProjectsUnavailableNote() {
  return (
    <p role="status" className="text-sm text-muted-foreground">
      Could not load projects, so the Project menu is unavailable. This item
      will be added without a project.
    </p>
  );
}
