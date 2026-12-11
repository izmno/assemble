import { createFileRoute } from "@tanstack/react-router";
import { PlusIcon } from "lucide-react";
import { useState } from "react";
import { AddItemDialog } from "@/components/add-item-dialog";
import { ItemDetail } from "@/components/item-detail";
import { Button } from "@/components/ui/button";
import { useItems } from "@/lib/api/items";
import type { Item } from "@/lib/api/types";
import { formatRelativeTime } from "@/lib/relative-time";

export const Route = createFileRoute("/_authenticated/board")({
  staticData: { title: "Board" },
  component: BoardPage,
});

function BoardPage() {
  const items = useItems();
  const [addOpen, setAddOpen] = useState(false);
  const [selected, setSelected] = useState<Item | null>(null);
  const list = items.data;

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-medium tracking-tight">Board</h1>
        <Button type="button" onClick={() => setAddOpen(true)}>
          <PlusIcon aria-hidden="true" />
          Add item
        </Button>
      </div>
      {items.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {items.error instanceof Error
            ? items.error.message
            : "Could not load items."}
        </p>
      ) : null}
      {list ? (
        <section aria-labelledby="inbox-heading" className="max-w-md">
          <h2 id="inbox-heading" className="text-sm font-medium">
            Inbox - {list.length}
          </h2>
          {list.length === 0 ? (
            <p className="mt-3 text-sm text-muted-foreground">
              No items yet. Add the first one.
            </p>
          ) : (
            <ul className="mt-3 flex flex-col gap-3">
              {list.map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    onClick={() => setSelected(item)}
                    className="flex w-full flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                  >
                    <span className="font-medium break-words">
                      {item.title}
                    </span>
                    <span className="text-sm text-muted-foreground">
                      {item.createdBy} - {formatRelativeTime(item.createdAt)}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : null}
      <AddItemDialog open={addOpen} onOpenChange={setAddOpen} />
      <ItemDetail
        item={selected}
        onOpenChange={(open) => {
          if (!open) setSelected(null);
        }}
      />
    </div>
  );
}
