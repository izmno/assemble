import type { Item } from "@/lib/api/types";
import type { ReviewStationGroup } from "@/lib/review-queue";

export type ReviewResult =
  | "open"
  | "approved"
  | "changes_requested"
  | "sent_back"
  | "rejected"
  | "skipped"
  | "no_longer_waiting";

export type ReviewEntry = {
  itemId: string;
  number: number | null;
  title: string;
  stationId: string;
  result: ReviewResult;
  sentBackTo?: string;
};

export type ComposerKind = "comment" | "question";

export type ItemDraft = {
  composer: string;
  kind: ComposerKind;
  answers: Record<string, string>;
  changesComment: string;
  changesEdited: boolean;
  changesOpen: boolean;
  sendBackReason: string;
  sendBackTarget: string;
  sendBackOpen: boolean;
  rejectReason: string;
  rejectOpen: boolean;
};

export type ReviewPageStart = {
  kind: "review";
  project?: string;
};

export type ReviewBoardStart = {
  kind: "board";
  q?: string;
  project?: string;
  status?: string;
  stationId?: string;
};

export type ReviewStartPage = ReviewPageStart | ReviewBoardStart;

export type ReviewSession = {
  entries: ReviewEntry[];
  startProject?: string;
  startPage: ReviewStartPage;
  drafts: Record<string, ItemDraft>;
};

export type ReviewDecision =
  | { kind: "approved"; nextStation?: string }
  | { kind: "changes_requested" }
  | { kind: "sent_back"; station: string }
  | { kind: "rejected" };

const emptyDraft = (): ItemDraft => ({
  composer: "",
  kind: "comment",
  answers: {},
  changesComment: "",
  changesEdited: false,
  changesOpen: false,
  sendBackReason: "",
  sendBackTarget: "",
  sendBackOpen: false,
  rejectReason: "",
  rejectOpen: false,
});

let session: ReviewSession | null = null;
let decidingItemId: string | null = null;
let reviewViewItemId: string | null = null;
const listeners = new Set<() => void>();

function emit() {
  for (const listener of listeners) listener();
}

export function subscribeReviewSession(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getReviewSession(): ReviewSession | null {
  return session;
}

export function resetReviewSession() {
  session = null;
  decidingItemId = null;
  reviewViewItemId = null;
  emit();
}

export function setReviewViewItem(itemId: string | null) {
  reviewViewItemId = itemId;
}

export function reviewViewIsActive(itemId: string) {
  return reviewViewItemId === itemId;
}

export function setReviewDeciding(itemId: string | null) {
  decidingItemId = itemId;
}

export function reviewIsDeciding(itemId: string) {
  return decidingItemId === itemId;
}

type ReviewDecisionHandler = (item: Item, decision: ReviewDecision) => void;

let decisionHandler: ReviewDecisionHandler | null = null;

export function setReviewDecisionHandler(
  handler: ReviewDecisionHandler | null,
) {
  decisionHandler = handler;
}

export function notifyReviewDecision(item: Item, decision: ReviewDecision) {
  const current = session;
  if (!current || reviewViewItemId !== item.id) return false;
  const entry = current.entries.find((row) => row.itemId === item.id);
  if (entry?.result !== "open") return false;
  decisionHandler?.(item, decision);
  return true;
}

export function startReviewSession(
  entries: ReviewEntry[],
  startProject?: string,
  startPage?: ReviewStartPage,
) {
  session = {
    entries: entries.map((entry) => ({ ...entry, result: "open" })),
    startProject,
    startPage: startPage ?? {
      kind: "review",
      ...(startProject ? { project: startProject } : {}),
    },
    drafts: {},
  };
  emit();
}

export function reviewEntriesFromGroups(
  groups: ReviewStationGroup[],
  stationId?: string,
): ReviewEntry[] {
  const chosen = stationId
    ? groups.filter((group) => group.station.id === stationId)
    : groups;
  return chosen.flatMap((group) =>
    group.items.map((item) => ({
      itemId: item.id,
      number: item.number ?? null,
      title: item.title,
      stationId: group.station.id,
      result: "open" as const,
    })),
  );
}

export function stillWaiting(
  item: Pick<Item, "status" | "stationId">,
  stationId: string,
): boolean {
  return (
    (item.status ?? "in_progress") === "awaiting_review" &&
    item.stationId === stationId
  );
}

export function nextTodoIndex(
  entries: ReviewEntry[],
  currentIndex: number,
): number | null {
  const total = entries.length;
  if (total === 0) return null;
  for (let step = 1; step < total; step += 1) {
    const index = (currentIndex + step + total) % total;
    if (entries[index]?.result === "open") return index;
  }
  return null;
}

export function firstTodoIndex(entries: ReviewEntry[]): number | null {
  const index = entries.findIndex((entry) => entry.result === "open");
  return index >= 0 ? index : null;
}

export function setEntryResult(
  index: number,
  result: ReviewResult,
  extra?: { sentBackTo?: string },
) {
  if (!session) return;
  const entry = session.entries[index];
  if (!entry) return;
  session = {
    ...session,
    entries: session.entries.map((row, rowIndex) =>
      rowIndex === index
        ? { ...row, result, sentBackTo: extra?.sentBackTo }
        : row,
    ),
  };
  emit();
}

export function markNoLongerWaiting(index: number) {
  const entry = session?.entries[index];
  if (entry?.result !== "open") return;
  setEntryResult(index, "no_longer_waiting");
}

export function itemNumberLabel(number: number | null | undefined): string {
  return typeof number === "number" && number >= 1 ? `#${number}` : "Item";
}

export function resultLabel(entry: ReviewEntry): string {
  switch (entry.result) {
    case "open":
      return "To do";
    case "approved":
      return "Approved";
    case "changes_requested":
      return "Changes requested";
    case "sent_back":
      return entry.sentBackTo
        ? `Sent back to ${entry.sentBackTo}`
        : "Sent back";
    case "rejected":
      return "Rejected";
    case "skipped":
      return "Skipped";
    case "no_longer_waiting":
      return "No longer waiting";
  }
}

export function decisionMessage(
  number: number | null | undefined,
  decision: ReviewDecision,
): string {
  const label = itemNumberLabel(number);
  switch (decision.kind) {
    case "approved":
      return decision.nextStation
        ? `${label} approved. Moved to ${decision.nextStation}.`
        : `${label} approved. Item done.`;
    case "changes_requested":
      return `${label} changes requested.`;
    case "sent_back":
      return `${label} sent back to ${decision.station}.`;
    case "rejected":
      return `${label} rejected.`;
  }
}

export function parseReviewPosition(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isInteger(value) && value >= 1) {
    return value;
  }
  if (typeof value === "string" && /^[1-9][0-9]*$/.test(value)) {
    return Number(value);
  }
  return undefined;
}

export function emptyItemDraft(): ItemDraft {
  return emptyDraft();
}

export function getItemDraft(itemId: string): ItemDraft {
  return session?.drafts[itemId] ?? emptyDraft();
}

export function patchItemDraft(itemId: string, patch: Partial<ItemDraft>) {
  if (!session) return;
  const current = session.drafts[itemId] ?? emptyDraft();
  session = {
    ...session,
    drafts: {
      ...session.drafts,
      [itemId]: { ...current, ...patch },
    },
  };
  emit();
}

function draftHasText(draft: ItemDraft): boolean {
  if (draft.composer.trim() !== "") return true;
  if (Object.values(draft.answers).some((value) => value.trim() !== "")) {
    return true;
  }
  if (draft.changesComment.trim() !== "") return true;
  if (draft.sendBackReason.trim() !== "") return true;
  if (draft.rejectReason.trim() !== "") return true;
  return false;
}

export function reviewHasUnsentText(): boolean {
  if (!session) return false;
  return Object.values(session.drafts).some(draftHasText);
}

export function startPageSearch(startProject?: string): { project?: string } {
  return startProject ? { project: startProject } : {};
}

export function boardStartSearch(start: ReviewBoardStart): {
  q?: string;
  project?: string;
  status?: string;
  stationId?: string;
} {
  return {
    ...(start.q ? { q: start.q } : {}),
    ...(start.project ? { project: start.project } : {}),
    ...(start.status ? { status: start.status } : {}),
    ...(start.stationId ? { stationId: start.stationId } : {}),
  };
}

export function reviewStartLocation(
  current: ReviewSession | null,
):
  | { to: "/board"; search: ReturnType<typeof boardStartSearch> }
  | { to: "/review"; search: { project?: string } } {
  if (current?.startPage.kind === "board") {
    return { to: "/board", search: boardStartSearch(current.startPage) };
  }
  return {
    to: "/review",
    search: startPageSearch(current?.startProject),
  };
}
