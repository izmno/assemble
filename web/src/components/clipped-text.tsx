import { useState } from "react";
import { MarkdownView } from "@/components/markdown-view";
import { cutAfterLines } from "@/lib/conversation-messages";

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
  const clipped = neverCut
    ? { text: source, cut: false }
    : cutAfterLines(source, limit);
  const shown = open || !clipped.cut ? source : clipped.text;
  return (
    <div className="flex flex-col items-start gap-1">
      <MarkdownView source={shown} />
      {clipped.cut ? (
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
