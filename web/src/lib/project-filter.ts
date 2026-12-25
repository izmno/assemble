import type { Project } from "@/lib/api/types";
import { noProjectValue } from "@/lib/item-project";

export const rememberedProjectKey = "assemble.projectFilter";

export function parseProjectParam(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

export function isReservedProjectFilter(
  value: string,
): value is "all" | "none" {
  return value === "all" || value === "none";
}

export function apiProjectId(value: string | undefined): string | undefined {
  if (!value || value === "all") return undefined;
  return value;
}

export function isSingleProjectFilter(value: string | undefined): boolean {
  return Boolean(value && value !== "all");
}

export function readRememberedProject(): string | null {
  try {
    const stored = localStorage.getItem(rememberedProjectKey);
    return stored && stored.trim() !== "" ? stored : null;
  } catch {
    return null;
  }
}

export function rememberProjectFilter(value: string) {
  try {
    localStorage.setItem(rememberedProjectKey, value);
  } catch {
    // Storage can be blocked. Filtering still follows the URL.
  }
}

export function forgetRememberedProject() {
  try {
    localStorage.removeItem(rememberedProjectKey);
  } catch {
    // Storage can be blocked. The next successful read falls back to all.
  }
}

export function projectExists(projects: Project[], id: string): boolean {
  return projects.some((project) => project.id === id);
}

export function isKnownProjectFilter(
  value: string,
  projects: Project[],
): boolean {
  return isReservedProjectFilter(value) || projectExists(projects, value);
}

export function rememberedIfKnown(projects: Project[]): string {
  const remembered = readRememberedProject();
  if (!remembered) return "all";
  if (isKnownProjectFilter(remembered, projects)) return remembered;
  return "all";
}

export function sortProjectsByName(projects: Project[]): Project[] {
  return [...projects].sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: "accent" }),
  );
}

export function addItemProjectDefault(value: string | undefined): string {
  if (!value || value === "all" || value === "none") return noProjectValue;
  return value;
}
