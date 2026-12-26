import { useQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { agentsQueryOptions } from "@/lib/api/agents";
import { ApiError } from "@/lib/api/errors";
import { usePatchStation, useStations } from "@/lib/api/stations";
import type { Agent, Station } from "@/lib/api/types";

const noneValue = "";

export function ChangeAgentDialog({
  station,
  open,
  onOpenChange,
}: {
  station: Station;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const agents = useQuery({
    ...agentsQueryOptions(),
    enabled: open,
  });
  const stations = useStations();
  const patch = usePatchStation();
  const groupId = useId();
  const currentId = station.worker?.id ?? noneValue;
  const [selected, setSelected] = useState(currentId);
  const [message, setMessage] = useState<string | null>(null);
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    if (open) {
      setSelected(currentId);
      setMessage(null);
    }
  }

  const rows = stations.data?.stations ?? [];
  const list = agents.data ?? [];

  function handleOpenChange(next: boolean) {
    if (!next) {
      setSelected(currentId);
      setMessage(null);
    }
    onOpenChange(next);
  }

  function submit() {
    if (patch.isPending) return;
    setMessage(null);
    const workerId = selected === noneValue ? null : selected;
    patch.mutate(
      { id: station.id, input: { workerId } },
      {
        onSuccess: () => handleOpenChange(false),
        onError: (error) => {
          setMessage(
            error instanceof ApiError
              ? error.message
              : error instanceof Error
                ? error.message
                : "Could not change the agent.",
          );
        },
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Change agent</DialogTitle>
          <DialogDescription>
            Choose the agent that works at this station.
          </DialogDescription>
        </DialogHeader>
        {agents.isPending ? (
          <p className="mt-4 text-sm text-muted-foreground" role="status">
            Loading agents…
          </p>
        ) : agents.isError ? (
          <p role="alert" className="mt-4 text-sm text-destructive">
            {agents.error instanceof Error
              ? agents.error.message
              : "Could not load agents."}
          </p>
        ) : (
          <fieldset className="mt-4 flex max-h-80 flex-col gap-2 overflow-y-auto">
            <legend className="sr-only">Agents</legend>
            {list.map((agent) => (
              <AgentChoice
                key={agent.id}
                groupId={groupId}
                agent={agent}
                stationId={station.id}
                stations={rows}
                checked={selected === agent.id}
                onSelect={() => setSelected(agent.id)}
              />
            ))}
            <label className="flex items-start gap-2 text-sm">
              <input
                type="radio"
                name={groupId}
                className="mt-0.5 size-4 accent-primary"
                checked={selected === noneValue}
                onChange={() => setSelected(noneValue)}
              />
              <span>No agent</span>
            </label>
          </fieldset>
        )}
        {message ? (
          <p role="alert" className="mt-3 text-sm text-destructive">
            {message}
          </p>
        ) : null}
        <DialogFooter className="mt-4">
          <Button
            type="button"
            variant="outline"
            onClick={() => handleOpenChange(false)}
          >
            Cancel
          </Button>
          <Button
            type="button"
            disabled={patch.isPending || agents.isPending || agents.isError}
            onClick={submit}
          >
            Use agent
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function AgentChoice({
  groupId,
  agent,
  stationId,
  stations,
  checked,
  onSelect,
}: {
  groupId: string;
  agent: Agent;
  stationId: string;
  stations: Station[];
  checked: boolean;
  onSelect: () => void;
}) {
  const where = worksAt(agent.id, stationId, stations);
  return (
    <label className="flex items-start gap-2 text-sm">
      <input
        type="radio"
        name={groupId}
        className="mt-0.5 size-4 accent-primary"
        checked={checked}
        onChange={onSelect}
      />
      <span>
        <span className="font-medium">{agent.name}</span>
        <span className="block text-muted-foreground">{where}</span>
      </span>
    </label>
  );
}

export function worksAt(
  agentId: string,
  stationId: string,
  stations: Station[],
): string {
  const assigned = stations
    .filter((station) => station.worker?.id === agentId)
    .sort((a, b) => a.position - b.position);
  const here = assigned.some((station) => station.id === stationId);
  const others = assigned
    .filter((station) => station.id !== stationId)
    .map((station) => station.name);
  if (here && others.length > 0) {
    return `works here and at ${others.join(", ")}`;
  }
  if (here) return "works here";
  if (others.length > 0) return `works at ${others.join(", ")}`;
  return "works at no station";
}

export function sharedWorkerNotice(
  station: Station,
  stations: Station[],
): string | null {
  if (!station.worker) return null;
  const others = stations
    .filter(
      (row) => row.id !== station.id && row.worker?.id === station.worker?.id,
    )
    .sort((a, b) => a.position - b.position)
    .map((row) => row.name);
  if (others.length === 0) return null;
  return `Also works at ${others.join(", ")}. Changes to the instructions apply there too.`;
}
