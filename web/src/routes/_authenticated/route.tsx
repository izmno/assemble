import {
  createFileRoute,
  type ErrorComponentProps,
  Outlet,
  redirect,
} from "@tanstack/react-router";
import { AppShell } from "@/components/app-shell";
import { ErrorState } from "@/components/error-state";
import { LiveEvents } from "@/components/live-events";
import { ReviewSessionProvider } from "@/components/review-session";
import { useMe } from "@/lib/api/me";
import { sanitizeRedirect } from "@/lib/redirect";

export const Route = createFileRoute("/_authenticated")({
  beforeLoad: ({ context, location }) => {
    if (!context.user) {
      throw redirect({
        to: "/sign-in",
        search: {
          redirect: sanitizeRedirect(
            location.href.startsWith("/")
              ? location.href
              : `${location.pathname}${location.searchStr}${location.hash}`,
          ),
        },
        replace: true,
      });
    }
  },
  errorComponent: AuthenticatedError,
  component: AuthenticatedLayout,
});

function AuthenticatedLayout() {
  const { user } = Route.useRouteContext();
  const me = useMe();
  const current = me.data === undefined ? user : me.data;
  if (!current) return null;
  return (
    <ReviewSessionProvider>
      <AppShell user={current}>
        <Outlet />
      </AppShell>
      <LiveEvents />
    </ReviewSessionProvider>
  );
}

function AuthenticatedError({ error, reset }: ErrorComponentProps) {
  return <ErrorState error={error} onRetry={reset} />;
}
