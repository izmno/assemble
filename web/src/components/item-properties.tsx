import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api/errors";
import { usePutItemProperties } from "@/lib/api/item-actions";
import type { Item } from "@/lib/api/types";

const kinds = [
  ["text", "Text"],
  ["number", "Number"],
  ["boolean", "Yes/No"],
  ["link", "Link"],
] as const;

type Kind = (typeof kinds)[number][0];

type Draft = {
  key: string | null;
  name: string;
  kind: Kind;
  value: string;
  error: string | null;
  errorOn: "name" | "value" | null;
};

const selectClass =
  "h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm";

function emptyDraft(): Draft {
  return {
    key: null,
    name: "",
    kind: "text",
    value: "",
    error: null,
    errorOn: null,
  };
}

function isLink(value: unknown): value is { url: string } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const url = (value as { url?: unknown }).url;
  return typeof url === "string" && Object.keys(value).length === 1;
}

function httpUrl(value: string): string | null {
  try {
    const url = new URL(value);
    if (url.protocol !== "http:" && url.protocol !== "https:") return null;
    if (url.host === "") return null;
    return value;
  } catch {
    return null;
  }
}

function parseNumber(raw: string): number | null {
  const text = raw.trim();
  if (!/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(text)) return null;
  const value = Number(text);
  return Number.isFinite(value) ? value : null;
}

function readValue(value: unknown): { kind: Kind; value: string } {
  if (typeof value === "boolean") {
    return { kind: "boolean", value: value ? "yes" : "no" };
  }
  if (typeof value === "number" && Number.isFinite(value)) {
    return { kind: "number", value: String(value) };
  }
  if (isLink(value)) return { kind: "link", value: value.url };
  if (typeof value === "string") return { kind: "text", value };
  return { kind: "text", value: "" };
}

function encoded(kind: Kind, value: string): unknown {
  if (kind === "number") return Number(value.trim());
  if (kind === "boolean") return value === "yes";
  if (kind === "link") return { url: value.trim() };
  return value;
}

function clientError(draft: Draft): Draft | null {
  if (draft.key == null && draft.name.trim() === "") {
    return { ...draft, error: "Enter a name.", errorOn: "name" };
  }
  if (draft.kind === "number" && parseNumber(draft.value) == null) {
    return { ...draft, error: "Enter a number.", errorOn: "value" };
  }
  return null;
}

function serverError(error: unknown): string {
  if (error instanceof ApiError || error instanceof Error) return error.message;
  return "Could not save properties.";
}

function errorTarget(message: string): "name" | "value" {
  return message.includes("invalid key") ? "name" : "value";
}

function byKey(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

function PropertyValue({ value }: { value: unknown }) {
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  if (typeof value === "string") return value;
  if (isLink(value)) {
    const href = httpUrl(value.url);
    if (!href) return value.url;
    return (
      <a
        href={href}
        target="_blank"
        rel="noopener noreferrer"
        className="break-all text-primary underline-offset-4 hover:underline"
      >
        {value.url}
      </a>
    );
  }
  return JSON.stringify(value);
}

function PropertyForm({
  itemId,
  draft,
  pending,
  onChange,
  onCancel,
  onSubmit,
}: {
  itemId: string;
  draft: Draft;
  pending: boolean;
  onChange: (draft: Draft) => void;
  onCancel: () => void;
  onSubmit: () => void;
}) {
  const nameId = `property-name-${itemId}`;
  const kindId = `property-kind-${itemId}`;
  const valueId = `property-value-${itemId}`;
  const errorId = `property-error-${itemId}`;
  const nameError = draft.errorOn === "name" ? draft.error : null;
  const valueError = draft.errorOn === "value" ? draft.error : null;
  const editing = draft.key != null;

  return (
    <form
      className="flex flex-col gap-3 rounded-lg bg-muted/40 p-3"
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor={nameId}>Name</Label>
        <Input
          id={nameId}
          name="name"
          value={draft.name}
          disabled={editing || pending}
          autoFocus={!editing}
          aria-invalid={nameError ? true : undefined}
          aria-describedby={nameError ? errorId : undefined}
          onChange={(event) =>
            onChange({
              ...draft,
              name: event.target.value,
              error: null,
              errorOn: null,
            })
          }
        />
        {nameError ? (
          <p id={errorId} role="alert" className="text-sm text-destructive">
            {nameError}
          </p>
        ) : null}
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={kindId}>Kind</Label>
        <select
          id={kindId}
          name="kind"
          className={selectClass}
          value={draft.kind}
          disabled={pending}
          onChange={(event) => {
            const kind = event.target.value as Kind;
            const value =
              kind === "boolean" &&
              draft.value !== "yes" &&
              draft.value !== "no"
                ? "yes"
                : draft.value;
            onChange({ ...draft, kind, value, error: null, errorOn: null });
          }}
        >
          {kinds.map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={valueId}>Value</Label>
        {draft.kind === "boolean" ? (
          <select
            id={valueId}
            name="value"
            className={selectClass}
            value={draft.value === "no" ? "no" : "yes"}
            disabled={pending}
            aria-invalid={valueError ? true : undefined}
            aria-describedby={valueError ? errorId : undefined}
            onChange={(event) =>
              onChange({
                ...draft,
                value: event.target.value,
                error: null,
                errorOn: null,
              })
            }
          >
            <option value="yes">Yes</option>
            <option value="no">No</option>
          </select>
        ) : (
          <Input
            id={valueId}
            name="value"
            value={draft.value}
            disabled={pending}
            inputMode={draft.kind === "number" ? "decimal" : undefined}
            autoFocus={editing}
            aria-invalid={valueError ? true : undefined}
            aria-describedby={valueError ? errorId : undefined}
            onChange={(event) =>
              onChange({
                ...draft,
                value: event.target.value,
                error: null,
                errorOn: null,
              })
            }
          />
        )}
        {valueError ? (
          <p id={errorId} role="alert" className="text-sm text-destructive">
            {valueError}
          </p>
        ) : null}
      </div>
      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={pending}
          onClick={onCancel}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          Save
        </Button>
      </div>
    </form>
  );
}

export function ItemProperties({ item }: { item: Item }) {
  const save = usePutItemProperties(item.id);
  const [seenId, setSeenId] = useState(item.id);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [removeError, setRemoveError] = useState<string | null>(null);
  if (seenId !== item.id) {
    setSeenId(item.id);
    setDraft(null);
    setRemoveError(null);
  }
  const rows = Object.entries(item.properties ?? {}).sort(([a], [b]) =>
    byKey(a, b),
  );

  function submit() {
    if (!draft || save.isPending) return;
    const invalid = clientError(draft);
    if (invalid) {
      setDraft(invalid);
      return;
    }
    const key = draft.key ?? draft.name.trim();
    save.mutate(
      { [key]: encoded(draft.kind, draft.value) },
      {
        onSuccess: () => setDraft(null),
        onError: (error) => {
          const message = serverError(error);
          const errorOn = errorTarget(message);
          setDraft((current) =>
            current ? { ...current, error: message, errorOn } : current,
          );
        },
      },
    );
  }

  function remove(key: string) {
    if (save.isPending) return;
    setRemoveError(null);
    save.mutate(
      { [key]: null },
      {
        onSuccess: () => {
          if (draft?.key === key) setDraft(null);
        },
        onError: (error) => setRemoveError(serverError(error)),
      },
    );
  }

  return (
    <section
      aria-labelledby={`properties-${item.id}`}
      className="flex flex-col gap-3"
    >
      <div className="flex items-center justify-between gap-3">
        <h2
          id={`properties-${item.id}`}
          className="text-lg font-medium tracking-tight"
        >
          Properties
        </h2>
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={() => {
            setRemoveError(null);
            setDraft(emptyDraft());
          }}
        >
          + Add
        </Button>
      </div>
      {removeError ? (
        <p role="alert" className="text-sm text-destructive">
          {removeError}
        </p>
      ) : null}
      {rows.length === 0 && !draft ? (
        <p className="text-sm text-muted-foreground">No properties.</p>
      ) : null}
      {rows.length > 0 ? (
        <ul className="flex flex-col">
          {rows.map(([key, value]) => (
            <li
              key={key}
              className="flex flex-wrap items-center gap-2 border-b border-border py-2 last:border-b-0"
            >
              <span className="font-medium break-all">{key}</span>
              <span className="min-w-0 flex-1 break-all">
                <PropertyValue value={value} />
              </span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                aria-label={`Edit ${key}`}
                disabled={save.isPending}
                onClick={() => {
                  const read = readValue(value);
                  setRemoveError(null);
                  setDraft({
                    key,
                    name: key,
                    kind: read.kind,
                    value: read.value,
                    error: null,
                    errorOn: null,
                  });
                }}
              >
                Edit
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                aria-label={`Remove ${key}`}
                disabled={save.isPending}
                onClick={() => remove(key)}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      {draft ? (
        <PropertyForm
          itemId={item.id}
          draft={draft}
          pending={save.isPending}
          onChange={setDraft}
          onCancel={() => setDraft(null)}
          onSubmit={submit}
        />
      ) : null}
    </section>
  );
}
