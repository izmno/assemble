import { buttonVariants } from "@/components/ui/button";

export function ErrorState({
  error,
  onRetry,
}: {
  error: unknown;
  onRetry?: () => void;
}) {
  const message =
    error instanceof Error ? error.message : "Something went wrong.";

  return (
    <div className="mx-auto flex min-h-[50vh] w-full max-w-lg flex-col justify-center gap-3 px-6">
      <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
        Error
      </p>
      <h1 className="text-2xl font-medium tracking-tight">
        Something went wrong
      </h1>
      <p className="text-sm leading-6 text-muted-foreground">{message}</p>
      <div className="mt-2 flex gap-2">
        {onRetry ? (
          <button
            type="button"
            className={buttonVariants({ variant: "outline" })}
            onClick={onRetry}
          >
            Try again
          </button>
        ) : null}
        <a href="/" className={buttonVariants({ variant: "outline" })}>
          Go home
        </a>
      </div>
    </div>
  );
}
