import { createFileRoute, Link } from "@tanstack/react-router";
import { PlusIcon } from "lucide-react";
import { useState } from "react";
import { AddItemDialog } from "@/components/add-item-dialog";
import { BoardColumn } from "@/components/board-column";
import { ItemDetail } from "@/components/item-detail";
import { Button } from "@/components/ui/button";
import { useItems } from "@/lib/api/items";
import { useStations } from "@/lib/api/stations";
import type { Item, Station } from "@/lib/api/types";
import { buildColumns } from "@/lib/board-columns";

type BoardSearch = { stationId?: string };

export const Route = createFileRoute("/_authenticated/board")({
  staticData: { title: "Board" },
  validateSearch: (search: Record<string, unknown>): BoardSearch => {
    const stationId = search.stationId;
    if (typeof stationId === "string" && stationId.length > 0) {
      return { stationId };
    }
    return { stationId: undefined };
  },
  component: BoardPage,
});

function columnsFor(stationRows: Station[], list: Item[], stationId?: string) {
  if (!stationId) return buildColumns(stationRows, list);
  const station = stationRows.find((row) => row.id === stationId);
  if (!station) return buildColumns(stationRows, list);
  return [
    {
      station,
      items: list.filter((item) => item.stationId === stationId),
    },
  ];
}

function filterLabel(stationRows: Station[] | null, stationId?: string) {
  if (!stationId || !stationRows) return null;
  const station = stationRows.find((row) => row.id === stationId);
  return station
    ? `Showing ${station.name}`
    : "That station is not on the line.";
}

function BoardPage() {
  const searchId = Route.useSearch().stationId;
  const stationId =
    typeof searchId === "string" && searchId.length > 0 ? searchId : undefined;
  const items = useItems();
  const stations = useStations();
  const [addOpen, setAddOpen] = useState(false);
  const [selected, setSelected] = useState<Item | null>(null);
  const list = items.isSuccess ? items.data : null;
  const stationRows = stations.isSuccess ? stations.data.stations : null;
  const ready = !items.isPending && !stations.isPending;
  const columns =
    list !== null && stationRows !== null
      ? columnsFor(stationRows, list, stationId)
      : [];
  const showInbox = ready && list !== null && columns.length === 0;
  const chip = filterLabel(stationRows, stationId);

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
      {chip ? (
        <div className="flex w-fit flex-wrap items-center gap-3 rounded-full bg-muted px-3 py-1 text-sm">
          <span>{chip}</span>
          <Link
            to="/board"
            search={{}}
            className="underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            Show all stations
          </Link>
        </div>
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
