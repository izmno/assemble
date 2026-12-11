import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { Item } from "@/lib/api/types";
import { formatRelativeTime } from "@/lib/relative-time";

export function ItemDetail({
  item,
  onOpenChange,
}: {
  item: Item | null;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={item !== null} onOpenChange={onOpenChange}>
      <DialogContent showClose>
        {item ? (
          <>
            <DialogHeader>
              <DialogTitle>{item.title}</DialogTitle>
              <DialogDescription>
                {item.createdBy} - {formatRelativeTime(item.createdAt)}
              </DialogDescription>
            </DialogHeader>
            {item.description ? (
              <p className="mt-4 text-sm leading-6 break-words whitespace-pre-wrap">
                {item.description}
              </p>
            ) : null}
            {item.source ? (
              <p className="mt-4 text-sm break-all">
                Source:{" "}
                <a
                  href={item.source}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-primary underline-offset-4 hover:underline"
                >
                  {item.source}
                </a>
              </p>
            ) : null}
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
