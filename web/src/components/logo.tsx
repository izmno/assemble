import { Link } from "@tanstack/react-router";
import { cn } from "cn";

export function Mark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 32 16"
      aria-hidden="true"
      className={cn("size-6", className)}
    >
      <path
        d="M2 8h4.2M11.8 8h4.4M21.8 8h4.2"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
      <circle cx="8" cy="8" r="2.15" fill="currentColor" />
      <circle cx="18" cy="8" r="2.15" fill="currentColor" />
      <circle
        cx="28"
        cy="8"
        r="2.15"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
      />
    </svg>
  );
}

export function Logo({ className }: { className?: string }) {
  return (
    <Link
      to="/"
      aria-label="Assemble home"
      className={cn(
        "inline-flex items-center gap-2 rounded-md font-medium tracking-tight focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current",
        className,
      )}
    >
      <Mark />
      <span>Assemble</span>
    </Link>
  );
}
