import { createFileRoute, redirect } from "@tanstack/react-router";
import { SignInPage } from "@/components/sign-in-page";
import { sanitizeRedirect } from "@/lib/redirect";

export const Route = createFileRoute("/sign-in")({
  staticData: { title: "Sign in" },
  validateSearch: (search: Record<string, unknown>) => ({
    redirect: typeof search.redirect === "string" ? search.redirect : undefined,
  }),
  beforeLoad: ({ context, search }) => {
    if (context.user) {
      throw redirect({
        href: sanitizeRedirect(search.redirect),
        replace: true,
      });
    }
  },
  component: SignInPage,
});
