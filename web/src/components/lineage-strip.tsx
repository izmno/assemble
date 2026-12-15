import { useQueries } from "@tanstack/react-query";
import { cn } from "cn";
import { CheckIcon } from "lucide-react";
import { useId, useState } from "react";
import { ExactTime } from "@/components/exact-time";
import { useArtifacts } from "@/lib/api/artifacts";
import { listMessages, messagesQueryKey } from "@/lib/api/messages";
import { useItemSendBacks } from "@/lib/api/send-backs";
import { useStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item } from "@/lib/api/types";
import { formatDayMonth } from "@/lib/format";

export function versionState(
  row: { status: string; stationId: string },
  item: Item,
): "outdated" | "superseded" | "current" | "approved" {
  if (row.status === "outdated") return "outdated";
  if (row.status !== "current") return "superseded";
  if (row.stationId === (item.stationId ?? null) && item.status !== "done") {
    return "current";
  }
  return "approved";
}

function oldestFirst(rows: ArtifactSummary[]): ArtifactSummary[] {
  return [...rows].sort((a, b) => {
    if (a.createdAt === b.createdAt) return a.version - b.version;
    return a.createdAt < b.createdAt ? -1 : 1;
  });
}

function representative(rows: ArtifactSummary[]): ArtifactSummary | null {
  const newest = [...rows].sort((a, b) => {
    if (a.createdAt === b.createdAt) return b.version - a.version;
    return a.createdAt < b.createdAt ? 1 : -1;
  });
  return newest.find((row) => row.status === "current") ?? newest[0] ?? null;
}

function stepName(name: string, row: ArtifactSummary | null, item: Item) {
  if (!row) return `${name}, not reached`;
  return `${name}, version ${row.version}, ${versionState(row, item)}`;
}

function reasonFrom(
  messages: { body: string; createdAt: string }[] | undefined,
  fromStationId: string,
  at: string,
): string | null {
  if (!messages) return null;
  const prefix = `Sent back from station ${fromStationId} after v`;
  const atMs = Date.parse(at);
  let best: { body: string; distance: number } | null = null;
  for (const message of messages) {
    if (!message.body.startsWith(prefix)) continue;
    const created = Date.parse(message.createdAt);
    const distance = Math.abs(
      (Number.isNaN(created) ? Number.POSITIVE_INFINITY : created) -
        (Number.isNaN(atMs) ? 0 : atMs),
    );
    if (!best || distance < best.distance) {
      best = { body: message.body, distance };
    }
  }
  if (!best) return null;
  const splitAt = best.body.search(/\n[ \t]*\n/);
  if (splitAt < 0) return null;
  const reason = best.body.slice(splitAt).trim();
  return reason === "" ? null : reason;
}

type Arrow = {
  key: string;
  from: number;
  to: number;
  at: string;
  label: string;
  reason: string | null;
};

function reasonDomId(key: string) {
  return `lineage-reason-${key.replace(/[^A-Za-z0-9_-]/g, "")}`;
}

// Each row is tall enough for the label and the exact-time tooltip under it.
const arrowPitch = 52;

export function LineageStrip({
  item,
  selectedStationId,
  onSelectStation,
  onSelectVersion,
}: {
  item: Item;
  selectedStationId: string | null;
  onSelectStation: (stationId: string) => void;
  onSelectVersion: (stationId: string, version: number) => void;
}) {
  const stations = useStations();
  const list = useArtifacts(item.id);
  const history = useItemSendBacks(item.id, item.stationId != null);
  const inbox = item.stationId == null;
  const line =
    !inbox && stations.isSuccess
      ? [...stations.data.stations].sort((a, b) => a.position - b.position)
      : [];
  const showVersions = list.isSuccess;
  const showArrows = list.isSuccess && history.isSuccess;
  const onLine = new Set(line.map((station) => station.id));
  const recorded = showArrows ? (history.data?.sendBacks ?? []) : [];
  const targets = [
    ...new Set(
      recorded
        .filter(
          (row) =>
            onLine.has(row.fromStationId) && onLine.has(row.targetStationId),
        )
        .map((row) => row.targetStationId),
    ),
  ];
  const messageQueries = useQueries({
    queries: targets.map((station) => ({
      queryKey: messagesQueryKey(item.id, station),
      queryFn: () => listMessages(item.id, station),
      retry: false,
    })),
  });
  const markerRaw = useId().replace(/:/g, "");
  const [openKey, setOpenKey] = useState<string | null>(null);

  if (line.length === 0) return null;

  const byStation = new Map<string, ArtifactSummary[]>();
  if (showVersions) {
    for (const row of list.data?.artifacts ?? []) {
      const group = byStation.get(row.stationId);
      if (group) group.push(row);
      else byStation.set(row.stationId, [row]);
    }
  }
  const position = new Map(line.map((station, index) => [station.id, index]));
  const arrows: Arrow[] = [];
  recorded.forEach((row, index) => {
    const from = position.get(row.fromStationId);
    const to = position.get(row.targetStationId);
    const day = formatDayMonth(row.at);
    if (from === undefined || to === undefined || !day) return;
    const queryIndex = targets.indexOf(row.targetStationId);
    arrows.push({
      key: `${index}-${row.fromStationId}-${row.targetStationId}`,
      from,
      to,
      at: row.at,
      label: `sent back ${day}`,
      reason: reasonFrom(
        messageQueries[queryIndex]?.data?.messages,
        row.fromStationId,
        row.at,
      ),
    });
  });
  const open = arrows.find((arrow) => arrow.key === openKey) ?? null;
  const count = line.length;

  return (
    <nav aria-label="Lineage" className="overflow-x-auto">
      <div className="w-max min-w-full">
        <ol
          className="grid w-full gap-2"
          style={{
            gridTemplateColumns: `repeat(${count}, minmax(8.5rem, 1fr))`,
          }}
        >
          {line.map((station) => {
            const rows = showVersions
              ? oldestFirst(byStation.get(station.id) ?? [])
              : null;
            const selected = station.id === selectedStationId;
            return (
              <li key={station.id} className="min-w-0">
                <button
                  type="button"
                  aria-label={
                    rows == null
                      ? station.name
                      : stepName(station.name, representative(rows), item)
                  }
                  aria-current={selected ? "true" : undefined}
                  className={cn(
                    "flex h-full w-full flex-col items-start gap-1 rounded-lg border px-3 py-2 text-left text-sm",
                    "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
                    selected
                      ? "border-foreground bg-muted"
                      : "border-border bg-background hover:bg-muted/60",
                  )}
                  onClick={(event) => {
                    const target = event.target;
                    const node =
                      target instanceof Element
                        ? target
                        : target instanceof Node
                          ? target.parentElement
                          : null;
                    const marked = node
                      ?.closest("[data-version]")
                      ?.getAttribute("data-version");
                    if (marked) {
                      onSelectVersion(station.id, Number(marked));
                      return;
                    }
                    onSelectStation(station.id);
                  }}
                >
                  <span className="font-medium">{station.name}</span>
                  {rows == null ? null : rows.length === 0 ? (
                    <span className="text-xs text-muted-foreground">
                      not reached
                    </span>
                  ) : (
                    rows.map((row) => {
                      const state = versionState(row, item);
                      return (
                        <span
                          key={row.version}
                          data-version={row.version}
                          className={cn(
                            "inline-flex items-center gap-1 text-xs text-muted-foreground",
                            state === "outdated" && "line-through",
                          )}
                        >
                          {`v${row.version}`}
                          {state === "approved" ? (
                            <>
                              <CheckIcon
                                aria-hidden="true"
                                className="size-3.5"
                              />
                              <span className="sr-only">approved</span>
                            </>
                          ) : (
                            <span>{state}</span>
                          )}
                        </span>
                      );
                    })
                  )}
                </button>
              </li>
            );
          })}
        </ol>
        {arrows.length > 0 ? (
          <div
            className="relative mt-2 w-full"
            style={{ height: arrows.length * arrowPitch }}
          >
            <svg
              className="pointer-events-none absolute inset-0 h-full w-full text-muted-foreground"
              aria-hidden="true"
              focusable="false"
            >
              <defs>
                <marker
                  id={markerRaw}
                  markerWidth="8"
                  markerHeight="8"
                  refX="7"
                  refY="4"
                  orient="auto"
                >
                  <path d="M0,0 L8,4 L0,8 Z" fill="currentColor" />
                </marker>
              </defs>
              {arrows.map((arrow, index) => {
                if (arrow.from === arrow.to) return null;
                const y = index * arrowPitch + 10;
                const x1 = ((arrow.from + 0.5) / count) * 100;
                const x2 = ((arrow.to + 0.5) / count) * 100;
                return (
                  <line
                    key={arrow.key}
                    x1={`${x1}%`}
                    y1={y}
                    x2={`${x2}%`}
                    y2={y}
                    stroke="currentColor"
                    strokeWidth="1.5"
                    markerEnd={`url(#${markerRaw})`}
                  />
                );
              })}
            </svg>
            {arrows.map((arrow, index) => {
              const mid = ((arrow.from + arrow.to + 1) / 2 / count) * 100;
              const descId = reasonDomId(arrow.key);
              return (
                <span key={arrow.key}>
                  {/* biome-ignore lint/a11y/noStaticElementInteractions: the button is the control; this only keeps the reason visible across the date */}
                  <span
                    className="absolute z-10 -translate-x-1/2 whitespace-nowrap bg-background px-1 text-xs text-muted-foreground"
                    style={{ left: `${mid}%`, top: index * arrowPitch }}
                    onMouseEnter={() => setOpenKey(arrow.key)}
                    onMouseLeave={() =>
                      setOpenKey((current) =>
                        current === arrow.key ? null : current,
                      )
                    }
                  >
                    <button
                      type="button"
                      tabIndex={0}
                      className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                      aria-label={arrow.label}
                      aria-describedby={arrow.reason ? descId : undefined}
                      onFocus={() => setOpenKey(arrow.key)}
                      onBlur={() =>
                        setOpenKey((current) =>
                          current === arrow.key ? null : current,
                        )
                      }
                    >
                      sent back
                    </button>{" "}
                    <ExactTime value={arrow.at} />
                  </span>
                  {arrow.reason && openKey !== arrow.key ? (
                    <span id={descId} className="sr-only">
                      {arrow.reason}
                    </span>
                  ) : null}
                </span>
              );
            })}
          </div>
        ) : null}
        {open?.reason ? (
          <p
            id={reasonDomId(open.key)}
            role="tooltip"
            className="px-1 pt-1 text-xs text-muted-foreground"
          >
            {open.reason}
          </p>
        ) : null}
      </div>
    </nav>
  );
}
