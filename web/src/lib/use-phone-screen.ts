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
    return false;
  }
  return !window.matchMedia(query).matches;
}

// Phone is a viewport under 768px. A missing matchMedia stays desktop-sized
// so tests that never set a width keep the wide review bar.
export function usePhoneScreen(): boolean {
  return useSyncExternalStore(subscribe, snapshot, () => false);
}
