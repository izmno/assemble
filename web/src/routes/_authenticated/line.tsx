import { createFileRoute } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { AddStationDialog } from "@/components/add-station-dialog";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import { Button } from "@/components/ui/button";
import { useStations } from "@/lib/api/stations";
import type { Station } from "@/lib/api/types";

export const Route = createFileRoute("/_authenticated/line")({
  staticData: { title: "Line" },
  component: LinePage,
});

function LinePage() {
  const stations = useStations();
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState(1);
  const [focusId, setFocusId] = useState<string | null>(null);
  const rows = stations.data?.stations ?? [];

  useEffect(() => {
    if (!focusId) return;
    if (!rows.some((station) => station.id === focusId)) return;
    const card = document.getElementById(`station-${focusId}`);
    if (!card) return;
    card.focus();
    setFocusId(null);
  }, [focusId, rows]);

  function openAt(next: number) {
    setPosition(next);
    setFocusId(null);
    setOpen(true);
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
            <Button type="button" onClick={() => openAt(1)}>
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
          <section aria-label="Assembly line" className="overflow-x-auto pb-2">
            <ol className="flex w-max min-w-full flex-nowrap items-center gap-3">
              {rows.map((station, index) => (
                <li key={station.id} className="flex items-center gap-3">
                  {index > 0 ? (
                    <>
                      <span
                        aria-hidden="true"
                        className="text-muted-foreground"
                      >
                        →
                      </span>
                      <InsertButton
                        position={station.position}
                        onAdd={openAt}
                      />
                    </>
                  ) : null}
                  <StationCard station={station} />
                </li>
              ))}
              <li>
                <InsertButton position={count + 1} onAdd={openAt} />
              </li>
            </ol>
          </section>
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
    <Button
      type="button"
      variant="outline"
      size="icon"
      aria-label={`Add station at position ${position}`}
      onClick={() => onAdd(position)}
    >
      <span aria-hidden="true">+</span>
    </Button>
  );
}

function StationCard({ station }: { station: Station }) {
  const titleId = `station-${station.id}-name`;
  return (
    <article
      id={`station-${station.id}`}
      tabIndex={-1}
      aria-labelledby={titleId}
      className="flex w-56 shrink-0 flex-col gap-1 rounded-xl bg-card p-4 text-card-foreground ring-1 ring-foreground/10 focus:ring-2 focus:ring-ring focus:outline-none"
    >
      <p className="font-mono text-xs text-muted-foreground">
        {station.position}
      </p>
      <h2 id={titleId} className="text-base font-medium">
        {station.name}
      </h2>
      <p className="text-sm text-muted-foreground">{station.artifact}</p>
    </article>
  );
}
