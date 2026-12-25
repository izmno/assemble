import { createFileRoute, Link } from "@tanstack/react-router";
import { ConfigureStationPage } from "@/components/configure-station-panel";
import { ErrorState } from "@/components/error-state";
import { ApiError } from "@/lib/api/errors";
import { useStationConfig, useStations } from "@/lib/api/stations";

export const Route = createFileRoute("/_authenticated/line/$stationId")({
  staticData: { title: "Station" },
  component: StationConfigRoute,
});

function StationConfigRoute() {
  const { stationId } = Route.useParams();
  const stations = useStations();
  const config = useStationConfig(stationId);
  const rows = stations.data?.stations ?? [];
  const station = rows.find((row) => row.id === stationId) ?? null;
  const missing =
    (stations.isSuccess && station === null) ||
    (config.error instanceof ApiError && config.error.status === 404);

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

  const index = rows.findIndex((row) => row.id === station.id);
  const previous = index > 0 ? rows[index - 1] : undefined;
  const takes = previous ? previous.artifact : "Inbox item";

  return <ConfigureStationPage station={station} takes={takes} />;
}
