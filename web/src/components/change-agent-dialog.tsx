import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  agentsQueryKey,
  agentsQueryOptions,
  useCreateAgent,
} from "@/lib/api/agents";
import { ApiError } from "@/lib/api/errors";
import { useLines } from "@/lib/api/lines";
import { useAllStations, usePatchStation } from "@/lib/api/stations";
import type { Agent, Line, Station } from "@/lib/api/types";
import {
  compareStationsAcrossLines,
  crossLineStationLabel,
  stationLineId,
} from "@/lib/station-label";

const noneValue = "";
const newValue = "new";
const nameLimitText = "Use 1 to 80 characters.";
const nameTakenText = "An agent with this name already exists.";
const agentCapText = "No more agents can be added.";
const assignFailedText =
  "The agent was added, but the station could not be updated.";
const maxAgents = 100;
const maxAgentName = 80;

export function ChangeAgentDialog({
  station,
  instructions,
  open,
  onOpenChange,
}: {
  station: Station;
  instructions: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const queryClient = useQueryClient();
  const agents = useQuery({
    ...agentsQueryOptions(),
    enabled: open,
  });
  const stations = useAllStations();
  const lines = useLines();
  const create = useCreateAgent();
  const patch = usePatchStation();
  const groupId = useId();
  const nameId = useId();
  const helperId = useId();
  const nameErrorId = useId();
  const nameRef = useRef<HTMLInputElement>(null);
  const currentId = station.worker?.id ?? noneValue;
  const [selected, setSelected] = useState(currentId);
  const [name, setName] = useState("");
  const [nameError, setNameError] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [seed, setSeed] = useState(instructions);
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    if (open) {
      setSelected(currentId);
      setName("");
      setNameError(null);
      setMessage(null);
      setSeed(instructions);
    }
  }

  const rows = stations.data?.stations ?? [];
  const lineRows = lines.data?.lines ?? [];
  const list = agents.data ?? [];
  const atCap = list.length >= maxAgents;
  const creating = selected === newValue;
  const pending = create.isPending || patch.isPending;
  const nameDescribedBy = nameError ? `${helperId} ${nameErrorId}` : helperId;

  useEffect(() => {
    if (!open || selected !== newValue) return;
    nameRef.current?.focus();
  }, [open, selected]);

  function handleOpenChange(next: boolean) {
    if (!next) {
      setSelected(currentId);
      setName("");
      setNameError(null);
      setMessage(null);
    }
    onOpenChange(next);
  }

  function assign(workerId: string | null, createdNew: boolean) {
    patch.mutate(
      { id: station.id, input: { workerId } },
      {
        onSuccess: () => handleOpenChange(false),
        onError: (error) => {
          if (createdNew && workerId) {
            setSelected(workerId);
            setNameError(null);
            setMessage(assignFailedText);
            return;
          }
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

  function submit() {
    if (pending) return;
    setMessage(null);
    setNameError(null);
    if (selected === newValue) {
      const trimmed = name.trim();
      const length = Array.from(trimmed).length;
      if (length < 1 || length > maxAgentName) {
        setNameError(nameLimitText);
        return;
      }
      create.mutate(
        { name: trimmed, instructions: seed },
        {
          onSuccess: (created) => {
            void queryClient.invalidateQueries({ queryKey: agentsQueryKey });
            assign(created.id, true);
          },
          onError: (error) => {
            if (error instanceof ApiError && error.code === "name_taken") {
              setNameError(nameTakenText);
              return;
            }
            setMessage(
              error instanceof ApiError
                ? error.message
                : error instanceof Error
                  ? error.message
                  : "Could not add the agent.",
            );
          },
        },
      );
      return;
    }
    const workerId = selected === noneValue ? null : selected;
    assign(workerId, false);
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
          <>
            <fieldset className="mt-4 flex max-h-80 flex-col gap-2 overflow-y-auto">
              <legend className="sr-only">Agents</legend>
              {list.map((agent) => (
                <AgentChoice
                  key={agent.id}
                  groupId={groupId}
                  agent={agent}
                  station={station}
                  stations={rows}
                  lines={lineRows}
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
              <label className="flex items-start gap-2 text-sm">
                <input
                  type="radio"
                  name={groupId}
                  className="mt-0.5 size-4 accent-primary"
                  checked={selected === newValue}
                  disabled={atCap}
                  onChange={() => setSelected(newValue)}
                />
                <span>
                  <span>New agent</span>
                  {atCap ? (
                    <span className="block text-muted-foreground">
                      {agentCapText}
                    </span>
                  ) : null}
                </span>
              </label>
            </fieldset>
            {creating ? (
              <div className="mt-3 flex flex-col gap-1.5">
                <Label htmlFor={nameId}>Name</Label>
                <Input
                  ref={nameRef}
                  id={nameId}
                  value={name}
                  autoComplete="off"
                  aria-invalid={nameError ? true : undefined}
                  aria-describedby={nameDescribedBy}
                  onChange={(event) => setName(event.target.value)}
                />
                <p id={helperId} className="text-sm text-muted-foreground">
                  Starts with the instructions on this page.
                </p>
                {nameError ? (
                  <p
                    id={nameErrorId}
                    role="alert"
                    className="text-sm text-destructive"
                  >
                    {nameError}
                  </p>
                ) : null}
              </div>
            ) : null}
          </>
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
            disabled={pending || agents.isPending || agents.isError}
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
  station,
  stations,
  lines,
  checked,
  onSelect,
}: {
  groupId: string;
  agent: Agent;
  station: Station;
  stations: Station[];
  lines: Line[];
  checked: boolean;
  onSelect: () => void;
}) {
  const where = worksAt(agent.id, station.id, stations, lines, station);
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
  lines: Line[] = [],
  current?: Station,
): string {
  const assigned = stations
    .filter((station) => station.worker?.id === agentId)
    .sort((a, b) => compareStationsAcrossLines(a, b, lines));
  const here = assigned.some((station) => station.id === stationId);
  const currentStation =
    current ?? stations.find((station) => station.id === stationId);
  const currentLineId = currentStation
    ? stationLineId(currentStation, lines)
    : undefined;
  const others = assigned
    .filter((station) => station.id !== stationId)
    .map((station) => crossLineStationLabel(station, currentLineId, lines));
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
  lines: Line[] = [],
): string | null {
  if (!station.worker) return null;
  const currentLineId = stationLineId(station, lines);
  const others = stations
    .filter(
      (row) => row.id !== station.id && row.worker?.id === station.worker?.id,
    )
    .sort((a, b) => compareStationsAcrossLines(a, b, lines))
    .map((row) => crossLineStationLabel(row, currentLineId, lines));
  if (others.length === 0) return null;
  return `Also works at ${others.join(", ")}. Changes to the instructions apply there too.`;
}
