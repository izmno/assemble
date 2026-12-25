import { useProjects } from "@/lib/api/projects";
import type { Item, Project } from "@/lib/api/types";

export const noProjectValue = "";

export function useProjectCatalog() {
  const query = useProjects();
  const projects = query.data ?? [];
  return {
    query,
    projects,
    exists: query.isSuccess && projects.length > 0,
    failed: query.isError,
  };
}

export function displayedProjectName(
  item: Pick<Item, "project">,
  projects: Project[],
): string | null {
  if (!item.project) return null;
  return (
    projects.find((row) => row.id === item.project?.id)?.name ??
    item.project.name
  );
}

export function itemProjectId(item: Pick<Item, "project">): string {
  return item.project?.id ?? noProjectValue;
}
