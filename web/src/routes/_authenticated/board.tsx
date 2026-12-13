import { createFileRoute } from "@tanstack/react-router";
import { PlusIcon } from "lucide-react";
import { useState } from "react";
import { AddItemDialog } from "@/components/add-item-dialog";
import { BoardColumn } from "@/components/board-column";
import { ItemDetail } from "@/components/item-detail";
import { Button } from "@/components/ui/button";
import { useItems } from "@/lib/api/items";
import { useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";
import { buildColumns } from "@/lib/board-columns";

export const Route = createFileRoute("/_authenticated/board")({
  staticData: { title: "Board" },
  component: BoardPage,
});

function BoardPage() {
  const items = useItems();
  const stations = useStations();
  const [addOpen, setAddOpen] = useState(false);
  const [selected, setSelected] = useState<Item | null>(null);
  const list = items.isSuccess ? items.data : null;
  const stationRows = stations.isSuccess ? stations.data.stations : null;
  const ready = !items.isPending && !stations.isPending;
  const columns =
    list !== null && stationRows !== null
      ? buildColumns(stationRows, list)
      : [];
  const showInbox = ready && list !== null && columns.length === 0;

  return (
    <div className="flex w-full flex-col gap-6">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-medium tracking-tight">Board</h1>
        <Button type="button" onClick={() => setAddOpen(true)}>
          <PlusIcon aria-hidden="true" />
          Add item
        </Button>
      </div>
      {ready && items.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {items.error instanceof Error
            ? items.error.message
            : "Could not load items."}
        </p>
      ) : null}
      {ready && stations.isError && !items.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {stations.error instanceof Error
            ? stations.error.message
            : "Could not load the stations."}
        </p>
      ) : null}
      {showInbox && list ? (
        <>
          {stations.isSuccess ? (
            <p className="text-sm text-muted-foreground">
              Add a station on the Line to start moving items.
            </p>
          ) : null}
          <BoardColumn
            headingId="inbox-heading"
            title="Inbox"
            items={list}
            emptyText="No items yet. Add the first one."
            onSelect={setSelected}
          />
        </>
      ) : null}
      {columns.length > 0 ? (
        // biome-ignore lint/a11y/useSemanticElements: horizontal scroller for the columns
        <div
          role="region"
          aria-label="Board columns"
          className="flex items-start gap-4 overflow-x-auto pb-2"
        >
          {columns.map((column) => (
            <BoardColumn
              key={column.station.id}
              headingId={`column-${column.station.id}`}
              title={column.station.name}
              items={column.items}
              emptyText="No items"
              onSelect={setSelected}
            />
          ))}
        </div>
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
