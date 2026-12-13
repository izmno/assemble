import { act } from "@testing-library/react";

type ChangeListener = () => void;

type Entry = {
  listeners: Set<ChangeListener>;
  list: MediaQueryList;
};

const entries = new Map<string, Entry>();
let width = 1280;
let installed = false;

function queryMatches(query: string): boolean {
  const min = /\(\s*min-width:\s*(\d+(?:\.\d+)?)px\s*\)/.exec(query);
  const pixels = min?.[1];
  if (!pixels) return false;
  return width >= Number(pixels);
}

function install() {
  if (installed) return;
  installed = true;
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaQueryList => {
      const found = entries.get(query);
      if (found) return found.list;
      const listeners = new Set<ChangeListener>();
      const list = {
        get matches() {
          return queryMatches(query);
        },
        media: query,
        onchange: null,
        addListener(listener: ChangeListener) {
          listeners.add(listener);
        },
        removeListener(listener: ChangeListener) {
          listeners.delete(listener);
        },
        addEventListener(
          type: string,
          listener: EventListenerOrEventListenerObject,
        ) {
          if (type === "change" && typeof listener === "function") {
            listeners.add(listener as ChangeListener);
          }
        },
        removeEventListener(
          type: string,
          listener: EventListenerOrEventListenerObject,
        ) {
          if (type === "change" && typeof listener === "function") {
            listeners.delete(listener as ChangeListener);
          }
        },
        dispatchEvent() {
          return false;
        },
      } as MediaQueryList;
      entries.set(query, { listeners, list });
      return list;
    },
  });
}

// setViewportWidth replaces matchMedia so (min-width: Npx) follows `width`.
// Call it before render, and inside a test to resize; listeners update in act.
export function setViewportWidth(next: number) {
  width = next;
  install();
  const listeners = [...entries.values()].flatMap((entry) => [
    ...entry.listeners,
  ]);
  if (listeners.length === 0) return;
  act(() => {
    for (const listener of listeners) listener();
  });
}
