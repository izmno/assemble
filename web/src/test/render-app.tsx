import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { render } from "@testing-library/react";
import { createAppState, createTestHistory } from "@/router";

export function renderApp(initialPath = "/") {
  const { queryClient, router } = createAppState(
    createTestHistory(initialPath),
  );
  queryClient.setDefaultOptions({
    queries: { retry: false },
  });
  return {
    queryClient,
    router,
    ...render(
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    ),
  };
}
