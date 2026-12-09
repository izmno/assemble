import { createFileRoute } from "@tanstack/react-router";
import { EmptyState } from "@/components/empty-state";

export const Route = createFileRoute("/_authenticated/board")({
  staticData: { title: "Board" },
  component: BoardPage,
});

function BoardPage() {
  return (
    <EmptyState
      kicker="Reviews"
      title="Board"
      description="Nothing to review. Requests from the line will collect here."
    />
  );
}
