import { cn } from "cn";
import { useEffect, useId, useRef, useState } from "react";
import { ClippedText } from "@/components/clipped-text";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useArtifact } from "@/lib/api/artifacts";
import type { Message } from "@/lib/api/types";
import {
  decisionLabel,
  findingCounts,
  type Inspection,
  matchInspection,
  orderedFindings,
  parseDecision,
  parseInspectionHeader,
} from "@/lib/conversation-messages";
import { formatDate } from "@/lib/format";
import { initials } from "@/lib/initials";
import { formatRelativeTime } from "@/lib/relative-time";

function AuthorMark({
  shape,
  label,
}: {
  shape: "round" | "square";
  label: string;
}) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex size-6 shrink-0 items-center justify-center bg-muted text-xs font-medium text-muted-foreground",
        shape === "round" ? "rounded-full" : "rounded-sm",
      )}
    >
      {label}
    </span>
  );
}

function BuilderLabel({ name }: { name: string }) {
  const [open, setOpen] = useState(false);
  return (
    <button
      type="button"
      className="rounded-sm font-medium outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
    >
      Builder
      {open && name ? <span className="font-normal"> {name}</span> : null}
    </button>
  );
}

function AuthorLine({
  message,
  inspection,
}: {
  message: Message;
  inspection: Inspection | null;
}) {
  if (message.role === "builder") {
    return (
      <>
        <AuthorMark shape="square" label="B" />
        <BuilderLabel name={message.author} />
      </>
    );
  }
  if (message.role === "inspector") {
    const header = parseInspectionHeader(message);
    const extra =
      header?.kind === "agent"
        ? "agent"
        : header?.kind === "human"
          ? message.author || inspection?.by || ""
          : message.author;
    return (
      <>
        <AuthorMark shape="square" label="I" />
        <span className="font-medium">Inspector</span>
        {extra ? <span>{extra}</span> : null}
      </>
    );
  }
  const blank = message.author.trim() === "";
  return (
    <>
      <AuthorMark
        shape="round"
        label={blank ? "?" : initials(message.author)}
      />
      {blank ? null : <span>{message.author}</span>}
    </>
  );
}

function keyedFindings(findings: Inspection["findings"]) {
  const seen = new Map<string, number>();
  return findings.map((finding) => {
    const base = `${finding.severity}:${finding.text}`;
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return { finding, key: count === 0 ? base : `${base}:${count}` };
  });
}

function FindingCard({ finding }: { finding: Inspection["findings"][number] }) {
  return (
    <article className="rounded-lg border border-border px-3 py-2">
      <p className="text-sm font-medium">{finding.severity.toUpperCase()}</p>
      <ClippedText source={finding.text} limit={3} />
    </article>
  );
}

function InspectionBody({
  header,
  inspection,
  informOnly,
}: {
  header: NonNullable<ReturnType<typeof parseInspectionHeader>>;
  inspection: Inspection;
  informOnly: boolean;
}) {
  const counts = findingCounts(inspection.findings);
  const passed = header.verdict === "pass";
  const hasFindings = inspection.findings.length > 0;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm">
        {passed ? (
          <span className="font-medium text-emerald-600">Passed</span>
        ) : null}
        {counts.major > 0 ? <span>{`(${counts.major} major)`}</span> : null}
        {counts.minor > 0 ? <span>{`(${counts.minor} minor)`}</span> : null}
        <span>{`v${header.version}`}</span>
        {informOnly && hasFindings ? (
          <span className="text-muted-foreground">For information</span>
        ) : null}
      </div>
      {inspection.summary ? (
        <ClippedText source={inspection.summary} limit={8} />
      ) : null}
      {keyedFindings(orderedFindings(inspection.findings)).map(
        ({ finding, key }) => (
          <FindingCard key={key} finding={finding} />
        ),
      )}
    </div>
  );
}

function DecisionBody({
  message,
  stationName,
}: {
  message: Message;
  stationName: string;
}) {
  const decision = parseDecision(message);
  if (!decision) return <ClippedText source={message.body} limit={8} />;
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium">
        {decisionLabel(decision, stationName)}
      </p>
      {decision.reason ? (
        <ClippedText source={decision.reason} limit={8} />
      ) : null}
    </div>
  );
}

export function ConversationMessage({
  message,
  itemId,
  stationId,
  stationName,
  informOnly,
  readOnly,
  answering,
  answerText,
  answerError,
  pending,
  onAnswer,
  onAnswerText,
  onCancelAnswer,
  onSendAnswer,
  onRetryAnswer,
}: {
  message: Message;
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
  readOnly: boolean;
  answering: boolean;
  answerText: string;
  answerError: string | null;
  pending: boolean;
  onAnswer: () => void;
  onAnswerText: (value: string) => void;
  onCancelAnswer: () => void;
  onSendAnswer: () => void;
  onRetryAnswer: () => void;
}) {
  const answerId = useId();
  const open = message.kind === "question" && !message.resolved;
  const blank = answerText.trim() === "";
  const header = parseInspectionHeader(message);
  const artifact = useArtifact(
    itemId,
    header && stationId ? stationId : null,
    header && stationId ? header.version : null,
  );
  const inspection =
    header && artifact.isSuccess
      ? matchInspection(message, artifact.data.inspections)
      : null;
  const refreshed = useRef(false);
  useEffect(() => {
    if (!header || !artifact.isSuccess || inspection || refreshed.current) {
      return;
    }
    refreshed.current = true;
    void artifact.refetch();
  }, [header, artifact, inspection]);
  const decision = parseDecision(message);
  const neverCut = message.kind === "question" && !message.resolved;

  return (
    <article
      className={cn(
        "flex flex-col gap-2",
        open && "rounded-lg border border-accent px-3 py-3",
      )}
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <AuthorLine message={message} inspection={inspection} />
        <time
          dateTime={message.createdAt}
          title={formatDate(message.createdAt)}
          className="text-muted-foreground"
        >
          {formatRelativeTime(message.createdAt)}
        </time>
        {message.kind === "question" ? (
          <span>{message.resolved ? "Resolved" : "Open question"}</span>
        ) : null}
        {message.kind === "answer" ? <span>Answer</span> : null}
      </div>
      {header && inspection ? (
        <InspectionBody
          header={header}
          inspection={inspection}
          informOnly={informOnly}
        />
      ) : decision ? (
        <DecisionBody message={message} stationName={stationName} />
      ) : (
        <ClippedText source={message.body} limit={8} neverCut={neverCut} />
      )}
      {open && !readOnly ? (
        <div>
          <Button type="button" variant="outline" onClick={onAnswer}>
            Answer
          </Button>
        </div>
      ) : null}
      {answering ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (blank || pending) return;
            onSendAnswer();
          }}
        >
          <Label htmlFor={answerId}>Answer</Label>
          <Textarea
            id={answerId}
            value={answerText}
            onChange={(event) => onAnswerText(event.target.value)}
          />
          {answerError ? (
            <div role="alert" className="flex flex-col items-start gap-2">
              <p className="text-sm text-destructive">{answerError}</p>
              <Button type="button" variant="outline" onClick={onRetryAnswer}>
                Retry
              </Button>
            </div>
          ) : null}
          <div className="flex gap-2">
            <Button type="submit" disabled={blank || pending}>
              Send answer
            </Button>
            <Button type="button" variant="outline" onClick={onCancelAnswer}>
              Cancel
            </Button>
          </div>
        </form>
      ) : null}
    </article>
  );
}
