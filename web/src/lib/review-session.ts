import type { Item } from "@/lib/api/types";
import {
  type ReviewStationGroup,
  reviewItemStationId,
} from "@/lib/review-queue";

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
  line?: string;
};

export type ReviewStartPage = ReviewPageStart | ReviewBoardStart;

export type ReviewSession = {
  entries: ReviewEntry[];
  startProject?: string;
  startPage: ReviewStartPage;
  startStationId?: string;
  lastShownIndex: number;
  drafts: Record<string, ItemDraft>;
};

export type ReviewSearch = number | "end";

export const handledResultOrder = [
  "skipped",
  "changes_requested",
  "sent_back",
  "rejected",
  "no_longer_waiting",
] as const;

export type HandledReviewResult = (typeof handledResultOrder)[number];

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
  startStationId?: string,
) {
  session = {
    entries: entries.map((entry) => ({ ...entry, result: "open" })),
    startProject,
    startPage: startPage ?? {
      kind: "review",
      ...(startProject ? { project: startProject } : {}),
    },
    startStationId,
    lastShownIndex: 0,
    drafts: {},
  };
  emit();
}

export function setLastShownIndex(index: number) {
  if (!session) return;
  if (index < 0 || index >= session.entries.length) return;
  if (session.lastShownIndex === index) return;
  session = { ...session, lastShownIndex: index };
  emit();
}

export function lastShownEntry(
  current: ReviewSession | null = session,
): ReviewEntry | null {
  if (!current || current.entries.length === 0) return null;
  return (
    current.entries[current.lastShownIndex] ??
    current.entries[current.entries.length - 1] ??
    null
  );
}

export function reviewIsFinished(entries: ReviewEntry[]): boolean {
  return (
    entries.length > 0 && entries.every((entry) => entry.result !== "open")
  );
}

export function skippedEntries(entries: ReviewEntry[]): ReviewEntry[] {
  return entries.filter((entry) => entry.result === "skipped");
}

export function reopenSkippedEntries(): number | null {
  if (!session) return null;
  let first: number | null = null;
  const entries = session.entries.map((entry, index) => {
    if (entry.result !== "skipped") return entry;
    if (first == null) first = index;
    return { ...entry, result: "open" as const };
  });
  if (first == null) return null;
  session = { ...session, entries };
  emit();
  return first;
}

export function resultCount(
  entries: ReviewEntry[],
  result: ReviewResult,
): number {
  return entries.filter((entry) => entry.result === result).length;
}

export function finishedHeading(count: number): string {
  if (count === 1) return "You've been through 1 item";
  return `You've been through all ${count} items`;
}

export function resultCountLabel(
  count: number,
  result: Exclude<ReviewResult, "open">,
): string {
  switch (result) {
    case "approved":
      return `(${count} approved)`;
    case "changes_requested":
      return `(${count} changes requested)`;
    case "skipped":
      return `(${count} skipped)`;
    case "sent_back":
      return `(${count} sent back)`;
    case "rejected":
      return `(${count} rejected)`;
    case "no_longer_waiting":
      return `(${count} no longer waiting)`;
  }
}

export function visibleResultCounts(entries: ReviewEntry[]): string[] {
  const order: Exclude<ReviewResult, "open">[] = [
    "approved",
    "changes_requested",
    "skipped",
    "sent_back",
    "rejected",
    "no_longer_waiting",
  ];
  return order.flatMap((result) => {
    const count = resultCount(entries, result);
    return count >= 1 ? [resultCountLabel(count, result)] : [];
  });
}

export function handledEndEntries(entries: ReviewEntry[]): ReviewEntry[] {
  return handledResultOrder.flatMap((result) =>
    entries.filter((entry) => entry.result === result),
  );
}

export function approvedEndEntries(entries: ReviewEntry[]): ReviewEntry[] {
  return entries.filter((entry) => entry.result === "approved");
}

export function skippedActionLabel(count: number): string {
  if (count === 1) return "Go to the skipped item";
  return `Review ${count} skipped items`;
}

export function waitingNowLine(count: number): string {
  if (count === 1) return "1 more item waits now";
  return `${count} more items wait now`;
}

export function waitingNowActionLabel(count: number): string {
  if (count === 1) return "Review it";
  return "Review them";
}

export function backToStartLabel(page: ReviewStartPage): string {
  return page.kind === "board" ? "Back to the Board" : "Back to Review";
}

export function reviewStartQuery(
  current: ReviewSession | null,
): string | undefined {
  return current?.startPage.kind === "board" ? current.startPage.q : undefined;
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
      stationId: reviewItemStationId(item, group.station.id),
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
    (item.stationId ?? "") === stationId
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

export function parseReviewSearch(value: unknown): ReviewSearch | undefined {
  if (value === "end") return "end";
  return parseReviewPosition(value);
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
  line?: string;
} {
  return {
    ...(start.q ? { q: start.q } : {}),
    ...(start.project ? { project: start.project } : {}),
    ...(start.status ? { status: start.status } : {}),
    ...(start.stationId ? { stationId: start.stationId } : {}),
    ...(start.line ? { line: start.line } : {}),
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
