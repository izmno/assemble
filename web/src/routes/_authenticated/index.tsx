import { createFileRoute } from "@tanstack/react-router";
import { EmptyState } from "@/components/empty-state";

export const Route = createFileRoute("/_authenticated/")({
  staticData: { title: "Home" },
  component: HomePage,
});

function HomePage() {
  return (
    <EmptyState
      kicker="Assembly line"
      title="The line is quiet"
      description="Stations, artifacts, and reviews will show up here when a run is on the line. Nothing is in motion yet."
    />
  );
}
