import { useQueryClient } from "@tanstack/react-query";
import { AlertDialog } from "radix-ui";
import { useRef, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { stationsQueryKey, useDeleteStation } from "@/lib/api/stations";
import type { Station } from "@/lib/api/types";

const frame =
  "fixed top-1/2 left-1/2 z-50 w-96 max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 shadow-lg ring-1 ring-foreground/10";

export function RemoveStationDialog({
  station,
  onOpenChange,
  onRemoved,
  onRestoreFocus,
}: {
  station: Station | null;
  onOpenChange: (open: boolean) => void;
  onRemoved: () => void;
  onRestoreFocus: () => void;
}) {
  const queryClient = useQueryClient();
  const remove = useDeleteStation();
  const removed = useRef(false);
  const id = station?.id ?? "";
  const [seen, setSeen] = useState(id);
  const [message, setMessage] = useState<string | null>(null);
  if (seen !== id) {
    setSeen(id);
    setMessage(null);
  }

  function fail(error: unknown) {
    if (error instanceof ApiError && error.code === "station_not_empty") {
      setMessage("Move or finish the items at this station first.");
      return;
    }
    if (error instanceof ApiError && error.code === "not_found") {
      toast.error("That station no longer exists.");
      void queryClient.invalidateQueries({ queryKey: stationsQueryKey });
      void queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === "stations" && query.queryKey[1] === "of-line",
      });
      onOpenChange(false);
      return;
    }
    setMessage(
      error instanceof Error ? error.message : "Could not remove the station.",
    );
  }

  return (
    <AlertDialog.Root
      open={station !== null}
      onOpenChange={(next) => {
        if (!next) onOpenChange(false);
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-foreground/20" />
        <AlertDialog.Content
          className={frame}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (removed.current) {
              removed.current = false;
              return;
            }
            onRestoreFocus();
          }}
        >
          {station ? (
            <>
              <AlertDialog.Title className="text-base font-medium">
                {`Remove station "${station.name}"?`}
              </AlertDialog.Title>
              <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
                Its configuration is deleted. Stations after it move up one
                place.
              </AlertDialog.Description>
              {message ? (
                <p role="alert" className="mt-3 text-sm text-destructive">
                  {message}
                </p>
              ) : null}
              <div className="mt-4 flex justify-end gap-2">
                <AlertDialog.Cancel asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </AlertDialog.Cancel>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={remove.isPending}
                  onClick={() => {
                    setMessage(null);
                    remove.mutate(station.id, {
                      onSuccess: () => {
                        removed.current = true;
                        onRemoved();
                        onOpenChange(false);
                      },
                      onError: fail,
                    });
                  }}
                >
                  Remove station
                </Button>
              </div>
            </>
          ) : null}
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
