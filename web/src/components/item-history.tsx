import { type ReactNode, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { useArtifacts } from "@/lib/api/artifacts";
import { useItemDecisions } from "@/lib/api/decisions";
import { useAllStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item, ItemDecision } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { historySubmissionText } from "@/lib/version-attribution";

const pageSize = 20;

type Entry = {
  key: string;
  at: string;
  // Breaks ties at the same instant: a decision follows the version it was
  // made on, and both follow the creation.
  rank: number;
  text: string;
};

function person(name: string) {
  return name.trim() === "" ? "Someone" : name;
}

function decisionText(row: ItemDecision, station: (id: string) => string) {
  const who = person(row.decidedBy);
  const reason = row.comment ? `: "${row.comment}"` : "";
  if (row.decision === "approve") {
    return `${who} approved v${row.artifactVersion} at ${station(row.stationId)}${reason}`;
  }
  if (row.decision === "request_changes") {
    return `${who} requested changes on v${row.artifactVersion} at ${station(row.stationId)}${reason}`;
  }
  return `${who} sent back v${row.artifactVersion} from ${station(row.stationId)} to ${station(row.targetStationId ?? "")}${reason}`;
}

function versionText(row: ArtifactSummary, station: (id: string) => string) {
  return historySubmissionText(row, station(row.stationId), person);
}

function newestFirst(a: Entry, b: Entry) {
  const diff = Date.parse(b.at) - Date.parse(a.at);
  if (diff !== 0 && !Number.isNaN(diff)) return diff;
  return b.rank - a.rank;
}

export function ItemHistory({ item }: { item: Item }) {
  const decisions = useItemDecisions(item.id);
  const artifacts = useArtifacts(item.id);
  const stations = useAllStations();
  const [limit, setLimit] = useState(pageSize);
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = decisions;

  const names = new Map(
    (stations.data?.stations ?? []).map((row) => [row.id, row.name]),
  );
  const station = (id: string) => names.get(id) ?? "an unknown station";
  const loaded = decisions.data?.pages.flatMap((page) => page.decisions) ?? [];
  const entries: Entry[] = [
    {
      key: "created",
      at: item.createdAt,
      rank: 0,
      text: `${person(item.createdBy)} created the item`,
    },
    ...(artifacts.data?.artifacts ?? []).map((row) => ({
      key: `version-${row.stationId}-${row.version}`,
      at: row.createdAt,
      rank: 1,
      text: versionText(row, station),
    })),
    ...loaded.map((row, index) => ({
      key: `decision-${index}`,
      at: row.at,
      rank: 2,
      text: decisionText(row, station),
    })),
  ].sort(newestFirst);

  // While older decisions are still on the server, anything older than the
  // last one read could be out of order, so it waits for the next page.
  const oldest = loaded.at(-1);
  const ready =
    hasNextPage && oldest
      ? entries.filter((entry) => Date.parse(entry.at) >= Date.parse(oldest.at))
      : entries;
  const needMore = Boolean(hasNextPage) && ready.length < limit;

  useEffect(() => {
    if (needMore && !isFetchingNextPage) void fetchNextPage();
  }, [needMore, isFetchingNextPage, fetchNextPage]);

  const headingId = `history-${item.id}`;
  let body: ReactNode;
  if (decisions.isPending || artifacts.isPending) {
    body = (
      <p role="status" className="text-sm text-muted-foreground">
        Loading history…
      </p>
    );
  } else if (decisions.isError || artifacts.isError) {
    body = (
      <div className="flex flex-col items-start gap-2">
        <p className="text-sm text-destructive">Could not load the history.</p>
        <Button
          type="button"
          variant="outline"
          aria-label="Retry history"
          onClick={() => {
            if (decisions.isError) void decisions.refetch();
            if (artifacts.isError) void artifacts.refetch();
          }}
        >
          Retry
        </Button>
      </div>
    );
  } else {
    body = (
      <>
        <ol aria-labelledby={headingId} className="flex flex-col">
          {ready.slice(0, limit).map((entry) => (
            <li
              key={entry.key}
              className="flex min-w-0 gap-3 border-b border-border py-2 text-sm last:border-b-0"
            >
              <time
                dateTime={entry.at}
                className="shrink-0 text-muted-foreground tabular-nums"
              >
                {formatLastSaved(entry.at)}
              </time>
              <span className="min-w-0 max-w-full break-words [overflow-wrap:anywhere]">
                {entry.text}
              </span>
            </li>
          ))}
        </ol>
        {ready.length > limit || hasNextPage ? (
          <Button
            type="button"
            variant="outline"
            className="w-fit"
            disabled={needMore}
            onClick={() => setLimit((current) => current + pageSize)}
          >
            Show more
          </Button>
        ) : null}
      </>
    );
  }

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-3">
      <h2 id={headingId} className="text-lg font-medium tracking-tight">
        History
      </h2>
      {body}
    </section>
  );
}
