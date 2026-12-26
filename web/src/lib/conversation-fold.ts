import type { ArtifactSummary, Message } from "@/lib/api/types";
import {
  type ConversationEntry,
  conversationEntries,
  parseDecision,
  parseInspectionHeader,
  questionIsOpen,
} from "@/lib/conversation-messages";

export type PartKey = "before" | number;

export type ConversationPart = {
  key: PartKey;
  label: string;
  entries: ConversationEntry[];
  messages: Message[];
};

const findingLine = /^-\s+(major|minor):\s+/;
const clearedPrefix = /^Cleared:/;

export function isClearedNote(message: Message): boolean {
  return message.kind === "comment" && clearedPrefix.test(message.body);
}

export function isBareApproval(message: Message): boolean {
  const decision = parseDecision(message);
  return decision?.kind === "approved" && decision.reason == null;
}

export function versionsForStation(
  artifacts: ArtifactSummary[] | undefined,
  stationId: string | null,
): ArtifactSummary[] {
  if (!artifacts || stationId == null) return [];
  return artifacts
    .filter((row) => row.stationId === stationId)
    .sort((a, b) => a.version - b.version);
}

export function newestVersion(versions: ArtifactSummary[]): number | null {
  if (versions.length === 0) return null;
  return versions[versions.length - 1]?.version ?? null;
}

export function versionOfTime(
  createdAt: string,
  versions: ArtifactSummary[],
): PartKey {
  const at = Date.parse(createdAt);
  let found: number | null = null;
  for (const row of versions) {
    const submitted = Date.parse(row.createdAt);
    if (Number.isNaN(submitted)) continue;
    if (!Number.isNaN(at) && submitted > at) continue;
    if (found == null || row.version > found) found = row.version;
  }
  return found ?? "before";
}

function entryTime(entry: ConversationEntry): string {
  return entry.type === "question"
    ? entry.question.createdAt
    : entry.message.createdAt;
}

function entryMessages(entry: ConversationEntry): Message[] {
  return entry.type === "question"
    ? [entry.question, ...entry.answers]
    : [entry.message];
}

export function partKeyOf(
  entry: ConversationEntry,
  versions: ArtifactSummary[],
): PartKey {
  return versionOfTime(entryTime(entry), versions);
}

export function groupConversation(
  messages: Message[],
  versions: ArtifactSummary[],
): ConversationPart[] {
  const entries = conversationEntries(messages);
  const buckets = new Map<PartKey, ConversationEntry[]>();
  for (const entry of entries) {
    const key = partKeyOf(entry, versions);
    const list = buckets.get(key) ?? [];
    list.push(entry);
    buckets.set(key, list);
  }
  const parts: ConversationPart[] = [];
  const before = buckets.get("before") ?? [];
  if (before.length > 0) {
    parts.push(makePart("before", before));
  }
  const newest = newestVersion(versions);
  for (const row of versions) {
    const list = buckets.get(row.version) ?? [];
    if (list.length === 0 && row.version !== newest) continue;
    parts.push(makePart(row.version, list));
  }
  return parts;
}

function makePart(
  key: PartKey,
  entries: ConversationEntry[],
): ConversationPart {
  return {
    key,
    label: key === "before" ? "Before version 1" : `Version ${key}`,
    entries,
    messages: entries.flatMap(entryMessages),
  };
}

export function findingsInPart(messages: Message[]): number {
  let count = 0;
  for (const message of messages) {
    const header = parseInspectionHeader(message);
    if (header?.verdict !== "findings") continue;
    const listed = message.body
      .split("\n")
      .filter((line) => findingLine.test(line)).length;
    count += listed > 0 ? listed : 1;
  }
  return count;
}

function decisionPhrase(messages: Message[]): string | null {
  let phrase: string | null = null;
  for (const message of messages) {
    const decision = parseDecision(message);
    if (!decision) continue;
    if (decision.kind === "approved") phrase = "approved";
    else if (decision.kind === "changes") phrase = "changes requested";
    else phrase = "sent back";
  }
  return phrase;
}

export function foldedSummary(part: ConversationPart): string {
  const findings = findingsInPart(part.messages);
  const decision = decisionPhrase(part.messages);
  if (findings > 0 || decision) {
    const bits: string[] = [];
    if (findings === 1) bits.push("1 finding");
    else if (findings > 1) bits.push(`${findings} findings`);
    if (decision) bits.push(decision);
    return bits.join(", ");
  }
  const count = part.messages.length;
  return count === 1 ? "1 message" : `${count} messages`;
}

export function foldedRowLabel(part: ConversationPart): string {
  return `${part.label}  ${foldedSummary(part)}`;
}

export function openQuestionsIn(
  part: ConversationPart,
): Extract<ConversationEntry, { type: "question" }>[] {
  return part.entries.filter(
    (entry): entry is Extract<ConversationEntry, { type: "question" }> =>
      entry.type === "question" &&
      questionIsOpen(entry.question, entry.answers),
  );
}

export type NoteGroup =
  | { type: "entry"; entry: ConversationEntry }
  | { type: "cleared"; messages: Message[] }
  | { type: "approval"; message: Message };

export function groupAutomaticNotes(entries: ConversationEntry[]): NoteGroup[] {
  const groups: NoteGroup[] = [];
  let cleared: Message[] = [];

  function flushCleared() {
    if (cleared.length === 0) return;
    groups.push({ type: "cleared", messages: cleared });
    cleared = [];
  }

  for (const entry of entries) {
    if (entry.type === "message" && isClearedNote(entry.message)) {
      cleared.push(entry.message);
      continue;
    }
    flushCleared();
    if (entry.type === "message" && isBareApproval(entry.message)) {
      groups.push({ type: "approval", message: entry.message });
      continue;
    }
    groups.push({ type: "entry", entry });
  }
  flushCleared();
  return groups;
}

export function clearedLineLabel(messages: Message[]): string {
  if (messages.length === 1) return messages[0]?.body ?? "";
  const authors = new Set(messages.map((message) => message.author));
  const author = messages[0]?.author ?? "";
  if (authors.size === 1 && author.trim() !== "") {
    return `${author} cleared ${messages.length} upstream changes`;
  }
  return `${messages.length} upstream changes cleared`;
}

export function approvalLineLabel(message: Message): string {
  const decision = parseDecision(message);
  if (decision?.kind === "approved") return `Approved v${decision.version}`;
  return message.body;
}
