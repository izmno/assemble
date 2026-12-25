import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { ClaimBadge } from "@/components/claim-badge";
import { DeleteItemDialog } from "@/components/delete-item-dialog";
import { ItemEditForm } from "@/components/item-edit-form";
import { ItemNumber } from "@/components/item-number";
import { HeaderProjectLabel } from "@/components/item-project-label";
import { ItemVersions } from "@/components/item-versions";
import { MarkdownView } from "@/components/markdown-view";
import { RejectItemDialog } from "@/components/reject-item-dialog";
import { StatusChip } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { itemQueryKey, useArtifacts } from "@/lib/api/artifacts";
import { useReopenItem } from "@/lib/api/item-actions";
import { useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";

export function ItemHeader({ item }: { item: Item }) {
  const stations = useStations();
  const stationName =
    item.stationId == null
      ? "Inbox"
      : (stations.data?.stations.find(
          (station) => station.id === item.stationId,
        )?.name ?? null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [editingId, setEditingId] = useState(item.id);
  if (editingId !== item.id) {
    setEditingId(item.id);
    setEditing(false);
    setActionError(null);
  }

  return (
    <header className="flex flex-col gap-3">
      <Link
        to="/board"
        aria-label="Back to Board"
        className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        {"< Board"}
      </Link>
      {editing ? (
        <ItemEditForm item={item} onClose={() => setEditing(false)} />
      ) : (
        <div className="flex items-start justify-between gap-3">
          <h1 className="min-w-0 text-2xl font-medium tracking-tight break-words">
            <ItemNumber number={item.number} />
            {item.title}
          </h1>
          <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setActionError(null);
                setEditing(true);
              }}
            >
              Edit
            </Button>
            <ItemVersions item={item} />
            <ItemMenu item={item} onError={setActionError} />
          </div>
        </div>
      )}
      {!editing && actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {stationName ? (
          <p className="text-sm text-muted-foreground">{stationName}</p>
        ) : null}
        <HeaderProjectLabel item={item} />
        <StatusChip status={item.status} />
        <ClaimBadge claim={item.claim} />
      </div>
      {!editing && item.description ? (
        <MarkdownView source={item.description} />
      ) : null}
      {item.source ? (
        <p className="text-sm break-all">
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
    </header>
  );
}

function ItemMenu({
  item,
  onError,
}: {
  item: Item;
  onError: (message: string | null) => void;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const versions = useArtifacts(item.id);
  const reopen = useReopenItem(item.id);
  const rejected = item.status === "rejected";
  const canDelete = versions.isSuccess && versions.data.artifacts.length === 0;
  const [rejectOpen, setRejectOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const holdFocus = useRef(false);
  const deleted = useRef(false);

  useEffect(() => {
    const id = item.id;
    return () => {
      if (!deleted.current) return;
      const key = itemQueryKey(id);
      void queryClient.cancelQueries({ queryKey: key });
      queryClient.removeQueries({ queryKey: key });
    };
  }, [item.id, queryClient]);

  function choose(action: () => void) {
    holdFocus.current = true;
    onError(null);
    action();
  }

  return (
    <div className="shrink-0">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={`Actions for ${item.title}`}
          >
            <span aria-hidden="true">⋯</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          className="min-w-44"
          onCloseAutoFocus={(event) => {
            if (!holdFocus.current) return;
            holdFocus.current = false;
            event.preventDefault();
          }}
        >
          {rejected ? (
            <DropdownMenuItem
              disabled={reopen.isPending}
              onSelect={() => {
                onError(null);
                reopen.mutate(undefined, {
                  onError: (error) => {
                    onError(
                      error instanceof Error
                        ? error.message
                        : "Could not reopen the item.",
                    );
                  },
                });
              }}
            >
              Reopen
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem
              onSelect={() => choose(() => setRejectOpen(true))}
            >
              Reject…
            </DropdownMenuItem>
          )}
          {canDelete ? (
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => choose(() => setDeleteOpen(true))}
            >
              Delete…
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      <RejectItemDialog
        itemId={item.id}
        open={rejectOpen}
        onOpenChange={setRejectOpen}
      />
      <DeleteItemDialog
        itemId={item.id}
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        onDeleted={() => {
          deleted.current = true;
          void navigate({ to: "/board" });
        }}
      />
    </div>
  );
}
