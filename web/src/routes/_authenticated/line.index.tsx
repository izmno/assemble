import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { AddStationDialog } from "@/components/add-station-dialog";
import { ErrorState } from "@/components/error-state";
import { LineActionsMenu } from "@/components/line-actions-menu";
import {
  CountsAlert,
  type LineCountRow,
  ReviewedByCounts,
  reviewPolicyText,
  useLineCounts,
  WorkerCounts,
  WorkOnTheLine,
} from "@/components/line-counts";
import { LineDialog } from "@/components/line-dialog";
import { InboxRow } from "@/components/line-inbox";
import { LineMenu, UnknownLineNotice } from "@/components/line-menu";
import {
  LineSendBackDialog,
  LineStationSendBacks,
  LineWindowPicker,
  type SendBackSelection,
  visibleSendBacks,
} from "@/components/line-send-backs";
import { RemoveStationDialog } from "@/components/remove-station-dialog";
import { StationCardMenu } from "@/components/station-card-menu";
import { Button } from "@/components/ui/button";
import { WipMarker } from "@/components/wip-marker";
import { ApiError } from "@/lib/api/errors";
import { useLines } from "@/lib/api/lines";
import {
  useStations,
  useStationsForLine,
  useUpdateStation,
} from "@/lib/api/stations";
import type { Line, SendBackCount, Station } from "@/lib/api/types";
import {
  linePageSearchFor,
  parseLinePageSearch,
  readRememberedLinePage,
  rememberLinePage,
  resolveLinePageChoice,
} from "@/lib/line-page";
import { wipFromLineCounts, wipState } from "@/lib/wip";

export const Route = createFileRoute("/_authenticated/line/")({
  staticData: { title: "Line" },
  validateSearch: (search: Record<string, unknown>) =>
    parseLinePageSearch(search),
  component: LinePage,
});

function LineHeading({
  lines,
  chosenId,
  onChoose,
  onRename,
  onAdd,
}: {
  lines: Line[];
  chosenId: string;
  onChoose: (lineId: string) => void;
  onRename: () => void;
  onAdd: () => void;
}) {
  return (
    <div className="flex w-full min-w-0 flex-wrap items-center gap-2">
      <h1 className="text-2xl font-medium tracking-tight">Line</h1>
      {lines.length > 1 ? (
        <LineMenu lines={lines} chosenId={chosenId} onChoose={onChoose} />
      ) : null}
      <LineActionsMenu onRename={onRename} onAdd={onAdd} />
    </div>
  );
}

function LinePage() {
  const search = Route.useSearch();
  const linesQuery = useLines();
  const lineRows = linesQuery.data?.lines ?? [];
  const resolved = linesQuery.isSuccess
    ? resolveLinePageChoice({
        urlLine: search.line,
        storedLine: readRememberedLinePage(),
        lines: lineRows,
      })
    : null;
  const unknownLine = Boolean(resolved?.unknown);
  const chosenId = unknownLine ? null : (resolved?.lineId ?? null);
  const firstId = lineRows[0]?.id ?? null;
  const viewingFirst = Boolean(chosenId && firstId && chosenId === firstId);
  const firstStations = useStations(viewingFirst);
  const otherStations = useStationsForLine(
    chosenId,
    Boolean(chosenId) && !viewingFirst,
  );
  const stations = viewingFirst ? firstStations : otherStations;
  const update = useUpdateStation();
  const navigate = useNavigate();
  const routeNavigate = Route.useNavigate();
  const [open, setOpen] = useState(false);
  const [addingLine, setAddingLine] = useState(false);
  const [renamingLine, setRenamingLine] = useState(false);
  const [position, setPosition] = useState(1);
  const [focusId, setFocusId] = useState<string | null>(null);
  const [focusEmpty, setFocusEmpty] = useState(false);
  const [editing, setEditing] = useState<Station | null>(null);
  const [removing, setRemoving] = useState<Station | null>(null);
  const actionsId = useRef<string | null>(null);
  const rows = stations.data?.stations ?? [];
  const [days, setDays] = useState(7);
  const [sendBack, setSendBack] = useState<SendBackSelection | null>(null);
  const line = useLineCounts(
    rows,
    days,
    viewingFirst ? undefined : (chosenId ?? undefined),
    Boolean(chosenId) && stations.isSuccess,
  );
  const firstLine = lineRows[0];
  const multiLine = lineRows.length > 1;
  const resolvedLineId = resolved?.lineId ?? null;
  const resolvedUnknown = Boolean(resolved?.unknown);

  useEffect(() => {
    if (resolvedUnknown || !resolvedLineId) return;
    rememberLinePage(resolvedLineId);
    if (!multiLine) return;
    if (search.line === resolvedLineId) return;
    void routeNavigate({
      search: { line: resolvedLineId },
      replace: true,
    });
  }, [multiLine, resolvedLineId, resolvedUnknown, routeNavigate, search.line]);

  useEffect(() => {
    if (!chosenId) return;
    setSendBack(null);
    setOpen(false);
    setEditing(null);
    setRemoving(null);
    setAddingLine(false);
    setRenamingLine(false);
  }, [chosenId]);

  useEffect(() => {
    if (!focusId) return;
    if (!rows.some((station) => station.id === focusId)) return;
    const card = document.getElementById(`station-${focusId}`);
    if (!card) return;
    card.focus();
    setFocusId(null);
  }, [focusId, rows]);

  useEffect(() => {
    if (!focusEmpty || rows.length > 0) return;
    const button = document.getElementById("add-first-station");
    if (!button) return;
    button.focus();
    setFocusEmpty(false);
  }, [focusEmpty, rows.length]);

  useEffect(() => {
    if (!sendBack || !line.summaryCurrent) return;
    const still = visibleSendBacks(rows, line.sendBacks).some(
      (entry) =>
        entry.fromStationId === sendBack.fromStationId &&
        entry.toStationId === sendBack.toStationId,
    );
    if (!still) setSendBack(null);
  }, [sendBack, line.summaryCurrent, line.sendBacks, rows]);

  function openAt(next: number) {
    setPosition(next);
    setFocusId(null);
    setOpen(true);
  }

  function openConfigure(station: Station) {
    void navigate({
      to: "/line/$stationId",
      params: { stationId: station.id },
    });
  }

  function restoreActions() {
    const id = actionsId.current;
    if (!id) return;
    document.getElementById(`station-actions-${id}`)?.focus();
  }

  function moveTo(station: Station, next: number) {
    actionsId.current = station.id;
    update.mutate(
      { id: station.id, input: { position: next } },
      {
        onSuccess: () => setFocusId(station.id),
        onError: (error) => {
          toast.error(
            error instanceof ApiError && error.status === 404
              ? "That station no longer exists."
              : "Could not move the station.",
          );
          restoreActions();
        },
      },
    );
  }

  function remember(station: Station) {
    actionsId.current = station.id;
  }

  function chooseLine(next: string) {
    rememberLinePage(next);
    void routeNavigate({
      search: linePageSearchFor(next, lineRows.length),
      replace: true,
    });
  }

  if (linesQuery.isPending) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        Loading stations…
      </p>
    );
  }
  if (linesQuery.isError) {
    return (
      <ErrorState
        error={linesQuery.error}
        onRetry={() => {
          void linesQuery.refetch();
        }}
      />
    );
  }
  if (unknownLine && firstLine) {
    return (
      <UnknownLineNotice
        firstLineName={firstLine.name}
        onOpenFirst={() => chooseLine(firstLine.id)}
      />
    );
  }
  if (stations.isPending) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        Loading stations…
      </p>
    );
  }
  if (stations.isError) {
    return (
      <ErrorState
        error={stations.error}
        onRetry={() => {
          void stations.refetch();
        }}
      />
    );
  }

  const count = rows.length;
  const chosenLine = lineRows.find((row) => row.id === chosenId);
  const heading =
    chosenId != null ? (
      <LineHeading
        lines={lineRows}
        chosenId={chosenId}
        onChoose={chooseLine}
        onRename={() => setRenamingLine(true)}
        onAdd={() => setAddingLine(true)}
      />
    ) : (
      <h1 className="text-2xl font-medium tracking-tight">Line</h1>
    );

  return (
    <>
      {count === 0 ? (
        <div className="mx-auto flex w-full min-w-0 max-w-lg flex-col items-start gap-3 py-10">
          <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
            Stations
          </p>
          {heading}
          <p className="text-sm leading-6 text-muted-foreground">
            No stations yet. The assembly line will appear here once a pipeline
            is configured.
          </p>
          <InboxRow waiting={line.waiting} takes={null} />
          <div className="self-end">
            <Button
              type="button"
              id="add-first-station"
              onClick={() => openAt(1)}
            >
              Add your first station
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-6">
          <div className="flex flex-wrap items-end justify-between gap-4">
            <div className="min-w-0 max-w-full">
              <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
                Stations
              </p>
              {heading}
            </div>
            <Button type="button" onClick={() => openAt(count + 1)}>
              <span aria-hidden="true">+</span>
              Add station
            </Button>
          </div>
          {line.failed ? <CountsAlert onRetry={line.retry} /> : null}
          {line.ready ? <WorkOnTheLine rows={line.rows} /> : null}
          <InboxRow waiting={line.waiting} takes={rows[0]?.name ?? null} />
          <section aria-label="Assembly line" className="min-w-0">
            <ol className="flex flex-col gap-3">
              {rows.map((station, index) => {
                const work = line.rows[index];
                const countsReady = line.ready && !line.failed;
                const previous = index > 0 ? rows[index - 1] : undefined;
                return (
                  <li key={station.id} className="flex flex-col gap-3">
                    {index > 0 ? (
                      <InsertButton
                        position={station.position}
                        onAdd={openAt}
                      />
                    ) : null}
                    <StationRow
                      station={station}
                      stations={rows}
                      takes={previous ? previous.artifact : "Inbox item"}
                      work={work}
                      countsReady={countsReady}
                      sendBacks={countsReady ? line.sendBacks : []}
                      days={days}
                      openPair={sendBack}
                      onOpenSendBack={setSendBack}
                      isFirst={index === 0}
                      isLast={index === rows.length - 1}
                      onConfigure={() => openConfigure(station)}
                      onEdit={() => {
                        remember(station);
                        setEditing(station);
                      }}
                      onMoveUp={() => moveTo(station, station.position - 1)}
                      onMoveDown={() => moveTo(station, station.position + 1)}
                      onRemove={() => {
                        remember(station);
                        setRemoving(station);
                      }}
                    />
                  </li>
                );
              })}
              <li>
                <InsertButton position={count + 1} onAdd={openAt} />
              </li>
            </ol>
          </section>
          <LineWindowPicker days={days} onChange={setDays} />
          <LineSendBackDialog
            arc={sendBack}
            stations={rows}
            days={days}
            onClose={() => setSendBack(null)}
          />
        </div>
      )}
      <AddStationDialog
        open={open}
        position={position}
        stationCount={count}
        lineId={viewingFirst ? undefined : (chosenId ?? undefined)}
        restoreFocus={focusId === null}
        onOpenChange={setOpen}
        onCreated={(station) => setFocusId(station.id)}
      />
      <AddStationDialog
        open={editing !== null}
        station={editing ?? undefined}
        position={editing?.position ?? 1}
        stationCount={count}
        lineId={viewingFirst ? undefined : (chosenId ?? undefined)}
        restoreFocus={focusId === null}
        onOpenChange={(next) => {
          if (!next) setEditing(null);
        }}
        onUpdated={(station) => setFocusId(station.id)}
        onRestoreFocus={restoreActions}
      />
      <LineDialog
        open={addingLine}
        lineCount={lineRows.length}
        onOpenChange={setAddingLine}
        onCreated={(created) => {
          rememberLinePage(created.id);
          void routeNavigate({
            search: { line: created.id },
            replace: true,
          });
        }}
      />
      <LineDialog
        open={renamingLine}
        line={chosenLine}
        lineCount={lineRows.length}
        onOpenChange={setRenamingLine}
      />
      <RemoveStationDialog
        station={removing}
        onOpenChange={(next) => {
          if (!next) setRemoving(null);
        }}
        onRemoved={() => {
          const id = removing?.id;
          if (!id) return;
          const remaining = rows.filter((station) => station.id !== id);
          const first = remaining[0];
          if (first) setFocusId(first.id);
          else setFocusEmpty(true);
        }}
        onRestoreFocus={restoreActions}
      />
    </>
  );
}

function InsertButton({
  position,
  onAdd,
}: {
  position: number;
  onAdd: (position: number) => void;
}) {
  return (
    <div className="flex justify-center">
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label={`Add station at position ${position}`}
        onClick={() => onAdd(position)}
      >
        <span aria-hidden="true">+</span>
      </Button>
    </div>
  );
}

function PartLabel({ children }: { children: string }) {
  return (
    <h3 className="font-mono text-xs tracking-[0.14em] text-muted-foreground uppercase">
      {children}
    </h3>
  );
}

function WorkerName({ worker }: { worker: Station["worker"] }) {
  const assigned = worker?.name;
  return (
    <p
      className={
        assigned
          ? "min-w-0 break-words text-sm"
          : "min-w-0 break-words text-sm text-muted-foreground"
      }
    >
      {assigned ?? "No agent yet"}
    </p>
  );
}

function StationRow({
  station,
  stations,
  takes,
  work,
  countsReady,
  sendBacks,
  days,
  openPair,
  onOpenSendBack,
  isFirst,
  isLast,
  onConfigure,
  onEdit,
  onMoveUp,
  onMoveDown,
  onRemove,
}: {
  station: Station;
  stations: Station[];
  takes: string;
  work?: LineCountRow;
  countsReady: boolean;
  sendBacks: SendBackCount[];
  days: number;
  openPair: SendBackSelection | null;
  onOpenSendBack: (pair: SendBackSelection) => void;
  isFirst: boolean;
  isLast: boolean;
  onConfigure: () => void;
  onEdit: () => void;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onRemove: () => void;
}) {
  const titleId = `station-${station.id}-name`;
  const openWork = countsReady && work ? wipFromLineCounts(work.counts) : null;
  const policy = work ? reviewPolicyText(work) : null;
  return (
    <article
      id={`station-${station.id}`}
      tabIndex={-1}
      aria-labelledby={titleId}
      className="flex w-full min-w-0 flex-col gap-4 rounded-xl bg-card p-4 text-card-foreground ring-1 ring-foreground/10 focus:ring-2 focus:ring-ring focus:outline-none"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-1.5">
          <p className="font-mono text-xs text-muted-foreground">
            {station.position}
          </p>
          <h2
            id={titleId}
            className="min-w-0 text-base font-medium break-words [overflow-wrap:anywhere]"
          >
            {station.name}
          </h2>
          {openWork === null ? null : (
            <WipMarker
              count={openWork}
              limit={station.wipLimit}
              state={wipState(openWork, station.wipLimit)}
            />
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button type="button" variant="outline" onClick={() => onConfigure()}>
            Configure
          </Button>
          <StationCardMenu
            name={station.name}
            actionsId={`station-actions-${station.id}`}
            isFirst={isFirst}
            isLast={isLast}
            onEdit={onEdit}
            onMoveUp={onMoveUp}
            onMoveDown={onMoveDown}
            onRemove={onRemove}
          />
        </div>
      </div>
      <div className="grid grid-cols-1 gap-4 md:grid-cols-4">
        <div className="flex min-w-0 flex-col gap-1">
          <PartLabel>TAKES</PartLabel>
          <p className="text-sm">{takes}</p>
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <PartLabel>WORKER</PartLabel>
          <WorkerName worker={station.worker} />
          {countsReady && work ? <WorkerCounts row={work} /> : null}
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <PartLabel>MAKES</PartLabel>
          <p className="text-sm">{station.artifact}</p>
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <PartLabel>REVIEWED BY</PartLabel>
          {policy ? <p className="text-sm">{policy}</p> : null}
          {countsReady && work ? <ReviewedByCounts row={work} /> : null}
          {countsReady ? (
            <LineStationSendBacks
              station={station}
              stations={stations}
              sendBacks={sendBacks}
              days={days}
              openPair={openPair}
              onOpen={onOpenSendBack}
            />
          ) : null}
        </div>
      </div>
    </article>
  );
}
