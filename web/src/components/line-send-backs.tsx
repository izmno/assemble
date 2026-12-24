import { useRef } from "react";
import { StatusChip } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { ApiError } from "@/lib/api/errors";
import { useLineSendBacks } from "@/lib/api/line";
import type { SendBackCount, SendBackEntry, Station } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

const windowSelectId = "line-window";

export type SendBackSelection = {
  fromStationId: string;
  toStationId: string;
};

type SendBackPair = SendBackSelection & {
  fromName: string;
  toName: string;
  count: number;
};

export function visibleSendBacks(
  stations: Station[],
  sendBacks: SendBackCount[],
): SendBackPair[] {
  const byId = new Map(stations.map((station) => [station.id, station]));
  const pairs: SendBackPair[] = [];
  for (const entry of sendBacks) {
    if (entry.count < 1) continue;
    if (entry.fromStationId === entry.toStationId) continue;
    const from = byId.get(entry.fromStationId);
    const to = byId.get(entry.toStationId);
    if (!from || !to) continue;
    pairs.push({
      fromStationId: from.id,
      toStationId: to.id,
      fromName: from.name,
      toName: to.name,
      count: entry.count,
    });
  }
  return pairs;
}

export function outgoingSendBacks(
  stations: Station[],
  sendBacks: SendBackCount[],
  fromStationId: string,
): SendBackPair[] {
  const position = new Map(
    stations.map((station) => [station.id, station.position]),
  );
  return visibleSendBacks(stations, sendBacks)
    .filter((entry) => entry.fromStationId === fromStationId)
    .sort(
      (left, right) =>
        (position.get(left.toStationId) ?? 0) -
        (position.get(right.toStationId) ?? 0),
    );
}

export function LineStationSendBacks({
  station,
  stations,
  sendBacks,
  days,
  openPair,
  onOpen,
}: {
  station: Station;
  stations: Station[];
  sendBacks: SendBackCount[];
  days: number;
  openPair: SendBackSelection | null;
  onOpen: (pair: SendBackSelection) => void;
}) {
  const outgoing = outgoingSendBacks(stations, sendBacks, station.id);
  if (outgoing.length === 0) return null;
  return (
    <div className="mt-2 flex flex-col gap-1">
      <p className="text-xs font-medium text-muted-foreground">Sent back to</p>
      <ul className="flex flex-col gap-1">
        {outgoing.map((entry) => {
          const expanded =
            openPair?.fromStationId === entry.fromStationId &&
            openPair?.toStationId === entry.toStationId;
          return (
            <li key={entry.toStationId}>
              <Button
                type="button"
                id={sendBackButtonId(entry.fromStationId, entry.toStationId)}
                variant="outline"
                size="sm"
                className="h-auto w-full justify-between gap-2 whitespace-normal py-1 text-left"
                aria-label={sendBackName(entry, days)}
                aria-haspopup="dialog"
                aria-expanded={expanded}
                onClick={() =>
                  onOpen({
                    fromStationId: entry.fromStationId,
                    toStationId: entry.toStationId,
                  })
                }
              >
                <span className="min-w-0 break-words">{entry.toName}</span>
                <span className="shrink-0 tabular-nums">{entry.count}</span>
              </Button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export function LineWindowPicker({
  days,
  onChange,
}: {
  days: number;
  onChange: (days: number) => void;
}) {
  return (
    <div className="flex justify-end">
      <div className="flex items-center gap-2">
        <label htmlFor={windowSelectId} className="text-sm font-medium">
          Window
        </label>
        <select
          id={windowSelectId}
          value={days}
          className="h-8 rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
          onChange={(event) => onChange(Number(event.target.value))}
        >
          {Array.from({ length: 30 }, (_, index) => {
            const value = index + 1;
            return (
              <option key={value} value={value}>
                {`${value} ${value === 1 ? "day" : "days"}`}
              </option>
            );
          })}
        </select>
      </div>
    </div>
  );
}

export function LineSendBackDialog({
  arc,
  stations,
  days,
  onClose,
}: {
  arc: SendBackSelection | null;
  stations: Station[];
  days: number;
  onClose: () => void;
}) {
  const last = useRef(arc);
  if (arc) last.current = arc;
  const shown = arc ?? last.current;
  const query = useLineSendBacks(
    {
      fromStationId: arc?.fromStationId ?? "",
      toStationId: arc?.toStationId ?? "",
      days,
    },
    arc !== null,
  );
  if (!shown) return null;
  const fromName =
    stations.find((station) => station.id === shown.fromStationId)?.name ?? "";
  const toName =
    stations.find((station) => station.id === shown.toStationId)?.name ?? "";

  return (
    <Dialog
      open={arc !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        showClose
        onCloseAutoFocus={(event) => {
          const current = last.current;
          if (!current) return;
          event.preventDefault();
          const button = document.getElementById(
            sendBackButtonId(current.fromStationId, current.toStationId),
          );
          if (button instanceof HTMLElement) {
            button.focus();
            return;
          }
          document.getElementById(windowSelectId)?.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>{`Sent back from ${fromName} to ${toName}`}</DialogTitle>
          <DialogDescription>{windowDescription(days)}</DialogDescription>
        </DialogHeader>
        <SendBackBody
          pending={query.isPending || (query.isFetching && !query.data)}
          error={query.error}
          isError={query.isError}
          entries={query.data?.sendBacks}
          onRetry={() => {
            void query.refetch();
          }}
        />
      </DialogContent>
    </Dialog>
  );
}

function SendBackBody({
  pending,
  error,
  isError,
  entries,
  onRetry,
}: {
  pending: boolean;
  error: unknown;
  isError: boolean;
  entries: SendBackEntry[] | undefined;
  onRetry: () => void;
}) {
  if (pending) {
    return (
      <p role="status" className="mt-4 text-sm text-muted-foreground">
        Loading send-backs…
      </p>
    );
  }
  if (isError) {
    if (error instanceof ApiError && error.status === 401) return null;
    return (
      <div className="mt-4 flex flex-wrap items-center gap-3">
        <p role="alert" className="text-sm text-destructive">
          Could not load the send-backs.
        </p>
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          Retry
        </Button>
      </div>
    );
  }
  if (!entries || entries.length === 0) {
    return (
      <p className="mt-4 text-sm text-muted-foreground">
        No send-backs in this window.
      </p>
    );
  }
  const seen = new Map<string, number>();
  return (
    <ul className="mt-4 flex max-h-80 flex-col overflow-y-auto">
      {entries.map((entry) => {
        const key = sendBackEntryKey(entry, seen);
        return (
          <li
            key={key}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-foreground/10 py-2 last:border-b-0"
          >
            <span className="min-w-0 flex-1 font-medium break-words">
              {entry.title}
            </span>
            <StatusChip status={entry.status} />
            <time dateTime={entry.at} className="text-sm text-muted-foreground">
              {formatLastSaved(entry.at)}
            </time>
          </li>
        );
      })}
    </ul>
  );
}

function sendBackEntryKey(entry: SendBackEntry, seen: Map<string, number>) {
  const base = `${entry.itemId}:${entry.at}:${entry.status}:${entry.title}`;
  const count = seen.get(base) ?? 0;
  seen.set(base, count + 1);
  return count === 0 ? base : `${base}:${count}`;
}

function sendBackButtonId(fromStationId: string, toStationId: string) {
  return `send-back-${fromStationId}-${toStationId}`;
}

function sendBackName(pair: SendBackPair, days: number) {
  return `${pair.fromName} sent back to ${pair.toName}: ${pair.count} in the last ${days} ${daysWord(days)}`;
}

function daysWord(days: number) {
  return days === 1 ? "day" : "days";
}

function windowDescription(days: number) {
  return `Last ${days} ${daysWord(days)}`;
}
