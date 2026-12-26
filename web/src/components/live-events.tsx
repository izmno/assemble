import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { agentsQueryKey } from "@/lib/api/agents";
import { itemQueryKey } from "@/lib/api/artifacts";
import { itemListsQueryKey, itemsQueryKey } from "@/lib/api/items";
import { stationConfigKey, stationsQueryKey } from "@/lib/api/stations";

const streamUrl = "/api/events";
const coalesceMs = 250;
const reconnectNoteMs = 10_000;

type Invalidation = {
  queryKey: readonly unknown[];
  exact: boolean;
};

function keyOf(item: Invalidation): string {
  return `${item.exact ? "exact" : "prefix"}:${JSON.stringify(item.queryKey)}`;
}

function resyncInvalidations(): Invalidation[] {
  return [
    { queryKey: itemsQueryKey, exact: false },
    { queryKey: ["line"], exact: false },
    { queryKey: stationsQueryKey, exact: false },
    { queryKey: agentsQueryKey, exact: false },
  ];
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parsed(data: string): unknown | undefined {
  try {
    return JSON.parse(data);
  } catch {
    return undefined;
  }
}

// null means the event is ignored. item events need a string itemId.
// station.changed and resync need JSON, and nothing more.
function invalidationsFor(name: string, data: string): Invalidation[] | null {
  if (name === "resync") {
    return parsed(data) === undefined ? null : resyncInvalidations();
  }
  if (name === "station.changed") {
    const body = parsed(data);
    if (body === undefined) return null;
    const items: Invalidation[] = [
      { queryKey: stationsQueryKey, exact: false },
      { queryKey: agentsQueryKey, exact: false },
    ];
    if (isRecord(body) && typeof body.stationId === "string") {
      items.push({
        queryKey: stationConfigKey(body.stationId),
        exact: true,
      });
    }
    return items;
  }
  if (name !== "item.changed" && name !== "message.created") return null;
  const body = parsed(data);
  if (!isRecord(body) || typeof body.itemId !== "string") return null;
  const itemId = body.itemId;
  if (name === "message.created") {
    return [
      { queryKey: [...itemQueryKey(itemId), "messages"], exact: false },
      { queryKey: itemQueryKey(itemId), exact: true },
    ];
  }
  return [
    { queryKey: itemQueryKey(itemId), exact: false },
    { queryKey: itemsQueryKey, exact: true },
    { queryKey: itemListsQueryKey, exact: false },
    { queryKey: ["line"], exact: false },
  ];
}

export function LiveEvents() {
  const queryClient = useQueryClient();
  const [reconnecting, setReconnecting] = useState(false);

  useEffect(() => {
    if (typeof EventSource === "undefined") return;

    const source = new EventSource(streamUrl);
    const pending = new Map<string, Invalidation>();
    let flushTimer: number | undefined;
    let noteTimer: number | undefined;
    let dropped = false;
    // Set on reconnect. Cleared when that reconnect delivers resync, so the
    // flush refreshes once.
    let refreshOnFlush = false;
    let stopped = false;

    const flush = () => {
      flushTimer = undefined;
      if (stopped) return;
      if (refreshOnFlush) {
        refreshOnFlush = false;
        for (const item of resyncInvalidations())
          pending.set(keyOf(item), item);
      }
      const batch = [...pending.values()];
      pending.clear();
      for (const item of batch) {
        void queryClient.invalidateQueries({
          queryKey: item.queryKey,
          exact: item.exact,
        });
      }
    };

    const enqueue = (items: Invalidation[]) => {
      for (const item of items) pending.set(keyOf(item), item);
      if (flushTimer !== undefined) return;
      flushTimer = window.setTimeout(flush, coalesceMs);
    };

    const onEvent = (event: Event) => {
      if (stopped || !(event instanceof MessageEvent)) return;
      if (typeof event.data !== "string") return;
      const items = invalidationsFor(event.type, event.data);
      if (!items) return;
      if (event.type === "resync") refreshOnFlush = false;
      enqueue(items);
    };

    source.addEventListener("item.changed", onEvent);
    source.addEventListener("message.created", onEvent);
    source.addEventListener("station.changed", onEvent);
    source.addEventListener("resync", onEvent);

    source.onopen = () => {
      if (stopped) return;
      window.clearTimeout(noteTimer);
      noteTimer = undefined;
      setReconnecting(false);
      if (!dropped) return;
      dropped = false;
      refreshOnFlush = true;
      if (flushTimer === undefined) {
        flushTimer = window.setTimeout(flush, coalesceMs);
      }
    };

    source.onerror = () => {
      if (stopped) return;
      if (source.readyState === EventSource.CLOSED) {
        dropped = false;
        refreshOnFlush = false;
        window.clearTimeout(noteTimer);
        noteTimer = undefined;
        setReconnecting(false);
        stopped = true;
        source.close();
        return;
      }
      dropped = true;
      if (noteTimer !== undefined) return;
      noteTimer = window.setTimeout(() => {
        noteTimer = undefined;
        if (stopped || source.readyState === EventSource.OPEN) return;
        setReconnecting(true);
      }, reconnectNoteMs);
    };

    return () => {
      stopped = true;
      window.clearTimeout(flushTimer);
      window.clearTimeout(noteTimer);
      source.close();
    };
  }, [queryClient]);

  if (!reconnecting) return null;
  return (
    <p
      role="status"
      className="pointer-events-none fixed right-4 bottom-4 z-40 rounded-md bg-card px-2.5 py-1 text-xs text-muted-foreground ring-1 ring-foreground/10"
    >
      Reconnecting...
    </p>
  );
}
