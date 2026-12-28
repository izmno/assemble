import { type RefObject, useLayoutEffect, useState } from "react";

export const boardColumnMin = 320;
const bottomPad = 32;

export type BoardLayout = "narrow" | "fill" | "min";

export type BoardFill = {
  layout: BoardLayout;
  height: number | null;
};

function availableBelow(region: HTMLElement): number {
  const top = region.getBoundingClientRect().top + window.scrollY;
  return window.innerHeight - top - bottomPad;
}

// On a wide screen the columns fill the viewport below the filters. When less
// than 320px is left, each column stays 320px tall and the page scrolls too.
export function useBoardFillHeight(
  wide: boolean,
  regionRef: RefObject<HTMLElement | null>,
  active: boolean,
): BoardFill {
  const [fill, setFill] = useState<BoardFill>({
    layout: wide ? "fill" : "narrow",
    height: null,
  });

  useLayoutEffect(() => {
    if (!wide) {
      setFill({ layout: "narrow", height: null });
      return;
    }
    if (!active) {
      setFill({ layout: "fill", height: null });
      return;
    }

    const measure = () => {
      const region = regionRef.current;
      if (!region) return;
      const available = availableBelow(region);
      const next: BoardFill =
        available >= boardColumnMin
          ? { layout: "fill", height: Math.round(available) }
          : { layout: "min", height: null };
      setFill((current) =>
        current.layout === next.layout && current.height === next.height
          ? current
          : next,
      );
    };

    measure();
    const observer =
      typeof ResizeObserver === "function" ? new ResizeObserver(measure) : null;
    if (observer) {
      observer.observe(document.documentElement);
      if (regionRef.current) observer.observe(regionRef.current);
      const board = regionRef.current?.parentElement;
      if (board) observer.observe(board);
    }
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [wide, regionRef, active]);

  useLayoutEffect(() => {
    if (fill.layout !== "fill" || fill.height == null) return;
    const html = document.documentElement;
    const previous = html.style.overflow;
    html.style.overflow = "hidden";
    if (window.scrollY !== 0) window.scrollTo(0, 0);
    return () => {
      html.style.overflow = previous;
    };
  }, [fill.layout, fill.height]);

  if (!wide) return { layout: "narrow", height: null };
  return fill;
}
