import { createFileRoute, Link } from "@tanstack/react-router";
import { ConfigureStationPage } from "@/components/configure-station-panel";
import { ErrorState } from "@/components/error-state";
import { ApiError } from "@/lib/api/errors";
import { useLines } from "@/lib/api/lines";
import { useAllStations, useStationConfig } from "@/lib/api/stations";
import { previousStationTakes, stationLineId } from "@/lib/station-label";

export const Route = createFileRoute("/_authenticated/line/$stationId")({
  staticData: { title: "Station" },
  component: StationConfigRoute,
});

function StationConfigRoute() {
  const { stationId } = Route.useParams();
  const stations = useAllStations();
  const lines = useLines();
  const config = useStationConfig(stationId);
  const rows = stations.data?.stations ?? [];
  const lineRows = lines.data?.lines ?? [];
  const station = rows.find((row) => row.id === stationId) ?? null;
  const missing =
    (stations.isSuccess && station === null) ||
    (config.error instanceof ApiError && config.error.status === 404);

  if (stations.isPending || (station !== null && lines.isPending)) {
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

  if (missing || !station) {
    return (
      <div className="flex flex-col gap-3">
        <h1 className="text-2xl font-medium tracking-tight">
          Station not found
        </h1>
        <Link
          to="/line"
          className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          Line
        </Link>
      </div>
    );
  }

  if (lines.isPending) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        Loading stations…
      </p>
    );
  }

  if (lines.isError) {
    return (
      <ErrorState
        error={lines.error}
        onRetry={() => {
          void lines.refetch();
        }}
      />
    );
  }

  const takes = previousStationTakes(station, rows, lineRows);
  const currentLineId = stationLineId(station, lineRows);
  const lineName =
    lineRows.length > 1
      ? (lineRows.find((line) => line.id === currentLineId)?.name ?? null)
      : null;

  return (
    <ConfigureStationPage
      station={station}
      takes={takes}
      lineName={lineName}
      lineId={currentLineId}
      lineCount={lineRows.length}
    />
  );
}
