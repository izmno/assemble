import type { ReactNode } from "react";

export function EmptyState({
  kicker,
  title,
  description,
  children,
}: {
  kicker: string;
  title: string;
  description: string;
  children?: ReactNode;
}) {
  return (
    <div className="mx-auto flex w-full max-w-lg flex-col items-start gap-3 py-10">
      <p className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase">
        {kicker}
      </p>
      <h1 className="text-2xl font-medium tracking-tight">{title}</h1>
      <p className="text-sm leading-6 text-muted-foreground">{description}</p>
      {children}
    </div>
  );
}
