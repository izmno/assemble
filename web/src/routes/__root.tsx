import type { QueryClient } from "@tanstack/react-query";
import {
  createRootRouteWithContext,
  type ErrorComponentProps,
  Outlet,
  useMatches,
} from "@tanstack/react-router";
import { useEffect } from "react";
import { ErrorState } from "@/components/error-state";
import { fallbackItemTabTitle, itemTabTitle } from "@/components/item-number";
import { LoadingScreen } from "@/components/loading-screen";
import { NotFoundPage } from "@/components/not-found";
import { Toaster } from "@/components/ui/sonner";
import { useResolvedItem } from "@/lib/api/artifacts";
import { meQueryOptions } from "@/lib/api/me";
import type { User } from "@/lib/api/types";

export type RouterContext = {
  queryClient: QueryClient;
  user: User | null;
};

export const Route = createRootRouteWithContext<RouterContext>()({
  beforeLoad: async ({ context }) => {
    const user = await context.queryClient.ensureQueryData(meQueryOptions());
    return { user };
  },
  pendingComponent: LoadingScreen,
  errorComponent: RootError,
  notFoundComponent: NotFoundPage,
  component: RootComponent,
});

function RootComponent() {
  return (
    <>
      <DocumentTitle />
      <Outlet />
      <Toaster />
    </>
  );
}

function DocumentTitle() {
  const matches = useMatches();
  const itemMatch = matches.find(
    (match) => match.routeId === "/_authenticated/items/$itemId",
  );
  const itemId =
    itemMatch && typeof itemMatch.params.itemId === "string"
      ? itemMatch.params.itemId
      : undefined;

  if (itemId) return <ItemDocumentTitle itemId={itemId} />;
  return <RouteDocumentTitle />;
}

function RouteDocumentTitle() {
  const matches = useMatches();
  useEffect(() => {
    const titled = [...matches]
      .reverse()
      .find((match) => match.staticData.title);
    const title = titled?.staticData.title;
    document.title = title ? `${title} · Assemble` : "Assemble";
  }, [matches]);
  return null;
}

function ItemDocumentTitle({ itemId }: { itemId: string }) {
  const item = useResolvedItem(itemId);
  const title =
    item.data && !item.isPending && !item.isError
      ? itemTabTitle(item.data.number, item.data.title)
      : fallbackItemTabTitle;
  useEffect(() => {
    document.title = title;
  }, [title]);
  return null;
}

function RootError({ error, reset }: ErrorComponentProps) {
  return <ErrorState error={error} onRetry={reset} />;
}
