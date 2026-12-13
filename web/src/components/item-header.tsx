import { Link } from "@tanstack/react-router";
import { ClaimBadge } from "@/components/claim-badge";
import { StatusChip } from "@/components/status-chip";
import { useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";

export function ItemHeader({ item }: { item: Item }) {
  const stations = useStations();
  const stationName =
    item.stationId == null
      ? "Inbox"
      : (stations.data?.stations.find(
          (station) => station.id === item.stationId,
        )?.name ?? null);

  return (
    <header className="flex flex-col gap-3">
      <Link
        to="/board"
        aria-label="Back to Board"
        className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        {"< Board"}
      </Link>
      <h1 className="text-2xl font-medium tracking-tight break-words">
        {item.title}
      </h1>
      <div className="flex flex-wrap items-center gap-2">
        {stationName ? (
          <p className="text-sm text-muted-foreground">{stationName}</p>
        ) : null}
        <StatusChip status={item.status} />
        <ClaimBadge claim={item.claim} />
      </div>
      {item.description ? (
        <p className="text-sm leading-6 break-words whitespace-pre-wrap">
          {item.description}
        </p>
      ) : null}
      {item.source ? (
        <p className="text-sm break-all">
          Source:{" "}
          <a
            href={item.source}
            target="_blank"
            rel="noopener noreferrer"
            className="text-primary underline-offset-4 hover:underline"
          >
            {item.source}
          </a>
        </p>
      ) : null}
    </header>
  );
}
