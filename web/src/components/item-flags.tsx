import { Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { useClearItemFlag } from "@/lib/api/links";
import type { Item, ItemFlag } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

const upstream = "upstream_changed";

function flagLabel(flag: ItemFlag) {
  return flag.kind === upstream ? "Upstream changed" : "Flagged";
}

function oldestFirst(flags: ItemFlag[] | undefined) {
  return [...(flags ?? [])].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
}

export function FlagBadge({ flags }: { flags: Item["flags"] }) {
  const rows = oldestFirst(flags);
  if (rows.length === 0) return null;
  const label = rows.some((flag) => flag.kind === upstream)
    ? "Upstream changed"
    : "Flagged";
  return (
    <span
      title={rows.map((flag) => flag.message).join("\n")}
      className="inline-flex w-fit items-center rounded-full bg-destructive/10 px-2 py-0.5 text-xs font-medium text-destructive"
    >
      <span aria-hidden="true">⚠ </span>
      {label}
    </span>
  );
}

export function ItemFlags({ item }: { item: Item }) {
  const clear = useClearItemFlag(item.id);
  const rows = oldestFirst(item.flags);
  if (rows.length === 0) return null;
  return (
    <section aria-label="Flags" className="flex flex-col gap-2">
      <ul className="flex flex-col gap-2">
        {rows.map((flag) => (
          <li
            key={flag.id}
            className="flex items-start justify-between gap-3 rounded-lg bg-destructive/10 px-3 py-2 text-sm"
          >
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
              disabled={clear.isPending && clear.variables === flag.id}
              onClick={() => clear.mutate(flag.id)}
            >
              Clear
            </Button>
          </li>
        ))}
      </ul>
      {clear.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {clear.error.message}
        </p>
      ) : null}
    </section>
  );
}
