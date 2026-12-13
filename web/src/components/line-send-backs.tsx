import {
  type RefObject,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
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
const drop = 28;
const pitch = 40;
const arrow = 6;

export type SendBackSelection = {
  fromStationId: string;
  toStationId: string;
};

type SendBackArc = SendBackSelection & {
  fromName: string;
  toName: string;
  count: number;
};

type DrawnArc = {
  fromStationId: string;
  toStationId: string;
  d: string;
  labelX: number;
  labelY: number;
};

type Layout = {
  depth: number;
  arcs: DrawnArc[];
};

export function visibleSendBacks(
  stations: Station[],
  sendBacks: SendBackCount[],
): SendBackArc[] {
  const byId = new Map(stations.map((station) => [station.id, station]));
  const arcs: SendBackArc[] = [];
  for (const entry of sendBacks) {
    if (entry.count < 1) continue;
    if (entry.fromStationId === entry.toStationId) continue;
    const from = byId.get(entry.fromStationId);
    const to = byId.get(entry.toStationId);
    if (!from || !to) continue;
    arcs.push({
      fromStationId: from.id,
      toStationId: to.id,
      fromName: from.name,
      toName: to.name,
      count: entry.count,
    });
  }
  return arcs;
}

export function LineSendBackArcs({
  stations,
  sendBacks,
  days,
  openArc,
  onOpen,
}: {
  stations: Station[];
  sendBacks: SendBackCount[];
  days: number;
  openArc: SendBackSelection | null;
  onOpen: (arc: SendBackSelection) => void;
}) {
  const arcs = useMemo(
    () => visibleSendBacks(stations, sendBacks),
    [stations, sendBacks],
  );
  const layerRef = useRef<HTMLDivElement>(null);
  const layout = useArcLayout(layerRef, arcs);
  const depth = arcs.length === 0 ? 0 : layout.depth;
  const drawn = layout.arcs.flatMap((item) => {
    const arc = arcs.find(
      (entry) =>
        entry.fromStationId === item.fromStationId &&
        entry.toStationId === item.toStationId,
    );
    return arc ? [{ ...arc, ...item }] : [];
  });

  return (
    <div ref={layerRef} data-send-backs style={{ height: depth }}>
      {drawn.length > 0 ? (
        <svg
          className="pointer-events-none absolute top-0 left-0 z-0 h-full w-full overflow-visible text-primary"
          aria-hidden="true"
          focusable="false"
        >
          {drawn.map((arc) => {
            const { stroke, tier } = thickness(arc.count);
            return (
              <g key={`${arc.fromStationId}-${arc.toStationId}`}>
                {/* biome-ignore lint/a11y/noStaticElementInteractions: the labelled button is the accessible control; this stroke is only a pointer target */}
                <path
                  d={arc.d}
                  fill="none"
                  stroke="transparent"
                  strokeWidth={16}
                  style={{ pointerEvents: "stroke", cursor: "pointer" }}
                  onClick={() =>
                    onOpen({
                      fromStationId: arc.fromStationId,
                      toStationId: arc.toStationId,
                    })
                  }
                />
                <path
                  d={arc.d}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth={stroke}
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  data-thickness={tier}
                />
              </g>
            );
          })}
        </svg>
      ) : null}
      {drawn.map((arc) => {
        const expanded =
          openArc?.fromStationId === arc.fromStationId &&
          openArc?.toStationId === arc.toStationId;
        return (
          <Button
            key={`${arc.fromStationId}-${arc.toStationId}`}
            type="button"
            id={arcButtonId(arc.fromStationId, arc.toStationId)}
            variant="outline"
            size="sm"
            className="absolute z-20 -translate-x-1/2 -translate-y-1/2 rounded-full bg-background"
            style={{ left: arc.labelX, top: arc.labelY }}
            aria-label={arcName(arc, days)}
            aria-haspopup="dialog"
            aria-expanded={expanded}
            onClick={() =>
              onOpen({
                fromStationId: arc.fromStationId,
                toStationId: arc.toStationId,
              })
            }
          >
            {arcLabel(arc.count, days)}
          </Button>
        );
      })}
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
            arcButtonId(current.fromStationId, current.toStationId),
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

function useArcLayout(
  layerRef: RefObject<HTMLDivElement | null>,
  arcs: SendBackArc[],
) {
  const [layout, setLayout] = useState<Layout>({ depth: 0, arcs: [] });
  const signatureRef = useRef("");
  const depthRef = useRef(0);

  useLayoutEffect(() => {
    const layer = layerRef.current;
    const root = layer?.parentElement;
    if (!layer || !root) return;

    const measure = () => {
      const current = arcs;
      const rootRect = root.getBoundingClientRect();
      const points = new Map<string, { x: number; y: number }>();
      for (const arc of current) {
        for (const id of [arc.fromStationId, arc.toStationId]) {
          if (points.has(id)) continue;
          const card = document.getElementById(`station-${id}`);
          if (!card) continue;
          const rect = card.getBoundingClientRect();
          points.set(id, {
            x: rect.left + rect.width / 2 - rootRect.left,
            y: rect.bottom - rootRect.top,
          });
        }
      }
      const measured = current.flatMap((arc) => {
        const from = points.get(arc.fromStationId);
        const to = points.get(arc.toStationId);
        if (!from || !to) return [];
        return [{ arc, from, to }];
      });
      const lanes = assignLanes(
        measured.map(({ from, to }) => ({
          left: Math.min(from.x, to.x),
          right: Math.max(from.x, to.x),
        })),
      );
      const drawn: DrawnArc[] = measured.map(({ arc, from, to }, index) => {
        const lane = lanes[index] ?? 0;
        const laneY = Math.max(from.y, to.y) + drop + lane * pitch;
        return {
          fromStationId: arc.fromStationId,
          toStationId: arc.toStationId,
          d: arcPath(from.x, from.y, to.x, to.y, laneY),
          labelX: (from.x + to.x) / 2,
          labelY: laneY,
        };
      });
      let lowest = 0;
      for (const arc of drawn) {
        lowest = Math.max(lowest, arc.labelY + 20);
      }
      const contentBottom = root.clientHeight - depthRef.current;
      const depth =
        drawn.length === 0
          ? 0
          : Math.max(0, Math.ceil(lowest + 8 - contentBottom));
      const signature = `${depth}|${drawn
        .map(
          (arc) =>
            `${arc.fromStationId}:${arc.toStationId}:${arc.d}:${arc.labelX}:${arc.labelY}`,
        )
        .join(";")}`;
      if (signature === signatureRef.current) return;
      signatureRef.current = signature;
      depthRef.current = depth;
      setLayout({ depth, arcs: drawn });
    };

    measure();
    const observer =
      typeof ResizeObserver === "undefined"
        ? null
        : new ResizeObserver(() => measure());
    observer?.observe(root);
    for (const arc of arcs) {
      const from = document.getElementById(`station-${arc.fromStationId}`);
      const to = document.getElementById(`station-${arc.toStationId}`);
      if (from) observer?.observe(from);
      if (to) observer?.observe(to);
    }
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [layerRef, arcs]);

  return layout;
}

function assignLanes(spans: { left: number; right: number }[]) {
  const lanes: { left: number; right: number }[][] = [];
  return spans.map((span) => {
    let lane = 0;
    for (; lane < lanes.length; lane += 1) {
      const row = lanes[lane] ?? [];
      const blocked = row.some(
        (other) => span.left <= other.right && other.left <= span.right,
      );
      if (!blocked) break;
    }
    if (!lanes[lane]) lanes.push([]);
    lanes[lane]?.push(span);
    return lane;
  });
}

function arcPath(
  x1: number,
  y1: number,
  x2: number,
  y2: number,
  laneY: number,
) {
  const tip = y2 + arrow;
  return [
    `M ${coord(x1)} ${coord(y1)}`,
    `L ${coord(x1)} ${coord(laneY)}`,
    `L ${coord(x2)} ${coord(laneY)}`,
    `L ${coord(x2)} ${coord(tip)}`,
    `M ${coord(x2 - arrow)} ${coord(tip)}`,
    `L ${coord(x2)} ${coord(y2)}`,
    `L ${coord(x2 + arrow)} ${coord(tip)}`,
  ].join(" ");
}

function coord(value: number) {
  return String(Math.round(value * 10) / 10);
}

function thickness(count: number): {
  stroke: number;
  tier: "thin" | "medium" | "thick";
} {
  if (count >= 5) return { stroke: 4, tier: "thick" };
  if (count >= 2) return { stroke: 2.5, tier: "medium" };
  return { stroke: 1.5, tier: "thin" };
}

function arcButtonId(fromStationId: string, toStationId: string) {
  return `send-back-${fromStationId}-${toStationId}`;
}

function arcLabel(count: number, days: number) {
  return `${count} sent back, ${days} ${days === 1 ? "day" : "days"}`;
}

function arcName(arc: SendBackArc, days: number) {
  const items = arc.count === 1 ? "item" : "items";
  return `${arc.count} ${items} sent back from ${arc.fromName} to ${arc.toName} in the last ${days} ${daysWord(days)}`;
}

function daysWord(days: number) {
  return days === 1 ? "day" : "days";
}

function windowDescription(days: number) {
  return `Last ${days} ${daysWord(days)}`;
}
