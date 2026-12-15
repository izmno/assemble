import { AlertDialog } from "radix-ui";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { useDeleteItem } from "@/lib/api/item-actions";

const frame =
  "fixed top-1/2 left-1/2 z-50 w-96 max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 shadow-lg ring-1 ring-foreground/10";

const historyMessage = "This item has history; reject it instead.";

export function DeleteItemDialog({
  itemId,
  open,
  onOpenChange,
  onDeleted,
}: {
  itemId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onDeleted: () => void;
}) {
  const remove = useDeleteItem(itemId);
  const [message, setMessage] = useState<string | null>(null);
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    if (open) setMessage(null);
  }

  return (
    <AlertDialog.Root
      open={open}
      onOpenChange={(next) => {
        if (!next) onOpenChange(false);
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-foreground/20" />
        <AlertDialog.Content className={frame}>
          <AlertDialog.Title className="text-base font-medium">
            Delete this item?
          </AlertDialog.Title>
          <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
            This cannot be undone.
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
                remove.mutate(undefined, {
                  onSuccess: () => {
                    onOpenChange(false);
                    onDeleted();
                  },
                  onError: (error) => {
                    setMessage(
                      error instanceof ApiError && error.code === "has_history"
                        ? historyMessage
                        : error instanceof Error
                          ? error.message
                          : "Could not delete the item.",
                    );
                  },
                });
              }}
            >
              Delete
            </Button>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
