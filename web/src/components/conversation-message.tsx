import { cn } from "cn";
import {
  type KeyboardEvent,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { ClippedText } from "@/components/clipped-text";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useArtifact } from "@/lib/api/artifacts";
import type { Message } from "@/lib/api/types";
import {
  answerFieldRows,
  decisionLabel,
  findingCounts,
  type Inspection,
  inspectingAccountHint,
  inspectingAgentName,
  matchActiveInspectionByTime,
  matchInspection,
  orderedFindings,
  parseDecision,
  parseInspectionHeader,
  questionIsOpen,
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

function InspectingAgentLabel({ name, by }: { name: string; by: string }) {
  const hint = inspectingAccountHint(by);
  const [open, setOpen] = useState(false);
  if (!hint) {
    return <span className="min-w-0 max-w-full break-words">{name}</span>;
  }
  return (
    <button
      type="button"
      className="relative min-w-0 max-w-full break-words rounded-sm text-left outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-2 focus-visible:outline-ring"
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
    >
      {name}
      {open ? (
        <span
          role="tooltip"
          className="pointer-events-none absolute right-0 bottom-full z-10 mb-1 max-w-full rounded-md bg-foreground px-2 py-1 text-xs break-words text-background"
        >
          {hint}
        </span>
      ) : null}
    </button>
  );
}

export function AuthorLine({
  message,
  inspection,
  activeInspections = null,
  asks = false,
}: {
  message: Message;
  inspection: Inspection | null;
  activeInspections?: Inspection[] | null;
  asks?: boolean;
}) {
  if (message.role === "builder") {
    return (
      <>
        <AuthorMark shape="square" label="B" />
        <BuilderLabel name={message.author} />
        {asks ? <span> asks</span> : null}
      </>
    );
  }
  if (message.role === "inspector") {
    const header = parseInspectionHeader(message);
    const matched =
      header?.kind === "agent"
        ? matchActiveInspectionByTime(message, activeInspections ?? undefined)
        : null;
    const agentName =
      header?.kind === "agent" && matched?.kind === "agent"
        ? inspectingAgentName(matched)
        : null;
    const extra =
      header?.kind === "agent"
        ? (agentName ?? "agent")
        : header?.kind === "human"
          ? message.author || inspection?.by || ""
          : message.author;
    return (
      <>
        <AuthorMark shape="square" label="I" />
        <span className="font-medium">Inspector</span>
        {asks ? <span> asks</span> : null}
        {agentName ? (
          <InspectingAgentLabel name={agentName} by={matched?.by ?? ""} />
        ) : extra ? (
          <span className="min-w-0 max-w-full break-words">{extra}</span>
        ) : null}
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
      {asks ? <span>{blank ? "asks" : " asks"}</span> : null}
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

function MessageTime({ createdAt }: { createdAt: string }) {
  return (
    <time
      dateTime={createdAt}
      title={formatDate(createdAt)}
      className="text-muted-foreground"
    >
      {formatRelativeTime(createdAt)}
    </time>
  );
}

function AnswerBody({ message }: { message: Message }) {
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <AuthorLine message={message} inspection={null} />
        <MessageTime createdAt={message.createdAt} />
      </div>
      <ClippedText source={message.body} limit={8} />
    </div>
  );
}

function GrowingAnswerField({
  id,
  value,
  describedBy,
  onChange,
  onKeyDown,
}: {
  id: string;
  value: string;
  describedBy: string;
  onChange: (value: string) => void;
  onKeyDown: (event: KeyboardEvent<HTMLTextAreaElement>) => void;
}) {
  const field = useRef<HTMLTextAreaElement>(null);
  const rows = answerFieldRows(value);

  useLayoutEffect(() => {
    const node = field.current;
    if (!node) return;
    node.style.height = "auto";
    const next = node.scrollHeight;
    if (next > 0) node.style.height = `${next}px`;
  });

  return (
    <Textarea
      ref={field}
      id={id}
      rows={rows}
      value={value}
      placeholder="Write an answer..."
      aria-describedby={describedBy}
      className="min-h-0 resize-none overflow-hidden field-sizing-content"
      onChange={(event) => onChange(event.target.value)}
      onKeyDown={onKeyDown}
    />
  );
}

export function QuestionCard({
  question,
  answers,
  readOnly,
  draft,
  error,
  pending,
  onDraftChange,
  onSend,
}: {
  question: Message;
  answers: Message[];
  readOnly: boolean;
  draft: string;
  error: string | null;
  pending: boolean;
  onDraftChange: (value: string) => void;
  onSend: () => void;
}) {
  const answerId = useId();
  const questionTextId = useId();
  const open = questionIsOpen(question, answers);
  const blank = draft.trim() === "";
  const showField = open && !readOnly;

  function send() {
    if (blank || pending) return;
    onSend();
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key !== "Enter" || (!event.ctrlKey && !event.metaKey)) return;
    event.preventDefault();
    send();
  }

  return (
    <article
      className={cn(
        "flex flex-col gap-2 rounded-lg border px-3 py-3",
        open ? "border-accent bg-accent/50" : "border-border",
      )}
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <AuthorLine message={question} inspection={null} asks={open} />
        <MessageTime createdAt={question.createdAt} />
        {open ? null : <span>Answered</span>}
      </div>
      <div id={questionTextId}>
        <ClippedText source={question.body} limit={8} neverCut={open} />
      </div>
      {answers.map((answer) => (
        <AnswerBody key={answer.id} message={answer} />
      ))}
      {showField ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            send();
          }}
        >
          <Label htmlFor={answerId} className="sr-only">
            Answer
          </Label>
          <GrowingAnswerField
            id={answerId}
            value={draft}
            describedBy={questionTextId}
            onChange={onDraftChange}
            onKeyDown={onKeyDown}
          />
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <div>
            <Button type="submit" disabled={blank || pending}>
              Answer
            </Button>
          </div>
        </form>
      ) : null}
    </article>
  );
}

export function ConversationMessage({
  message,
  itemId,
  stationId,
  stationName,
  informOnly,
}: {
  message: Message;
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
}) {
  const header = parseInspectionHeader(message);
  const artifact = useArtifact(
    itemId,
    header && stationId ? stationId : null,
    header && stationId ? header.version : null,
  );
  const activeInspections =
    header && artifact.isSuccess ? artifact.data.inspections : null;
  const inspection = activeInspections
    ? matchInspection(message, activeInspections)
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

  return (
    <article className="flex min-w-0 flex-col gap-2">
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <AuthorLine
          message={message}
          inspection={inspection}
          activeInspections={activeInspections}
        />
        <MessageTime createdAt={message.createdAt} />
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
        <ClippedText source={message.body} limit={8} />
      )}
    </article>
  );
}
