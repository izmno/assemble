import { cn } from "cn";
import { useLayoutEffect, useRef, useState } from "react";
import { MarkdownView } from "@/components/markdown-view";
import {
  cutAfterLines,
  estimatedDisplayLines,
  textOverflows,
} from "@/lib/conversation-messages";

function clampClass(limit: number) {
  return limit <= 3 ? "line-clamp-3" : "line-clamp-8";
}

export function ClippedText({
  source,
  limit,
  neverCut = false,
}: {
  source: string;
  limit: number;
  neverCut?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [overflows, setOverflows] = useState(
    () => !neverCut && estimatedDisplayLines(source) > limit,
  );
  const box = useRef<HTMLDivElement>(null);
  const newline = neverCut
    ? { text: source, cut: false }
    : cutAfterLines(source, limit);
  const cut = !neverCut && (newline.cut || overflows);
  const clamped = cut && !open;
  const shown = clamped && newline.cut ? newline.text : source;

  useLayoutEffect(() => {
    if (neverCut) {
      setOverflows(false);
      return;
    }
    const node = box.current;
    if (!node) return;

    const measure = () => {
      if (open) return;
      setOverflows(textOverflows(node, source, limit));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [source, limit, neverCut, open]);

  return (
    <div className="flex flex-col items-start gap-1">
      <div
        ref={box}
        className={cn("w-full min-w-0", clamped && clampClass(limit))}
      >
        <MarkdownView source={shown} />
      </div>
      {cut ? (
        <button
          type="button"
          className="text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          aria-expanded={open}
          onClick={() => setOpen((current) => !current)}
        >
          {open ? "Show less" : "Show all"}
        </button>
      ) : null}
    </div>
  );
}
