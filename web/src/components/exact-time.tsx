import { useId, useState } from "react";
import { formatDayMonth, formatExactTime } from "@/lib/format";

const tip =
  "pointer-events-none invisible absolute top-full left-0 z-20 mt-1 w-max rounded-md bg-foreground px-2 py-1 text-xs whitespace-nowrap text-background peer-hover:visible peer-focus-visible:visible";

export function ExactTime({ value }: { value: string }) {
  const short = formatDayMonth(value);
  const exact = formatExactTime(value);
  const tipId = useId();
  const [open, setOpen] = useState(false);
  const [suppressed, setSuppressed] = useState(false);
  if (!short || !exact) return null;
  return (
    <span className="relative inline">
      <time
        dateTime={new Date(value).toISOString()}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: the date is a keyboard control for the exact time
        tabIndex={0}
        aria-describedby={tipId}
        className="peer rounded-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={() => setOpen((current) => !current)}
        onKeyDown={(event) => {
          if (event.key !== "Escape") return;
          event.preventDefault();
          event.stopPropagation();
          setSuppressed(true);
        }}
        onBlur={() => setSuppressed(false)}
      >
        {open ? exact : short}
      </time>
      <span id={tipId} role="tooltip" hidden={suppressed} className={tip}>
        {exact}
      </span>
    </span>
  );
}
