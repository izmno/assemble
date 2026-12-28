import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";

export function ClaimAccountHint({
  hint,
  children,
  className,
}: {
  hint: string | null;
  children: ReactNode;
  className?: string;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);

  useLayoutEffect(() => {
    const node = ref.current;
    if (!node || !hint) {
      setOpen(false);
      return;
    }
    const nested = node.querySelector<HTMLElement>(
      "a[href], button, [tabindex]:not([tabindex='-1'])",
    );
    const host = node.closest("a") ?? nested ?? node;
    if (host === node) node.tabIndex = 0;
    else node.removeAttribute("tabindex");

    const show = () => setOpen(true);
    const hide = () => setOpen(false);
    node.addEventListener("mouseenter", show);
    node.addEventListener("mouseleave", hide);
    host.addEventListener("focus", show);
    host.addEventListener("blur", hide);
    return () => {
      node.removeEventListener("mouseenter", show);
      node.removeEventListener("mouseleave", hide);
      host.removeEventListener("focus", show);
      host.removeEventListener("blur", hide);
      node.removeAttribute("tabindex");
    };
  }, [hint]);

  if (!hint) return children;

  return (
    <span
      ref={ref}
      className={cn("relative inline-block min-w-0 max-w-full", className)}
    >
      {children}
      {open ? (
        <span
          role="tooltip"
          className="absolute top-full left-0 z-10 mt-1 max-w-full rounded-md bg-foreground px-2 py-1 text-xs break-words text-background"
        >
          {hint}
        </span>
      ) : null}
    </span>
  );
}
