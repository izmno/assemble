import { useState } from "react";
import {
  ConversationMessage,
  QuestionCard,
} from "@/components/conversation-message";
import type { Message } from "@/lib/api/types";
import {
  approvalLineLabel,
  type ConversationPart,
  clearedLineLabel,
  foldedRowLabel,
  groupAutomaticNotes,
  type NoteGroup,
  openQuestionsIn,
} from "@/lib/conversation-fold";
import type { ConversationEntry } from "@/lib/conversation-messages";

type AnswerProps = {
  readOnly: boolean;
  answerDrafts: Record<string, string>;
  answerErrors: Record<string, string | null>;
  sending: boolean;
  sendingAnswerId: string | null;
  onAnswerDraft: (id: string, value: string) => void;
  onSendAnswer: (id: string) => void;
};

function EntryView({
  entry,
  itemId,
  stationId,
  stationName,
  informOnly,
  answers,
}: {
  entry: ConversationEntry;
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
  answers: AnswerProps;
}) {
  if (entry.type === "question") {
    return (
      <QuestionCard
        question={entry.question}
        answers={entry.answers}
        readOnly={answers.readOnly}
        draft={answers.answerDrafts[entry.question.id] ?? ""}
        error={answers.answerErrors[entry.question.id] ?? null}
        pending={
          answers.sending || answers.sendingAnswerId === entry.question.id
        }
        onDraftChange={(value) =>
          answers.onAnswerDraft(entry.question.id, value)
        }
        onSend={() => answers.onSendAnswer(entry.question.id)}
      />
    );
  }
  return (
    <ConversationMessage
      message={entry.message}
      itemId={itemId}
      stationId={stationId}
      stationName={stationName}
      informOnly={informOnly}
    />
  );
}

function ClearedNotes({
  messages,
  itemId,
  stationId,
  stationName,
  informOnly,
}: {
  messages: Message[];
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
}) {
  const [open, setOpen] = useState(false);
  const label = clearedLineLabel(messages);
  return (
    <div className="flex flex-col gap-2">
      <button
        type="button"
        aria-expanded={open}
        className="w-fit text-left text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={() => setOpen((current) => !current)}
      >
        {label}
      </button>
      {open
        ? messages.map((message) => (
            <ConversationMessage
              key={message.id}
              message={message}
              itemId={itemId}
              stationId={stationId}
              stationName={stationName}
              informOnly={informOnly}
            />
          ))
        : null}
    </div>
  );
}

function NoteGroups({
  groups,
  itemId,
  stationId,
  stationName,
  informOnly,
  answers,
}: {
  groups: NoteGroup[];
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
  answers: AnswerProps;
}) {
  return groups.map((group) => {
    if (group.type === "cleared") {
      return (
        <ClearedNotes
          key={group.messages.map((message) => message.id).join(":")}
          messages={group.messages}
          itemId={itemId}
          stationId={stationId}
          stationName={stationName}
          informOnly={informOnly}
        />
      );
    }
    if (group.type === "approval") {
      return (
        <p key={group.message.id} className="text-sm text-muted-foreground">
          {approvalLineLabel(group.message)}
        </p>
      );
    }
    const key =
      group.entry.type === "question"
        ? group.entry.question.id
        : group.entry.message.id;
    return (
      <EntryView
        key={key}
        entry={group.entry}
        itemId={itemId}
        stationId={stationId}
        stationName={stationName}
        informOnly={informOnly}
        answers={answers}
      />
    );
  });
}

export function ConversationEntries({
  entries,
  itemId,
  stationId,
  stationName,
  informOnly,
  answers,
}: {
  entries: ConversationEntry[];
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
  answers: AnswerProps;
}) {
  return (
    <NoteGroups
      groups={groupAutomaticNotes(entries)}
      itemId={itemId}
      stationId={stationId}
      stationName={stationName}
      informOnly={informOnly}
      answers={answers}
    />
  );
}

export function FoldedPart({
  part,
  open,
  onToggle,
  itemId,
  stationId,
  stationName,
  informOnly,
  answers,
}: {
  part: ConversationPart;
  open: boolean;
  onToggle: () => void;
  itemId: string;
  stationId: string | null;
  stationName: string;
  informOnly: boolean;
  answers: AnswerProps;
}) {
  const visibleQuestions = open ? [] : openQuestionsIn(part);
  return (
    <section className="flex flex-col gap-3">
      {open ? (
        <h3 className="text-sm font-medium">{part.label}</h3>
      ) : (
        <button
          type="button"
          aria-expanded={false}
          className="w-fit text-left text-sm font-medium underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={onToggle}
        >
          {`> ${foldedRowLabel(part)}`}
        </button>
      )}
      {open ? (
        <ConversationEntries
          entries={part.entries}
          itemId={itemId}
          stationId={stationId}
          stationName={stationName}
          informOnly={informOnly}
          answers={answers}
        />
      ) : (
        visibleQuestions.map((entry) => (
          <EntryView
            key={entry.question.id}
            entry={entry}
            itemId={itemId}
            stationId={stationId}
            stationName={stationName}
            informOnly={informOnly}
            answers={answers}
          />
        ))
      )}
    </section>
  );
}

export function EarlierStations({
  names,
  choices,
  selected,
  onStationChange,
}: {
  names: string[];
  choices: { value: string; label: string }[];
  selected: string;
  onStationChange: (station: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const label =
    names.length > 0
      ? `Earlier stations: ${names.join(", ")}`
      : "Earlier stations";
  return (
    <div className="flex shrink-0 flex-col gap-2 text-sm">
      <button
        type="button"
        aria-expanded={open}
        className="w-fit text-left font-medium underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={() => setOpen((current) => !current)}
      >
        {`${open ? "v" : ">"} ${label}`}
      </button>
      {open ? (
        <ul className="flex flex-col gap-1">
          {choices.map((choice) => (
            <li key={choice.value}>
              <button
                type="button"
                className="rounded-md px-2 py-1 text-left hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                aria-current={choice.value === selected ? "true" : undefined}
                onClick={() => {
                  onStationChange(choice.value);
                  setOpen(false);
                }}
              >
                {choice.label}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

export function ReadingStationNotice({
  shown,
  current,
  onBack,
}: {
  shown: string;
  current: string;
  onBack: () => void;
}) {
  return (
    <p className="shrink-0 text-sm text-muted-foreground">
      {`You are reading ${shown}. `}
      <button
        type="button"
        className="text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={onBack}
      >
        {`Back to ${current}.`}
      </button>
    </p>
  );
}
