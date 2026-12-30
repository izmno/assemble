import type { Artifact, Message } from "@/lib/api/types";

export type Inspection = Artifact["inspections"][number];
export type Finding = Inspection["findings"][number];

export type InspectionHeader = {
  version: number;
  kind: "agent" | "human";
  verdict: "pass" | "findings";
};

export type DecisionKind = "approved" | "changes" | "sent_back";

export type DecisionHeader = {
  kind: DecisionKind;
  version: number;
  reason: string | null;
};

const inspectionPattern =
  /^Inspection of v(\d+) \((agent|human)\): (pass|findings)\./;
const approvedPattern = /^Approved v(\d+)\./;
const changesPattern = /^Requested changes on v(\d+)\./;
const sentBackPattern = /^Sent back from station \S+ after v(\d+)\./;
const truncatedMark = "…(truncated)";

export function parseInspectionHeader(
  message: Message,
): InspectionHeader | null {
  if (message.role !== "inspector") return null;
  const match = inspectionPattern.exec(message.body);
  if (!match) return null;
  const version = Number(match[1]);
  const kind = match[2];
  const verdict = match[3];
  if (
    !Number.isSafeInteger(version) ||
    version < 1 ||
    (kind !== "agent" && kind !== "human") ||
    (verdict !== "pass" && verdict !== "findings")
  ) {
    return null;
  }
  return { version, kind, verdict };
}

function reasonAfter(body: string, header: string): string | null {
  if (body === header) return null;
  const prefix = `${header}\n\n`;
  if (!body.startsWith(prefix)) return null;
  const reason = body.slice(prefix.length);
  return reason === "" ? null : reason;
}

export function parseDecision(message: Message): DecisionHeader | null {
  const approved = approvedPattern.exec(message.body);
  if (approved?.[1]) {
    const version = Number(approved[1]);
    if (!Number.isSafeInteger(version) || version < 1) return null;
    return {
      kind: "approved",
      version,
      reason: reasonAfter(message.body, `Approved v${version}.`),
    };
  }
  const changes = changesPattern.exec(message.body);
  if (changes?.[1]) {
    const version = Number(changes[1]);
    if (!Number.isSafeInteger(version) || version < 1) return null;
    return {
      kind: "changes",
      version,
      reason: reasonAfter(message.body, `Requested changes on v${version}.`),
    };
  }
  const sent = sentBackPattern.exec(message.body);
  if (sent?.[1]) {
    const version = Number(sent[1]);
    if (!Number.isSafeInteger(version) || version < 1) return null;
    const headerEnd = message.body.indexOf(".");
    if (headerEnd < 0) return null;
    return {
      kind: "sent_back",
      version,
      reason: reasonAfter(message.body, message.body.slice(0, headerEnd + 1)),
    };
  }
  return null;
}

function detailsAppear(inspection: Inspection, body: string): boolean {
  if (inspection.summary && !body.includes(inspection.summary)) return false;
  return inspection.findings.every((finding) => body.includes(finding.text));
}

export function matchInspection(
  message: Message,
  inspections: Inspection[] | undefined,
): Inspection | null {
  const header = parseInspectionHeader(message);
  if (!header || !inspections) return null;
  const same = inspections.filter(
    (inspection) =>
      inspection.kind === header.kind && inspection.verdict === header.verdict,
  );
  if (same.length === 0) return null;
  const truncated = message.body.includes(truncatedMark);
  const matched = same.filter((inspection) =>
    detailsAppear(inspection, message.body),
  );
  if (matched.length === 1) return matched[0] ?? null;
  if (matched.length > 1) return matched[matched.length - 1] ?? null;
  if (truncated) return same[same.length - 1] ?? null;
  return null;
}

export function sameRecordedTimestamp(left: string, right: string): boolean {
  const a = Date.parse(left);
  const b = Date.parse(right);
  if (Number.isFinite(a) && Number.isFinite(b)) return a === b;
  return left === right;
}

// Agent names come only from the active inspection recorded at this entry's
// time. Verdict or summary text is not enough, and a missing unique match
// stays unmatched so the conversation can fall back to "agent".
export function matchActiveInspectionByTime(
  message: Message,
  inspections: Inspection[] | undefined,
): Inspection | null {
  if (!inspections) return null;
  const matched = inspections.filter((inspection) =>
    sameRecordedTimestamp(inspection.at, message.createdAt),
  );
  if (matched.length !== 1) return null;
  return matched[0] ?? null;
}

export function inspectingAgentName(
  inspection: Inspection | null | undefined,
): string | null {
  const name = inspection?.agent?.name.trim() ?? "";
  return name === "" ? null : name;
}

export function inspectingAccountHint(
  by: string | null | undefined,
): string | null {
  const account = by?.trim() ?? "";
  return account === "" ? null : `for ${account}`;
}

export function orderedFindings(findings: Finding[]): Finding[] {
  return [
    ...findings.filter((finding) => finding.severity === "major"),
    ...findings.filter((finding) => finding.severity === "minor"),
  ];
}

export function findingCounts(findings: Finding[]): {
  major: number;
  minor: number;
} {
  let major = 0;
  let minor = 0;
  for (const finding of findings) {
    if (finding.severity === "major") major += 1;
    else minor += 1;
  }
  return { major, minor };
}

export function cutAfterLines(
  text: string,
  limit: number,
): { text: string; cut: boolean } {
  const lines = text.split("\n");
  if (lines.length <= limit) return { text, cut: false };
  return { text: lines.slice(0, limit).join("\n"), cut: true };
}

// jsdom does not wrap text, so estimate displayed lines from length when
// layout metrics are missing. Real browsers use overflow measurement.
const charsPerLine = 72;

export function estimatedDisplayLines(text: string): number {
  if (text === "") return 0;
  return text.split("\n").reduce((total, line) => {
    if (line.length === 0) return total + 1;
    return total + Math.max(1, Math.ceil(line.length / charsPerLine));
  }, 0);
}

function lineHeightOf(node: HTMLElement): number {
  const content =
    node.firstElementChild instanceof HTMLElement
      ? node.firstElementChild
      : node;
  const parsed = Number.parseFloat(getComputedStyle(content).lineHeight);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
}

export function textOverflows(
  node: HTMLElement,
  source: string,
  limit: number,
): boolean {
  if (node.clientHeight === 0 && node.scrollHeight === 0) {
    return (
      cutAfterLines(source, limit).cut || estimatedDisplayLines(source) > limit
    );
  }
  const lineHeight = lineHeightOf(node);
  if (lineHeight === 0) {
    return (
      cutAfterLines(source, limit).cut || estimatedDisplayLines(source) > limit
    );
  }
  return node.scrollHeight > lineHeight * limit + 2;
}

export function decisionLabel(
  decision: DecisionHeader,
  stationName: string,
): string {
  if (decision.kind === "approved") return `Approved v${decision.version}`;
  if (decision.kind === "changes") {
    return `Changes requested v${decision.version}`;
  }
  return `Sent back to ${stationName}`;
}

export type ConversationEntry =
  | { type: "message"; message: Message }
  | { type: "question"; question: Message; answers: Message[] };

export function conversationEntries(messages: Message[]): ConversationEntry[] {
  const questionIds = new Set(
    messages
      .filter((message) => message.kind === "question")
      .map((message) => message.id),
  );
  const answersByQuestion = new Map<string, Message[]>();
  for (const message of messages) {
    if (
      message.kind !== "answer" ||
      message.replyTo == null ||
      !questionIds.has(message.replyTo)
    ) {
      continue;
    }
    const list = answersByQuestion.get(message.replyTo) ?? [];
    list.push(message);
    answersByQuestion.set(message.replyTo, list);
  }
  const entries: ConversationEntry[] = [];
  for (const message of messages) {
    if (
      message.kind === "answer" &&
      message.replyTo != null &&
      questionIds.has(message.replyTo)
    ) {
      continue;
    }
    if (message.kind === "question") {
      entries.push({
        type: "question",
        question: message,
        answers: answersByQuestion.get(message.id) ?? [],
      });
      continue;
    }
    entries.push({ type: "message", message });
  }
  return entries;
}

export function questionIsOpen(question: Message, answers: Message[]): boolean {
  return (
    question.kind === "question" && !question.resolved && answers.length === 0
  );
}

export function answerFieldRows(value: string): number {
  if (value === "") return 1;
  return Math.max(1, value.split("\n").length);
}
