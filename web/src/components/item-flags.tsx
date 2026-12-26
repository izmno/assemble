import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { useClearItemFlag } from "@/lib/api/links";
import type { Item, ItemFlag } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

const upstream = "upstream_changed";

function flagLabel(flag?: ItemFlag) {
  return flag?.kind === upstream ? "Upstream changed" : "Flagged";
}

function oldestFirst(flags: ItemFlag[] | undefined) {
  return [...(flags ?? [])].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
}

export function FlagBadge({ flags }: { flags: Item["flags"] }) {
  const rows = oldestFirst(flags);
  if (rows.length === 0) return null;
  return (
    <span
      title={rows.map((flag) => flag.message).join("\n")}
      className="inline-flex w-fit items-center rounded-full bg-destructive/10 px-2 py-0.5 text-xs font-medium text-destructive"
    >
      <span aria-hidden="true">⚠ </span>
      {flagLabel(rows.find((flag) => flag.kind === upstream))}
    </span>
  );
}

function FlagLine({
  flag,
  pending,
  onClear,
}: {
  flag: ItemFlag;
  pending: boolean;
  onClear: () => void;
}) {
  return (
    <li className="flex items-start justify-between gap-3 rounded-lg bg-destructive/10 px-3 py-2 text-sm">
      <p role="status" className="min-w-0 break-words">
        <span aria-hidden="true">⚠ </span>
        <span className="font-medium">{flagLabel(flag)}:</span>{" "}
        {flag.kind === upstream ? (
          <Link
            to="/items/$itemId"
            params={{ itemId: flag.sourceItemId }}
            className="underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            {flag.message}
          </Link>
        ) : (
          flag.message
        )}
        <span className="text-muted-foreground">
          {" · "}
          <time dateTime={flag.at}>{formatLastSaved(flag.at)}</time>
        </span>
      </p>
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-label={`Clear ${flagLabel(flag)}: ${flag.message}`}
        disabled={pending}
        onClick={onClear}
      >
        Clear
      </Button>
    </li>
  );
}

export function ItemFlags({ item }: { item: Item }) {
  const clear = useClearItemFlag(item.id);
  const rows = oldestFirst(item.flags);
  const upstreamRows = rows.filter((flag) => flag.kind === upstream);
  const otherRows = rows.filter((flag) => flag.kind !== upstream);
  const [open, setOpen] = useState(false);
  if (open && upstreamRows.length < 2) setOpen(false);
  if (rows.length === 0) return null;

  const showUpstreamList = upstreamRows.length === 1 || open;
  const pendingId = clear.isPending ? clear.variables : null;

  return (
    <section aria-label="Flags" className="flex flex-col gap-2">
      {upstreamRows.length >= 2 && !open ? (
        <div className="flex items-center justify-between gap-3 rounded-lg bg-destructive/10 px-3 py-2 text-sm">
          <p className="min-w-0 font-medium">
            <span aria-hidden="true">! </span>
            {`${upstreamRows.length} upstream changes`}
          </p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-expanded="false"
            onClick={() => setOpen(true)}
          >
            Show
          </Button>
        </div>
      ) : null}
      {showUpstreamList || otherRows.length > 0 ? (
        <ul className="flex flex-col gap-2">
          {showUpstreamList
            ? upstreamRows.map((flag) => (
                <FlagLine
                  key={flag.id}
                  flag={flag}
                  pending={pendingId === flag.id}
                  onClear={() => clear.mutate(flag.id)}
                />
              ))
            : null}
          {otherRows.map((flag) => (
            <FlagLine
              key={flag.id}
              flag={flag}
              pending={pendingId === flag.id}
              onClear={() => clear.mutate(flag.id)}
            />
          ))}
        </ul>
      ) : null}
      {upstreamRows.length >= 2 && open ? (
        <div className="flex justify-end">
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-expanded="true"
            onClick={() => setOpen(false)}
          >
            Hide
          </Button>
        </div>
      ) : null}
      {clear.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {clear.error.message}
        </p>
      ) : null}
    </section>
  );
}
