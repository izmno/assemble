import {
  createMemoryHistory,
  createRouter,
  type RouterHistory,
} from "@tanstack/react-router";
import { meQueryKey } from "@/lib/api/me";
import { createQueryClient } from "@/lib/query-client";
import { sanitizeRedirect } from "@/lib/redirect";
import { routeTree } from "./routeTree.gen";

export function createAppRouter(
  queryClient: ReturnType<typeof createQueryClient>,
  history?: RouterHistory,
) {
  return createRouter({
    routeTree,
    history,
    context: { queryClient, user: null },
    defaultPreload: "intent",
    defaultPendingMs: 1_000,
    scrollRestoration: true,
  });
}

export type AppRouter = ReturnType<typeof createAppRouter>;

export function createAppState(history?: RouterHistory) {
  const holder: { router?: AppRouter } = {};
  const queryClient = createQueryClient(() => {
    const router = holder.router;
    if (!router) return;
    queryClient.setQueryData(meQueryKey, null);
    void router.navigate({
      to: "/sign-in",
      search: { redirect: sanitizeRedirect(router.state.location.href) },
      replace: true,
    });
  });
  const router = createAppRouter(queryClient, history);
  holder.router = router;
  return { queryClient, router };
}

export function createTestHistory(initialPath: string) {
  return createMemoryHistory({ initialEntries: [initialPath] });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: AppRouter;
  }
  interface StaticDataRouteOption {
    title?: string;
  }
}
