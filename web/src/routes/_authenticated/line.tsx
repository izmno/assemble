import { createFileRoute } from "@tanstack/react-router";
import { EmptyState } from "@/components/empty-state";

export const Route = createFileRoute("/_authenticated/line")({
  staticData: { title: "Line" },
  component: LinePage,
});

function LinePage() {
  return (
    <EmptyState
      kicker="Stations"
      title="Line"
      description="No stations yet. The assembly line will appear here once a pipeline is configured."
    />
  );
}
