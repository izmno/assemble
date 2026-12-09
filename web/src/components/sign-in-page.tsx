import { getRouteApi } from "@tanstack/react-router";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { loginHref } from "@/lib/redirect";

const signInRoute = getRouteApi("/sign-in");

export function SignInPage() {
  const { redirect } = signInRoute.useSearch();

  return (
    <div className="flex min-h-svh flex-col">
      <header className="flex items-center px-6 py-5">
        <Logo />
      </header>
      <main
        id="main"
        className="flex flex-1 items-center justify-center px-6 pb-24"
      >
        <div className="w-full max-w-sm">
          <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
            Assemble
          </p>
          <h1 className="mt-3 text-3xl font-medium tracking-tight">Sign in</h1>
          <p className="mt-2 text-sm leading-6 text-muted-foreground">
            Sign in to run the line. Sessions stay in a cookie; the browser does
            not store a token.
          </p>
          <Button asChild className="mt-6 w-full">
            <a href={loginHref(redirect)}>Sign in</a>
          </Button>
        </div>
      </main>
    </div>
  );
}
