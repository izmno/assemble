import type { Item } from "@/lib/api/types";
import { displayedProjectName, useProjectCatalog } from "@/lib/item-project";

export function BoardProjectLabel({ item }: { item: Item }) {
  const catalog = useProjectCatalog();
  if (!catalog.exists) return null;
  const name = displayedProjectName(item, catalog.projects);
  if (!name) return null;
  return (
    <span className="truncate text-sm text-muted-foreground" title={name}>
      {name}
    </span>
  );
}

export function HeaderProjectLabel({ item }: { item: Item }) {
  const catalog = useProjectCatalog();
  if (!catalog.exists) return null;
  const name = displayedProjectName(item, catalog.projects) ?? "No project";
  return <p className="text-sm text-muted-foreground">{name}</p>;
}
