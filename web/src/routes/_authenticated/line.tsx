import { createFileRoute } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { AddStationDialog } from "@/components/add-station-dialog";
import {
  type ConfigureHandle,
  ConfigureStationPanel,
} from "@/components/configure-station-panel";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import {
  CountsAlert,
  type LineCountRow,
  ReviewedByCounts,
  reviewPolicyText,
  useLineCounts,
  WorkerCounts,
  WorkOnTheLine,
} from "@/components/line-counts";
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
import { useStations, useUpdateStation } from "@/lib/api/stations";
import type { SendBackCount, Station } from "@/lib/api/types";
import { wipFromLineCounts, wipState } from "@/lib/wip";

export const Route = createFileRoute("/_authenticated/line")({
  staticData: { title: "Line" },
  component: LinePage,
});

function LinePage() {
  const stations = useStations();
  const update = useUpdateStation();
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState(1);
  const [focusId, setFocusId] = useState<string | null>(null);
  const [focusEmpty, setFocusEmpty] = useState(false);
  const [configuringId, setConfiguringId] = useState<string | null>(null);
  const [editing, setEditing] = useState<Station | null>(null);
  const [removing, setRemoving] = useState<Station | null>(null);
  const panelRef = useRef<ConfigureHandle>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const actionsId = useRef<string | null>(null);
  const rows = stations.data?.stations ?? [];
  const [days, setDays] = useState(7);
  const [sendBack, setSendBack] = useState<SendBackSelection | null>(null);
  const line = useLineCounts(rows, days);
  const configured =
    rows.find((station) => station.id === configuringId) ?? null;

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
    if (!configuringId || !stations.data) return;
    if (rows.some((station) => station.id === configuringId)) return;
    setConfiguringId(null);
  }, [configuringId, rows, stations.data]);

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

  function closePanel() {
    const el = returnFocus.current;
    setConfiguringId(null);
    requestAnimationFrame(() => el?.focus());
  }

  function openConfigure(station: Station, button: HTMLElement) {
    const openPanel = () => {
      returnFocus.current = button;
      setConfiguringId(station.id);
    };
    if (panelRef.current?.confirmIfDirty(openPanel)) return;
    openPanel();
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

  return (
    <>
      {count === 0 ? (
        <EmptyState
          kicker="Stations"
          title="Line"
          description="No stations yet. The assembly line will appear here once a pipeline is configured."
        >
          <div className="self-end">
            <Button
              type="button"
              id="add-first-station"
              onClick={() => openAt(1)}
            >
              Add your first station
            </Button>
          </div>
        </EmptyState>
      ) : (
        <div className="flex flex-col gap-6">
          <div className="flex flex-wrap items-end justify-between gap-4">
            <div>
              <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
                Stations
              </p>
              <h1 className="text-2xl font-medium tracking-tight">Line</h1>
            </div>
            <Button type="button" onClick={() => openAt(count + 1)}>
              <span aria-hidden="true">+</span>
              Add station
            </Button>
          </div>
          {line.failed ? <CountsAlert onRetry={line.retry} /> : null}
          {line.ready ? <WorkOnTheLine rows={line.rows} /> : null}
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
                      selected={configuringId === station.id}
                      onConfigure={(button) => openConfigure(station, button)}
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
        restoreFocus={focusId === null}
        onOpenChange={setOpen}
        onCreated={(station) => setFocusId(station.id)}
      />
      <AddStationDialog
        open={editing !== null}
        station={editing ?? undefined}
        position={editing?.position ?? 1}
        stationCount={count}
        restoreFocus={focusId === null}
        onOpenChange={(next) => {
          if (!next) setEditing(null);
        }}
        onUpdated={(station) => setFocusId(station.id)}
        onRestoreFocus={restoreActions}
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
      {configured ? (
        <ConfigureStationPanel
          key={configured.id}
          ref={panelRef}
          station={configured}
          onClose={closePanel}
        />
      ) : null}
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
  selected,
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
  selected: boolean;
  onConfigure: (button: HTMLElement) => void;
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
      className={`flex w-full min-w-0 flex-col gap-4 rounded-xl bg-card p-4 text-card-foreground ring-1 ring-foreground/10 focus:ring-2 focus:ring-ring focus:outline-none ${selected ? "ring-2 ring-ring" : ""}`}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-1.5">
          <p className="font-mono text-xs text-muted-foreground">
            {station.position}
          </p>
          <h2 id={titleId} className="text-base font-medium">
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
          <Button
            type="button"
            variant="outline"
            onClick={(event) => onConfigure(event.currentTarget)}
          >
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
