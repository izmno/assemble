import { Link } from "@tanstack/react-router";
import { EmptyState } from "@/components/empty-state";
import { buttonVariants } from "@/components/ui/button";

export function NotFoundPage() {
  return (
    <EmptyState
      kicker="404"
      title="Page not found"
      description="That path is not part of Assemble."
    >
      <Link to="/" className={buttonVariants({ variant: "outline" })}>
        Back home
      </Link>
    </EmptyState>
  );
}
