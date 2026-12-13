import { useQueries } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { useLineSummary } from "@/lib/api/line";
import { getStationConfig, stationConfigKey } from "@/lib/api/stations";
import type { LineCounts, Station, StationConfig } from "@/lib/api/types";

const countLink =
  "inline-flex w-fit items-center gap-2 rounded-md text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

const zeroCounts: LineCounts = {
  in_progress: 0,
  changes_requested: 0,
  inspecting: 0,
  awaiting_review: 0,
  done: 0,
};

type ConfigState = {
  status: string;
  data?: StationConfig;
};

export type LineCountRow = {
  station: Station;
  counts: LineCounts;
  inspector: boolean;
};

function countsFor(
  stations: { stationId: string; counts: LineCounts }[] | undefined,
  stationId: string,
): LineCounts {
  return (
    stations?.find((row) => row.stationId === stationId)?.counts ?? zeroCounts
  );
}

function inspectorShown(query: ConfigState | undefined, inspecting: number) {
  if (inspecting > 0) return true;
  return query?.status === "success" && query.data?.inspector.enabled === true;
}

export function useLineCounts(stations: Station[], days: number) {
  const summary = useLineSummary(days);
  const configs = useQueries({
    queries: stations.map((station) => ({
      queryKey: stationConfigKey(station.id),
      queryFn: () => getStationConfig(station.id),
      retry: false,
      staleTime: 30_000,
    })),
  });
  const ready =
    summary.data !== undefined &&
    (summary.isSuccess || summary.isPlaceholderData);
  const rows: LineCountRow[] = stations.map((station, index) => {
    const counts = countsFor(summary.data?.stations, station.id);
    return {
      station,
      counts,
      inspector: ready && inspectorShown(configs[index], counts.inspecting),
    };
  });
  const failed =
    summary.isError &&
    !(summary.error instanceof ApiError && summary.error.status === 401);
  return {
    ready,
    failed,
    rows,
    sendBacks: summary.data?.sendBacks ?? [],
    summaryCurrent: summary.isSuccess && !summary.isPlaceholderData,
    retry: () => {
      void summary.refetch();
    },
  };
}

export function CountsAlert({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="alert" className="text-sm text-destructive">
        Could not load the counts.
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onRetry}>
        Retry
      </Button>
    </div>
  );
}

function workText(row: LineCountRow) {
  const parts = [
    `${row.counts.in_progress} building`,
    `${row.counts.changes_requested} changes requested`,
  ];
  if (row.inspector) parts.push(`${row.counts.inspecting} inspecting`);
  parts.push(`${row.counts.awaiting_review} awaiting review`);
  return `${row.station.name}: ${parts.join(", ")}`;
}

export function WorkOnTheLine({ rows }: { rows: LineCountRow[] }) {
  return (
    <ul className="sr-only" aria-label="Work on the line">
      {rows.map((row) => (
        <li key={row.station.id}>{workText(row)}</li>
      ))}
    </ul>
  );
}

function Marker({ letter, circle }: { letter: string; circle?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 items-center justify-center bg-muted font-mono text-xs text-muted-foreground ${circle ? "size-6 rounded-full" : "size-5 rounded-sm"}`}
    >
      {letter}
    </span>
  );
}

export function BuilderCounts({ row }: { row: LineCountRow }) {
  const { station, counts } = row;
  return (
    <div className="mt-2 flex flex-col gap-1">
      <Link
        to="/board"
        search={{ stationId: station.id }}
        aria-label={`Building at ${station.name}: ${counts.in_progress}`}
        className={countLink}
      >
        <Marker letter="B" />
        building {counts.in_progress}
      </Link>
      {counts.changes_requested > 0 ? (
        <Link
          to="/board"
          search={{ stationId: station.id }}
          aria-label={`Changes requested at ${station.name}: ${counts.changes_requested}`}
          className={`${countLink} pl-7`}
        >
          +{counts.changes_requested} changes req.
        </Link>
      ) : null}
    </div>
  );
}

function GateLink({
  stationId,
  label,
  letter,
  count,
}: {
  stationId: string;
  label: string;
  letter: string;
  count: number;
}) {
  return (
    <Link
      to="/board"
      search={{ stationId }}
      aria-label={label}
      className={`${countLink} shrink-0`}
    >
      <Marker letter={letter} circle />
      {count}
    </Link>
  );
}

export function GateCounts({ row }: { row: LineCountRow }) {
  const { station, counts, inspector } = row;
  return (
    <div className="flex shrink-0 items-center gap-2">
      {inspector ? (
        <GateLink
          stationId={station.id}
          label={`Inspecting after ${station.name}: ${counts.inspecting}`}
          letter="I"
          count={counts.inspecting}
        />
      ) : null}
      <GateLink
        stationId={station.id}
        label={`Awaiting review after ${station.name}: ${counts.awaiting_review}`}
        letter="H"
        count={counts.awaiting_review}
      />
    </div>
  );
}
