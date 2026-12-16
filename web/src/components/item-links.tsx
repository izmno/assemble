import { Link } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";
import { ItemNumber } from "@/components/item-number";
import { statusLabel } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ApiError } from "@/lib/api/errors";
import {
  useAddItemLink,
  useItemLinks,
  useLinkedItems,
  useRemoveItemLink,
} from "@/lib/api/links";
import { useStations } from "@/lib/api/stations";
import type { Item, ItemLinkType } from "@/lib/api/types";

const linkClass =
  "min-w-0 break-words underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

// matches finds items by number ("#8" or "8") or by part of the title.
export function matches(item: Item, query: string): boolean {
  const text = query.trim().toLowerCase();
  const digits = text.replace(/^#/, "");
  if (/^\d+$/.test(digits) && item.number === Number(digits)) return true;
  return item.title.toLowerCase().includes(text);
}

// Each group: title, links key, empty text and, for links set here, the type.
const groups = [
  ["Depends on", "dependsOn", "No dependencies.", "depends_on"],
  ["Depended on by", "dependedOnBy", "Nothing depends on this item."],
  [
    "Derived from",
    "derivedFrom",
    "Not derived from another item.",
    "derived_from",
  ],
  ["Derived into", "derivedInto", "No items derived from it."],
] as const;

export function ItemLinks({ item }: { item: Item }) {
  const links = useItemLinks(item);
  const { board, found, failed } = useLinkedItems([
    ...new Set(Object.values(links).flat()),
  ]);
  const stations = useStations();
  const remove = useRemoveItemLink(item.id);
  const [picker, setPicker] = useState<ItemLinkType | null>(null);
  // The action button to focus once the picker that replaced it closes.
  const refocus = useRef<ItemLinkType | null>(null);
  const names = new Map(
    (stations.data?.stations ?? []).map((row) => [row.id, row.name]),
  );
  const headingId = `links-${item.id}`;

  const entry = (id: string, type?: ItemLinkType) => {
    const row = found.get(id);
    const place =
      row?.stationId == null
        ? "Inbox"
        : (names.get(row.stationId) ?? "Unknown station");
    return (
      <>
        {row ? (
          <>
            <Link
              to="/items/$itemId"
              params={{ itemId: row.id }}
              className={linkClass}
            >
              <ItemNumber number={row.number} />
              {row.title}
            </Link>
            <span className="text-muted-foreground">
              {place} · {statusLabel(row.status)}
            </span>
          </>
        ) : (
          <span className="text-muted-foreground">
            {failed.has(id) ? "Could not load this item." : "Loading…"}
          </span>
        )}
        {type ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-label={`Remove link to ${row?.title ?? "this item"}`}
            disabled={remove.isPending}
            onClick={() => remove.mutate({ type, targetId: id })}
          >
            ×
          </Button>
        ) : null}
      </>
    );
  };

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-3">
      <h2 id={headingId} className="text-lg font-medium tracking-tight">
        Links
      </h2>
      {groups.map(([title, key, empty, type]) => {
        const ids = links[key];
        const id = `${headingId}-${key}`;
        const action =
          type === "depends_on"
            ? "Add dependency"
            : type && ids.length === 0
              ? "Set derived from"
              : undefined;
        return (
          <div key={key} className="flex flex-col gap-1">
            <h3 id={id} className="text-sm font-medium">
              {title}
            </h3>
            {ids.length === 0 ? (
              <p className="text-sm text-muted-foreground">{empty}</p>
            ) : (
              <ul aria-labelledby={id} className="flex flex-col gap-1">
                {ids.map((linked) => (
                  <li
                    key={linked}
                    className="flex flex-wrap items-center gap-x-3 text-sm"
                  >
                    {entry(linked, type)}
                  </li>
                ))}
              </ul>
            )}
            {type && action && picker === type ? (
              <LinkPicker
                itemId={item.id}
                type={type}
                label={action}
                candidates={board.filter(
                  (row) => row.id !== item.id && !ids.includes(row.id),
                )}
                onClose={() => {
                  refocus.current = type;
                  setPicker(null);
                }}
              />
            ) : type && action ? (
              <Button
                ref={(button) => {
                  if (button && refocus.current === type) {
                    refocus.current = null;
                    button.focus();
                  }
                }}
                type="button"
                variant="outline"
                size="sm"
                className="w-fit"
                onClick={() => setPicker(type)}
              >
                {type === "depends_on" ? `+ ${action}` : action}
              </Button>
            ) : null}
          </div>
        );
      })}
      {remove.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {remove.error.message}
        </p>
      ) : null}
    </section>
  );
}

function LinkPicker({
  itemId,
  type,
  label,
  candidates,
  onClose,
}: {
  itemId: string;
  type: ItemLinkType;
  label: string;
  candidates: Item[];
  onClose: () => void;
}) {
  const add = useAddItemLink(itemId);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const options = candidates.filter((row) => matches(row, query)).slice(0, 20);
  const current = Math.min(active, options.length - 1);

  useEffect(() => {
    input.current?.focus();
  }, []);

  const pick = (row: Item | undefined) => {
    if (row && !add.isPending) {
      add.mutate({ type, targetId: row.id }, { onSuccess: onClose });
    }
  };
  const keys: Record<string, () => void> = {
    ArrowDown: () => setActive(Math.min(current + 1, options.length - 1)),
    ArrowUp: () => setActive(Math.max(current - 1, 0)),
    Enter: () => pick(options[current]),
    Escape: onClose,
  };

  return (
    <div className="flex flex-col gap-2 rounded-lg p-2 ring-1 ring-foreground/10">
      <label htmlFor={`${id}-input`} className="text-sm font-medium">
        {label}
      </label>
      <div className="flex gap-2">
        <Input
          ref={input}
          id={`${id}-input`}
          role="combobox"
          aria-expanded={options.length > 0}
          aria-controls={options.length > 0 ? `${id}-list` : undefined}
          aria-autocomplete="list"
          aria-activedescendant={
            current >= 0 ? `${id}-option-${current}` : undefined
          }
          placeholder="Number or title"
          autoComplete="off"
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setActive(0);
          }}
          onKeyDown={(event) => {
            const action = keys[event.key];
            if (!action) return;
            event.preventDefault();
            action();
          }}
        />
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
      </div>
      {options.length === 0 ? (
        <p className="text-sm text-muted-foreground">No matching items.</p>
      ) : (
        <div
          id={`${id}-list`}
          role="listbox"
          aria-label={label}
          className="flex max-h-60 flex-col overflow-y-auto"
        >
          {options.map((row, index) => (
            // Keyboard selection goes through the combobox input.
            // biome-ignore lint/a11y/useKeyWithClickEvents: see above
            <div
              key={row.id}
              id={`${id}-option-${index}`}
              role="option"
              tabIndex={-1}
              aria-selected={index === current}
              className="cursor-pointer rounded-md px-2 py-1 text-sm aria-selected:bg-muted"
              onClick={() => pick(row)}
            >
              <ItemNumber number={row.number} />
              {row.title}
            </div>
          ))}
        </div>
      )}
      {add.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {add.error instanceof ApiError && add.error.code === "link_cycle"
            ? "This would create a dependency loop."
            : add.error.message}
        </p>
      ) : null}
    </div>
  );
}
