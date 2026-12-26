import { MarkdownView } from "@/components/markdown-view";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useItemRevisions } from "@/lib/api/item-actions";
import type { Item, ItemRevision } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

export function earlierRevisions(
  rows: ItemRevision[],
  current: number | undefined,
): ItemRevision[] {
  const earlier =
    current == null ? rows : rows.filter((row) => row.revision < current);
  return [...earlier].sort((a, b) => b.revision - a.revision);
}

function versionLabel(revision: ItemRevision): string {
  return `v${revision.revision} · ${revision.editedBy} · ${formatLastSaved(revision.editedAt)}`;
}

export function useEarlierTexts(item: Item) {
  const query = useItemRevisions(item.id);
  const revisions = earlierRevisions(query.data ?? [], item.revision);
  return {
    ready: query.isSuccess,
    revisions,
    show: query.isSuccess && revisions.length > 0,
  };
}

export function EarlierTextsDialog({
  open,
  revisions,
  onOpenChange,
  onPick,
}: {
  open: boolean;
  revisions: ItemRevision[];
  onOpenChange: (open: boolean) => void;
  onPick: (revision: ItemRevision) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Earlier texts</DialogTitle>
          <DialogDescription className="sr-only">
            Earlier titles and descriptions.
          </DialogDescription>
        </DialogHeader>
        <ul className="mt-4 flex flex-col gap-1">
          {revisions.map((revision) => (
            <li key={revision.revision}>
              <button
                type="button"
                className="w-full rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                onClick={() => onPick(revision)}
              >
                {versionLabel(revision)}
              </button>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}

export function EarlierTextDialog({
  picked,
  onClose,
  restoreFocus,
}: {
  picked: ItemRevision | null;
  onClose: () => void;
  restoreFocus: () => void;
}) {
  return (
    <Dialog
      open={picked !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        showClose
        className="flex max-h-[min(100%-2rem,40rem)] flex-col overflow-y-auto"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          restoreFocus();
        }}
      >
        {picked ? (
          <>
            <DialogHeader>
              <DialogTitle>{`v${picked.revision}`}</DialogTitle>
              <DialogDescription>
                {`${picked.editedBy} · ${formatLastSaved(picked.editedAt)}`}
              </DialogDescription>
            </DialogHeader>
            <div className="mt-4 flex flex-col gap-3">
              <p className="text-base font-medium break-words">
                {picked.title}
              </p>
              {picked.description ? (
                <MarkdownView source={picked.description} />
              ) : (
                <p className="text-sm text-muted-foreground">No description</p>
              )}
            </div>
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
