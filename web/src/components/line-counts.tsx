import { useQueries, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useCallback, useEffect, useState } from "react";
import { ClaimAccountHint } from "@/components/claim-account-hint";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import {
  getLineSummary,
  lineSummaryQueryKey,
  useLineSummary,
} from "@/lib/api/line";
import { getStationConfig, stationConfigKey } from "@/lib/api/stations";
import type {
  LineCounts,
  LineWorker,
  Station,
  StationConfig,
} from "@/lib/api/types";
import {
  claimAccountHint,
  lineClaimAccessibleName,
  lineClaimLabel,
  namedClaimAgent,
} from "@/lib/claim-display";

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
  inspectorKnown: boolean;
  inspectorEnabled: boolean;
  working: LineWorker[];
};

function countsFor(
  stations:
    | { stationId: string; counts: LineCounts; working?: LineWorker[] }[]
    | undefined,
  stationId: string,
): LineCounts {
  return (
    stations?.find((row) => row.stationId === stationId)?.counts ?? zeroCounts
  );
}

function workingFor(
  stations: { stationId: string; working?: LineWorker[] }[] | undefined,
  stationId: string,
): LineWorker[] {
  return stations?.find((row) => row.stationId === stationId)?.working ?? [];
}

function inspectorShown(query: ConfigState | undefined, inspecting: number) {
  if (inspecting > 0) return true;
  return query?.status === "success" && query.data?.inspector.enabled === true;
}

export function claimActive(entry: LineWorker, now: number) {
  const end = Date.parse(entry.expiresAt);
  return Number.isFinite(end) && end > now;
}

export function workerLabel(entry: LineWorker) {
  return lineClaimLabel(entry);
}

export function useLineCounts(
  stations: Station[],
  days: number,
  lineId?: string,
  enabled = true,
) {
  const summary = useLineSummary(days, lineId, enabled);
  const queryClient = useQueryClient();
  const [now, setNow] = useState(() => Date.now());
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
  const failed =
    summary.isError &&
    !(summary.error instanceof ApiError && summary.error.status === 401);
  const rows: LineCountRow[] = stations.map((station, index) => {
    const counts = countsFor(summary.data?.stations, station.id);
    const query = configs[index];
    const inspectorKnown = query?.status === "success";
    const working = workingFor(summary.data?.stations, station.id).filter(
      (entry) => claimActive(entry, Date.now()),
    );
    return {
      station,
      counts,
      inspector: ready && inspectorShown(query, counts.inspecting),
      inspectorKnown,
      inspectorEnabled:
        inspectorKnown && query?.data?.inspector.enabled === true,
      working,
    };
  });
  const waiting =
    ready && !failed && typeof summary.data?.inbox?.waiting === "number"
      ? summary.data.inbox.waiting
      : null;

  const refreshSummary = useCallback(() => {
    void getLineSummary(days, lineId)
      .then((data) => {
        queryClient.setQueryData(lineSummaryQueryKey(days, lineId), data);
      })
      .catch(() => {
        // Keep the last successful counts. Expired names are already hidden.
      });
  }, [days, lineId, queryClient]);

  const expiryKey = (summary.data?.stations ?? [])
    .flatMap((station) =>
      (station.working ?? []).map((entry) => entry.expiresAt),
    )
    .join("|");

  useEffect(() => {
    if (!ready || failed) return;
    const current = Math.max(now, Date.now());
    let soonest = Number.POSITIVE_INFINITY;
    if (expiryKey !== "") {
      for (const value of expiryKey.split("|")) {
        const end = Date.parse(value);
        if (Number.isFinite(end) && end > current && end < soonest) {
          soonest = end;
        }
      }
    }
    if (!Number.isFinite(soonest)) return;
    const remaining = Math.max(0, soonest - Date.now());
    const delay = Math.min(remaining, 2_147_483_647);
    const id = window.setTimeout(() => {
      setNow(Date.now());
      if (Date.now() >= soonest) refreshSummary();
    }, delay);
    return () => window.clearTimeout(id);
  }, [ready, failed, expiryKey, now, refreshSummary]);

  return {
    ready,
    failed,
    rows,
    waiting,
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

export function reviewPolicyText(row: LineCountRow) {
  if (!row.inspectorKnown) return null;
  return row.inspectorEnabled ? "Inspector, then a person" : "A person";
}

function WorkingNames({
  entries,
  claimRole,
}: {
  entries: LineWorker[];
  claimRole: LineWorker["role"];
}) {
  const visible = entries.filter((entry) => entry.role === claimRole);
  if (visible.length === 0) return null;
  return (
    <ul className="flex flex-col gap-1">
      {visible.map((entry) => {
        const named = namedClaimAgent(entry.agent);
        const visibleLabel = workerLabel(entry);
        return (
          <li
            key={`${entry.itemId}-${entry.role}-${entry.expiresAt}`}
            className="min-w-0 max-w-full"
          >
            <ClaimAccountHint
              hint={claimAccountHint(entry)}
              className="max-w-full min-w-0"
            >
              <Link
                to="/items/$itemId"
                params={{ itemId: entry.itemId }}
                aria-label={named ? lineClaimAccessibleName(entry) : undefined}
                className={`${countLink} min-w-0 max-w-full break-words whitespace-normal`}
              >
                {visibleLabel}
              </Link>
            </ClaimAccountHint>
          </li>
        );
      })}
    </ul>
  );
}

export function WorkerCounts({ row }: { row: LineCountRow }) {
  const { station, counts } = row;
  return (
    <div className="flex flex-col gap-1">
      <Link
        to="/board"
        search={{ stationId: station.id, project: "all" }}
        aria-label={`${counts.in_progress} building at ${station.name}`}
        className={countLink}
      >
        {counts.in_progress} building
      </Link>
      {counts.changes_requested > 0 ? (
        <Link
          to="/board"
          search={{ stationId: station.id, project: "all" }}
          aria-label={`${counts.changes_requested} changes requested at ${station.name}`}
          className={countLink}
        >
          {counts.changes_requested} changes requested
        </Link>
      ) : null}
      <WorkingNames entries={row.working} claimRole="builder" />
    </div>
  );
}

export function ReviewedByCounts({ row }: { row: LineCountRow }) {
  const { station, counts, inspector } = row;
  return (
    <div className="flex flex-col gap-1">
      {inspector ? (
        <Link
          to="/board"
          search={{ stationId: station.id, project: "all" }}
          aria-label={`${counts.inspecting} inspecting at ${station.name}`}
          className={countLink}
        >
          {counts.inspecting} inspecting
        </Link>
      ) : null}
      <Link
        to="/board"
        search={{ stationId: station.id, project: "all" }}
        aria-label={`${counts.awaiting_review} to review at ${station.name}`}
        className={countLink}
      >
        {counts.awaiting_review} to review
      </Link>
      <WorkingNames entries={row.working} claimRole="inspector" />
    </div>
  );
}
