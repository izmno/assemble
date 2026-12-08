import { createFileRoute } from "@tanstack/react-router";
import { NotFoundPage } from "@/components/not-found";

export const Route = createFileRoute("/_authenticated/$")({
  staticData: { title: "Not found" },
  component: NotFoundPage,
});
