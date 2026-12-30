import type { Line } from "@/lib/api/types";

export const rememberedLinePageKey = "assemble.line.page";

export type LinePageSearch = {
  line?: string;
};

function text(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

export function parseLinePageSearch(
  search: Record<string, unknown>,
): LinePageSearch {
  const line = text(search.line);
  return line ? { line } : {};
}

export function readRememberedLinePage(): string | null {
  try {
    const stored = localStorage.getItem(rememberedLinePageKey);
    return stored && stored.trim() !== "" ? stored : null;
  } catch {
    return null;
  }
}

export function rememberLinePage(lineId: string) {
  try {
    localStorage.setItem(rememberedLinePageKey, lineId);
  } catch {
    // Storage can be blocked. The choice still follows the URL.
  }
}

export function isKnownLine(
  value: string | null | undefined,
  lines: Line[],
): value is string {
  if (!value) return false;
  return lines.some((line) => line.id === value);
}

export function resolveLinePageChoice(options: {
  urlLine?: string;
  storedLine?: string | null;
  lines: Line[];
}): { lineId: string | null; unknown: boolean } {
  const { urlLine, storedLine, lines } = options;
  const first = lines[0]?.id ?? null;
  if (urlLine && !isKnownLine(urlLine, lines)) {
    return { lineId: first, unknown: true };
  }
  if (urlLine && isKnownLine(urlLine, lines)) {
    return { lineId: urlLine, unknown: false };
  }
  if (isKnownLine(storedLine, lines)) {
    return { lineId: storedLine, unknown: false };
  }
  return { lineId: first, unknown: false };
}

// One line keeps the baseline address. More than one line names the chosen line.
export function linePageSearchFor(
  lineId: string | undefined,
  lineCount: number,
): LinePageSearch {
  if (!lineId || lineCount <= 1) return {};
  return { line: lineId };
}
