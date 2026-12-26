import { type RefObject, useLayoutEffect, useState } from "react";

const paneMin = 400;
const bottomPad = 32;

function chromeHeight(row: HTMLElement): number {
  let maxChrome = 0;
  for (const column of row.children) {
    if (!(column instanceof HTMLElement)) continue;
    let chrome = 0;
    for (const part of column.children) {
      if (!(part instanceof HTMLElement)) continue;
      const slot = part.getAttribute("data-slot");
      if (slot === "document-pane" || slot === "side-pane") continue;
      chrome += part.offsetHeight;
    }
    maxChrome = Math.max(maxChrome, chrome);
  }
  return maxChrome;
}

// On a wide screen the panes fill the viewport below the chrome above them.
// When less than 400px is left, the panes stay 400px and the page scrolls.
export function usePaneFillHeight(
  wide: boolean,
  rowRef: RefObject<HTMLElement | null>,
): number | null {
  const [height, setHeight] = useState<number | null>(null);

  useLayoutEffect(() => {
    if (!wide) {
      setHeight(null);
      return;
    }

    const measure = () => {
      const row = rowRef.current;
      if (!row) return;
      const top = row.getBoundingClientRect().top + window.scrollY;
      const available = window.innerHeight - top - bottomPad;
      const needed = paneMin + chromeHeight(row);
      const next = available >= needed ? Math.round(available) : null;
      setHeight((current) => (current === next ? current : next));
    };

    measure();
    const observer =
      typeof ResizeObserver === "function" ? new ResizeObserver(measure) : null;
    if (observer && rowRef.current) observer.observe(rowRef.current);
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [wide, rowRef]);

  return wide ? height : null;
}
