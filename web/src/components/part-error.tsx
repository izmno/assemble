import { Button } from "@/components/ui/button";

export function PartError({
  message,
  retryLabel,
  onRetry,
}: {
  message: string;
  retryLabel: string;
  onRetry: () => void;
}) {
  return (
    <div className="flex flex-col items-start gap-2">
      <p className="text-sm text-destructive">{message}</p>
      <Button
        type="button"
        variant="outline"
        aria-label={retryLabel}
        onClick={onRetry}
      >
        Retry
      </Button>
    </div>
  );
}
