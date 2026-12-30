import { useEffect, useMemo } from "react";
import { useProjects } from "@/lib/api/projects";
import type { BoardSearchParams } from "@/lib/item-search";
import {
  addItemProjectDefault,
  apiProjectId,
  forgetRememberedProject,
  isKnownProjectFilter,
  isSingleProjectFilter,
  parseProjectParam,
  readRememberedProject,
  rememberedIfKnown,
  rememberProjectFilter,
  sortProjectsByName,
} from "@/lib/project-filter";

type NavigateSearch = (opts: {
  search: (prev: BoardSearchParams) => BoardSearchParams;
  replace?: boolean;
}) => unknown;

export function useProjectFilter(
  search: BoardSearchParams,
  navigate: NavigateSearch,
) {
  const projectsQuery = useProjects();
  const urlProject = parseProjectParam(search.project);
  const projects = useMemo(
    () =>
      projectsQuery.isSuccess ? sortProjectsByName(projectsQuery.data) : [],
    [projectsQuery.data, projectsQuery.isSuccess],
  );
  const projectKey = projects.map((project) => project.id).join(",");
  const projectsReady = projectsQuery.isSuccess;
  const projectsFetched = projectsQuery.isFetched;
  // A remount can refetch a failed list. Keep the last settled error so the
  // Board does not hide items while that retry is in flight.
  const projectsFailed = projectsFetched && !projectsQuery.isSuccess;
  const hasProjects = projectsReady && projects.length > 0;
  const hideMenu = projectsReady && projects.length === 0;

  const unknown =
    Boolean(urlProject) &&
    projectsReady &&
    urlProject !== undefined &&
    !isKnownProjectFilter(urlProject, projects);

  const resolved = (() => {
    if (urlProject) return urlProject;
    if (hideMenu) return "all";
    if (projectsFailed) return readRememberedProject() ?? "all";
    if (!projectsFetched) return undefined;
    return rememberedIfKnown(projects);
  })();

  useEffect(() => {
    if (!projectsReady) return;
    const remembered = readRememberedProject();
    const knownIds = new Set(projectKey === "" ? [] : projectKey.split(","));
    if (
      remembered &&
      remembered !== "all" &&
      remembered !== "none" &&
      !knownIds.has(remembered)
    ) {
      forgetRememberedProject();
    }
    if (hideMenu || urlProject) return;
    const next =
      remembered &&
      (remembered === "all" ||
        remembered === "none" ||
        knownIds.has(remembered))
        ? remembered
        : "all";
    void navigate({
      search: (prev) => ({ ...prev, project: next }),
      replace: true,
    });
  }, [hideMenu, navigate, projectKey, projectsReady, urlProject]);

  const value = resolved ?? "all";
  const waitingForProjects = !urlProject && !projectsFetched;
  const ready = !waitingForProjects;

  return useMemo(
    () => ({
      value,
      ready,
      unknown,
      projects,
      projectsFailed,
      showMenu: hasProjects,
      hideMenu,
      apiProjectId: unknown ? undefined : apiProjectId(value),
      singleProject:
        !unknown &&
        isSingleProjectFilter(value) &&
        (hasProjects || projectsFailed || Boolean(urlProject)),
      defaultAddProjectId: addItemProjectDefault(unknown ? "all" : value),
      retryProjects: () => {
        void projectsQuery.refetch();
      },
      select: (next: string) => {
        rememberProjectFilter(next);
        void navigate({
          search: (prev) => ({ ...prev, project: next }),
          replace: true,
        });
      },
      showAll: () => {
        void navigate({
          search: (prev) => ({ ...prev, project: "all" }),
          replace: true,
        });
      },
    }),
    [
      hasProjects,
      hideMenu,
      navigate,
      projects,
      projectsFailed,
      projectsQuery,
      ready,
      unknown,
      urlProject,
      value,
    ],
  );
}
