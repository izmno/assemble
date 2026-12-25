import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import type {
  CreateProjectRequest,
  Project,
  ProjectRules,
  PutProjectRulesRequest,
  UpdateProjectRequest,
} from "./types";

export const projectsQueryKey = ["projects"] as const;

export async function listProjects(): Promise<Project[]> {
  const { data, error, response } = await api.GET("/api/projects");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.projects;
}

export function useProjects() {
  return useQuery({
    queryKey: projectsQueryKey,
    queryFn: listProjects,
  });
}

export async function createProject(
  input: CreateProjectRequest,
): Promise<Project> {
  try {
    const { data, error, response } = await api.POST("/api/projects", {
      body: input,
      params: { header: csrfHeader },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not save the project.");
  }
}

export async function updateProject(
  projectId: string,
  input: UpdateProjectRequest,
): Promise<Project> {
  try {
    const { data, error, response } = await api.PATCH(
      "/api/projects/{projectId}",
      {
        body: input,
        params: { header: csrfHeader, path: { projectId } },
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not save the project.");
  }
}

function byName(a: Project, b: Project) {
  return a.name.localeCompare(b.name, undefined, { sensitivity: "accent" });
}

function rememberProject(
  current: Project[] | undefined,
  project: Project,
): Project[] {
  const projects = current ?? [];
  return [...projects.filter((row) => row.id !== project.id), project].sort(
    byName,
  );
}

export function useCreateProject() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createProject,
    onSuccess: (project) => {
      queryClient.setQueryData<Project[]>(projectsQueryKey, (current) =>
        rememberProject(current, project),
      );
    },
  });
}

export function useUpdateProject() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      projectId,
      input,
    }: {
      projectId: string;
      input: UpdateProjectRequest;
    }) => updateProject(projectId, input),
    onSuccess: (project) => {
      queryClient.setQueryData<Project[]>(projectsQueryKey, (current) =>
        rememberProject(current, project),
      );
    },
  });
}

export function projectRulesQueryKey(projectId: string) {
  return ["projects", projectId, "rules"] as const;
}

export async function getProjectRules(
  projectId: string,
): Promise<ProjectRules> {
  try {
    const { data, error, response } = await api.GET(
      "/api/projects/{projectId}/rules",
      { params: { path: { projectId } } },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not load the rules.");
  }
}

export function projectRulesQueryOptions(projectId: string) {
  return queryOptions({
    queryKey: projectRulesQueryKey(projectId),
    queryFn: () => getProjectRules(projectId),
    staleTime: 0,
    retry: false,
  });
}

export async function putProjectRules(
  projectId: string,
  input: PutProjectRulesRequest,
): Promise<ProjectRules> {
  try {
    const { data, error, response } = await api.PUT(
      "/api/projects/{projectId}/rules",
      {
        body: input,
        params: { header: csrfHeader, path: { projectId } },
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(0, "network", "Could not save the rules.");
  }
}

export function usePutProjectRules(projectId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: PutProjectRulesRequest) =>
      putProjectRules(projectId, input),
    onSuccess: (rules) => {
      queryClient.setQueryData(projectRulesQueryKey(projectId), rules);
      void queryClient.invalidateQueries({
        queryKey: projectRulesQueryKey(projectId),
      });
    },
  });
}
