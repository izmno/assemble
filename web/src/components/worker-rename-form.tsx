import { useQueryClient } from "@tanstack/react-query";
import { type KeyboardEvent, useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  agentsQueryKey,
  agentsQueryOptions,
  listAgents,
  useUpdateAgent,
} from "@/lib/api/agents";
import { ApiError } from "@/lib/api/errors";
import {
  allStationsQueryKey,
  allStationsQueryOptions,
  listStations,
  stationsQueryKey,
  stationsQueryOptions,
} from "@/lib/api/stations";
import type { Agent, Line, Station } from "@/lib/api/types";
import {
  compareStationsAcrossLines,
  crossLineStationLabel,
  stationLineId,
} from "@/lib/station-label";

const nameLimitText = "Use 1 to 80 characters.";
const nameTakenText = "An agent with this name already exists.";
const revisionConflictText = "This agent was changed by someone else.";
const maxAgentName = 80;

export function sharedRenameNotice(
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
  return `Also works at ${others.join(", ")}. The new name shows there too.`;
}

export function WorkerRename({
  station,
  stations,
  lines = [],
}: {
  station: Station;
  stations: Station[];
  lines?: Line[];
}) {
  const worker = station.worker;
  const queryClient = useQueryClient();
  const update = useUpdateAgent();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const restoreFocus = useRef(false);
  const nameId = useId();
  const errorId = useId();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(worker?.name ?? "");
  const [revision, setRevision] = useState(1);
  const [error, setError] = useState<string | null>(null);
  const notice = sharedRenameNotice(station, stations, lines);

  useEffect(() => {
    if (open) {
      inputRef.current?.focus();
      return;
    }
    if (!restoreFocus.current) return;
    restoreFocus.current = false;
    triggerRef.current?.focus();
  }, [open]);

  if (!worker) return null;
  const workerId = worker.id;
  const workerName = worker.name;

  async function latestAgent(): Promise<Agent | null> {
    const agents = await queryClient.fetchQuery({
      ...agentsQueryOptions(),
      queryFn: listAgents,
      staleTime: 0,
    });
    return agents.find((row) => row.id === workerId) ?? null;
  }

  async function startRename() {
    setError(null);
    const agent = await latestAgent();
    setName(agent?.name ?? workerName);
    setRevision(agent?.revision ?? 1);
    setOpen(true);
  }

  function closeRename() {
    restoreFocus.current = true;
    setOpen(false);
    setError(null);
  }

  async function refreshAfterConflict() {
    const [agents] = await Promise.all([
      queryClient.fetchQuery({
        queryKey: agentsQueryKey,
        queryFn: listAgents,
        staleTime: 0,
      }),
      queryClient.fetchQuery({
        ...stationsQueryOptions(),
        queryFn: () => listStations(),
        staleTime: 0,
      }),
      queryClient.fetchQuery({
        ...allStationsQueryOptions(),
        queryFn: () => listStations("all"),
        staleTime: 0,
      }),
    ]);
    const latest = agents.find((row) => row.id === workerId);
    if (!latest) return;
    setName(latest.name);
    setRevision(latest.revision);
  }

  async function submit() {
    if (update.isPending) return;
    const trimmed = name.trim();
    const length = Array.from(trimmed).length;
    if (length < 1 || length > maxAgentName) {
      setError(nameLimitText);
      return;
    }
    setError(null);
    try {
      const saved = await update.mutateAsync({
        agentId: workerId,
        input: { revision, name: trimmed },
      });
      queryClient.setQueryData<Agent[]>(agentsQueryKey, (current) => {
        if (!current) return current;
        return current.map((row) => (row.id === saved.id ? saved : row));
      });
      void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
      void queryClient.invalidateQueries({ queryKey: allStationsQueryKey });
      setOpen(false);
      setError(null);
    } catch (caught) {
      if (caught instanceof ApiError && caught.code === "name_taken") {
        setError(nameTakenText);
        return;
      }
      if (caught instanceof ApiError && caught.code === "revision_conflict") {
        setError(revisionConflictText);
        await refreshAfterConflict();
        return;
      }
      setError(
        caught instanceof Error
          ? caught.message
          : "Could not rename the agent.",
      );
    }
  }

  function onKeyDown(
    event: KeyboardEvent<HTMLInputElement | HTMLButtonElement>,
  ) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closeRename();
      return;
    }
    if (
      event.key === "Enter" &&
      event.currentTarget instanceof HTMLInputElement
    ) {
      event.preventDefault();
      event.stopPropagation();
      void submit();
    }
  }

  if (!open) {
    return (
      <Button
        ref={triggerRef}
        type="button"
        variant="outline"
        onClick={() => void startRename()}
      >
        Rename
      </Button>
    );
  }

  return (
    <div className="flex w-full flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={nameId}>Agent name</Label>
        <Input
          ref={inputRef}
          id={nameId}
          value={name}
          autoComplete="off"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId : undefined}
          onChange={(event) => setName(event.target.value)}
          onKeyDown={onKeyDown}
        />
        {error ? (
          <p id={errorId} role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
      </div>
      {notice ? (
        <p className="text-sm text-muted-foreground">{notice}</p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          onClick={closeRename}
          onKeyDown={onKeyDown}
        >
          Cancel
        </Button>
        <Button
          type="button"
          disabled={update.isPending}
          onClick={() => void submit()}
          onKeyDown={onKeyDown}
        >
          Rename
        </Button>
      </div>
    </div>
  );
}
