import { useSyncExternalStore } from "react";

const query = "(min-width: 640px)";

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

function snapshot(): "inline" | "sheet" {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return "inline";
  }
  return window.matchMedia(query).matches ? "inline" : "sheet";
}

// useConversationLayout follows the Tailwind sm breakpoint. A missing
// matchMedia (jsdom before the test helper, or an old browser) stays inline.
export function useConversationLayout(): "inline" | "sheet" {
  return useSyncExternalStore(subscribe, snapshot, () => "inline");
}
