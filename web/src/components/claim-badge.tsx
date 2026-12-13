import { useEffect, useState } from "react";

const refreshMs = 30_000;

export type ClaimBadgeClaim = {
  by: string;
  role: string;
  expiresAt: string;
};

function roleAtWork(role: string): string {
  if (role === "builder") return "Builder at work";
  if (role === "inspector") return "Inspector at work";
  return `${role} at work`;
}

function claimBadgeText(
  claim: ClaimBadgeClaim | null | undefined,
  now: number,
): string | null {
  if (!claim) return null;
  const end = Date.parse(claim.expiresAt);
  if (Number.isNaN(end) || end <= now) return null;
  const minutes = Math.max(1, Math.ceil((end - now) / 60_000));
  const name = claim.by.trim();
  const parts = [roleAtWork(claim.role)];
  if (name !== "") parts.push(name);
  parts.push(`${minutes}m`);
  return parts.join(" - ");
}

export function ClaimBadge({ claim }: { claim?: ClaimBadgeClaim | null }) {
  const [, setTick] = useState(0);

  useEffect(() => {
    if (!claim) return;
    const end = Date.parse(claim.expiresAt);
    if (Number.isNaN(end) || end <= Date.now()) return;
    const id = window.setInterval(() => {
      setTick((tick) => tick + 1);
    }, refreshMs);
    return () => window.clearInterval(id);
  }, [claim]);

  const text = claimBadgeText(claim, Date.now());
  if (!text) return null;
  return (
    <span className="min-w-0 break-words text-xs text-muted-foreground">
      {text}
    </span>
  );
}
