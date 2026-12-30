import { cn } from "cn";
import { CheckIcon } from "lucide-react";
import { useState } from "react";
import { statusLabel } from "@/components/status-chip";
import { useArtifacts } from "@/lib/api/artifacts";
import { useItemSendBacks } from "@/lib/api/send-backs";
import type { ArtifactSummary, Item } from "@/lib/api/types";
import { formatDayMonth } from "@/lib/format";
import { useItemStations } from "@/lib/item-line";
import { useWideScreen } from "@/lib/use-wide-screen";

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

export function useLineageShown(item: Item) {
  const stations = useItemStations(item);
  return stations.stationsReady && stations.lineStations.length > 0;
}

function latestTime(values: string[]): number | null {
  let latest: number | null = null;
  for (const value of values) {
    const at = Date.parse(value);
    if (Number.isNaN(at)) continue;
    if (latest == null || at > latest) latest = at;
  }
  return latest;
}

function sendBackLine(
  sendBacks: { fromStationId: string; at: string }[],
  artifacts: ArtifactSummary[],
  stations: { id: string; name: string }[],
): string | null {
  if (sendBacks.length === 0) return null;
  const latestBack = [...sendBacks].sort((a, b) => {
    const left = Date.parse(a.at);
    const right = Date.parse(b.at);
    if (Number.isNaN(left) && Number.isNaN(right)) return 0;
    if (Number.isNaN(left)) return 1;
    if (Number.isNaN(right)) return -1;
    return right - left;
  })[0];
  if (!latestBack) return null;
  const backAt = Date.parse(latestBack.at);
  if (Number.isNaN(backAt)) return null;
  const submitted = latestTime(artifacts.map((row) => row.createdAt));
  if (submitted != null && backAt <= submitted) return null;
  const name = stations.find(
    (station) => station.id === latestBack.fromStationId,
  )?.name;
  const day = formatDayMonth(latestBack.at);
  if (!name || !day) return null;
  return `Sent back from ${name} on ${day}`;
}

function stepWords(item: Item): string {
  if (item.status === "rejected") return "Rejected";
  return statusLabel(item.status);
}

export function LineageStrip({
  item,
  selectedStationId,
  onSelectStation,
}: {
  item: Item;
  selectedStationId: string | null;
  onSelectStation: (stationId: string) => void;
}) {
  const wide = useWideScreen();
  const stations = useItemStations(item);
  const list = useArtifacts(item.id);
  const history = useItemSendBacks(item.id, stations.stationsReady);
  const [expanded, setExpanded] = useState(false);
  const line = stations.lineStations;

  if (line.length === 0) return null;

  const inbox = item.stationId == null;
  const done = item.status === "done";
  const rejected = item.status === "rejected";
  const documentsKnown = list.isSuccess;
  const documented = new Set(
    documentsKnown
      ? (list.data?.artifacts ?? []).map((row) => row.stationId)
      : [],
  );
  const currentIndex = line.findIndex(
    (station) => station.id === item.stationId,
  );
  const words = stepWords(item);
  const returned =
    history.isSuccess && list.isSuccess
      ? sendBackLine(
          history.data?.sendBacks ?? [],
          list.data?.artifacts ?? [],
          line,
        )
      : null;

  const currentStation = currentIndex >= 0 ? line[currentIndex] : undefined;
  const shortName = inbox ? "Inbox" : (currentStation?.name ?? "this station");
  const shortCount =
    !inbox && currentIndex >= 0
      ? `${currentIndex + 1} of ${line.length}`
      : null;
  const showList = wide || expanded;

  const steps = (
    <div className="flex w-max min-w-full items-center gap-3">
      {inbox ? (
        <span className="shrink-0 text-sm font-medium">Inbox</span>
      ) : null}
      {inbox && rejected ? (
        <span className="shrink-0 text-sm font-medium">Rejected</span>
      ) : null}
      <ol className="flex items-center gap-2">
        {line.map((station, index) => {
          const current = !inbox && station.id === item.stationId;
          const finished =
            done || (!inbox && currentIndex >= 0 && index < currentIndex);
          const reading = station.id === selectedStationId;
          const hasDocument = documented.has(station.id);
          const choosable = !documentsKnown || current || hasDocument;
          const label = current ? `${station.name}, ${words}` : station.name;
          return (
            <li key={station.id} className="min-w-0 max-w-full">
              <button
                type="button"
                aria-label={label}
                aria-current={reading ? "true" : undefined}
                disabled={!choosable}
                className={cn(
                  "inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md px-1.5 py-1 text-sm",
                  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
                  reading && "underline underline-offset-4",
                  !choosable && "cursor-not-allowed opacity-60",
                )}
                onClick={() => {
                  if (!choosable) return;
                  onSelectStation(station.id);
                }}
              >
                {finished ? (
                  <CheckIcon aria-hidden="true" className="size-3.5" />
                ) : current ? (
                  <span
                    aria-hidden="true"
                    className="size-2.5 rounded-full bg-foreground"
                  />
                ) : (
                  <span
                    aria-hidden="true"
                    className="size-2.5 rounded-full border border-muted-foreground"
                  />
                )}
                <span className="min-w-0 font-medium break-words [overflow-wrap:anywhere]">
                  {station.name}
                </span>
                {current ? <span>{words}</span> : null}
              </button>
            </li>
          );
        })}
      </ol>
    </div>
  );

  return (
    <nav aria-label="Lineage" className="min-w-0 overflow-x-auto">
      {wide ? null : (
        <button
          type="button"
          aria-expanded={expanded}
          aria-label={
            inbox
              ? "Inbox"
              : `${shortName}, ${shortCount ?? ""}, ${words}`.replace(
                  ", ,",
                  ",",
                )
          }
          className="flex w-full flex-col items-start gap-0.5 rounded-md px-1 py-1 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={() => setExpanded((current) => !current)}
        >
          <span className="inline-flex items-center gap-1.5 text-sm font-medium">
            {inbox ? null : (
              <span
                aria-hidden="true"
                className="size-2.5 rounded-full bg-foreground"
              />
            )}
            <span className="break-words [overflow-wrap:anywhere]">
              {shortName}
            </span>
            {shortCount ? (
              <span className="font-normal text-muted-foreground">
                {shortCount}
              </span>
            ) : null}
          </span>
          {inbox ? null : (
            <span className="text-sm text-muted-foreground">{words}</span>
          )}
        </button>
      )}
      {showList ? steps : null}
      {returned ? (
        <p className="mt-2 text-sm text-muted-foreground">{returned}</p>
      ) : null}
    </nav>
  );
}
