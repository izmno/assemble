import { useSyncExternalStore } from "react";

const query = "(min-width: 768px)";

function subscribe(onStoreChange: () => void) {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return () => {};
  }
  const media = window.matchMedia(query);
  media.addEventListener("change", onStoreChange);
  return () => media.removeEventListener("change", onStoreChange);
}

function snapshot(): boolean {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return true;
  }
  return window.matchMedia(query).matches;
}

// Board columns fill the viewport from 768px up. A missing matchMedia stays
// wide so tests that never set a width keep the desktop board.
export function useBoardWideScreen(): boolean {
  return useSyncExternalStore(subscribe, snapshot, () => true);
}
