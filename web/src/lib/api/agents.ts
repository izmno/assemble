import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { toApiError } from "./errors";
import type { Agent, CreateAgentRequest, UpdateAgentRequest } from "./types";

export const agentsQueryKey = ["agents"] as const;

export async function listAgents(): Promise<Agent[]> {
  const { data, error, response } = await api.GET("/api/agents");
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data.agents;
}

export function agentsQueryOptions() {
  return queryOptions({
    queryKey: agentsQueryKey,
    queryFn: listAgents,
    retry: false,
  });
}

export function useAgents() {
  return useQuery(agentsQueryOptions());
}

export async function createAgent(input: CreateAgentRequest): Promise<Agent> {
  const { data, error, response } = await api.POST("/api/agents", {
    body: input,
    params: { header: csrfHeader },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export async function updateAgent(
  agentId: string,
  input: UpdateAgentRequest,
): Promise<Agent> {
  const { data, error, response } = await api.PATCH("/api/agents/{agentId}", {
    body: input,
    params: { header: csrfHeader, path: { agentId } },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

function byName(a: Agent, b: Agent) {
  return a.name.localeCompare(b.name, undefined, { sensitivity: "accent" });
}

function rememberAgent(current: Agent[] | undefined, agent: Agent): Agent[] {
  const agents = current ?? [];
  return [...agents.filter((row) => row.id !== agent.id), agent].sort(byName);
}

export function useCreateAgent() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createAgent,
    onSuccess: (agent) => {
      queryClient.setQueryData<Agent[]>(agentsQueryKey, (current) =>
        rememberAgent(current, agent),
      );
    },
  });
}

export function useUpdateAgent() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      agentId,
      input,
    }: {
      agentId: string;
      input: UpdateAgentRequest;
    }) => updateAgent(agentId, input),
    onSuccess: (agent) => {
      queryClient.setQueryData<Agent[]>(agentsQueryKey, (current) =>
        rememberAgent(current, agent),
      );
      void queryClient.invalidateQueries({ queryKey: agentsQueryKey });
    },
  });
}
