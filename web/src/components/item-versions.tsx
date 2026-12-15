import { useRef, useState } from "react";
import { MarkdownView } from "@/components/markdown-view";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useItemRevisions } from "@/lib/api/item-actions";
import type { Item, ItemRevision } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

function earlierRevisions(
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

export function ItemVersions({ item }: { item: Item }) {
  const query = useItemRevisions(item.id);
  const [picked, setPicked] = useState<ItemRevision | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const holdFocus = useRef(false);
  const revisions = earlierRevisions(query.data ?? [], item.revision);
  if (!query.isSuccess || revisions.length === 0) return null;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button ref={triggerRef} type="button" variant="outline">
            {`Versions (${revisions.length})`}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          className="w-80"
          onCloseAutoFocus={(event) => {
            if (!holdFocus.current) return;
            holdFocus.current = false;
            event.preventDefault();
          }}
        >
          {revisions.map((revision) => (
            <DropdownMenuItem
              key={revision.revision}
              onSelect={() => {
                holdFocus.current = true;
                setPicked(revision);
              }}
            >
              {versionLabel(revision)}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog
        open={picked !== null}
        onOpenChange={(open) => {
          if (!open) setPicked(null);
        }}
      >
        <DialogContent
          showClose
          className="flex max-h-[min(100%-2rem,40rem)] flex-col overflow-y-auto"
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            triggerRef.current?.focus();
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
                  <p className="text-sm text-muted-foreground">
                    No description
                  </p>
                )}
              </div>
            </>
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  );
}
