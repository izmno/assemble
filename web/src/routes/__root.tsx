import type { QueryClient } from "@tanstack/react-query";
import {
  createRootRouteWithContext,
  type ErrorComponentProps,
  Outlet,
  useMatches,
} from "@tanstack/react-router";
import { useEffect } from "react";
import { ErrorState } from "@/components/error-state";
import { LoadingScreen } from "@/components/loading-screen";
import { NotFoundPage } from "@/components/not-found";
import { Toaster } from "@/components/ui/sonner";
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
  useEffect(() => {
    const titled = [...matches]
      .reverse()
      .find((match) => match.staticData.title);
    const title = titled?.staticData.title;
    document.title = title ? `${title} · Assemble` : "Assemble";
  }, [matches]);
  return null;
}

function RootError({ error, reset }: ErrorComponentProps) {
  return <ErrorState error={error} onRetry={reset} />;
}
