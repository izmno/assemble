import { useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  type ComposerKind,
  ConversationComposer,
} from "@/components/conversation-composer";
import { ConversationPane } from "@/components/conversation-pane";
import { stationKey, useCreateMessage, useMessages } from "@/lib/api/messages";
import type { Item } from "@/lib/api/types";

function errorText(error: unknown) {
  if (error instanceof Error && error.message !== "") return error.message;
  return "Could not send the message. Check your connection and try again.";
}

export function ConversationRegion({
  item,
  station,
  shownVersion,
  onStationChange,
  composerHost,
}: {
  item: Item;
  station: string;
  shownVersion: number | null;
  onStationChange: (station: string) => void;
  composerHost?: HTMLElement | null;
}) {
  const currentKey = stationKey(item);
  const [draft, setDraft] = useState("");
  const [kind, setKind] = useState<ComposerKind>("comment");
  const [sendError, setSendError] = useState<string | null>(null);
  const [answerDrafts, setAnswerDrafts] = useState<Record<string, string>>({});
  const [answerErrors, setAnswerErrors] = useState<
    Record<string, string | null>
  >({});
  const [sendingAnswerId, setSendingAnswerId] = useState<string | null>(null);
  const sendingAnswer = useRef(false);
  const [scrollNonce, setScrollNonce] = useState(0);

  const messages = useMessages(item.id, station);
  const create = useCreateMessage(item.id);
  const hideComposer = composerHost !== undefined;
  const readOnly = station !== currentKey;

  function send() {
    const body = draft.trim();
    if (body === "" || create.isPending) return;
    setSendError(null);
    create.mutate(
      { kind, body },
      {
        onSuccess: () => {
          setDraft("");
          setKind("comment");
          setScrollNonce((value) => value + 1);
        },
        onError: (error) => setSendError(errorText(error)),
      },
    );
  }

  function sendAnswer(questionId: string) {
    const body = (answerDrafts[questionId] ?? "").trim();
    if (body === "" || create.isPending || sendingAnswer.current) return;
    sendingAnswer.current = true;
    setSendingAnswerId(questionId);
    setAnswerErrors((current) => ({ ...current, [questionId]: null }));
    create.mutate(
      { kind: "answer", body, replyTo: questionId },
      {
        onSuccess: () => {
          sendingAnswer.current = false;
          setSendingAnswerId(null);
          setAnswerDrafts((current) => {
            const next = { ...current };
            delete next[questionId];
            return next;
          });
          setAnswerErrors((current) => ({ ...current, [questionId]: null }));
          setScrollNonce((value) => value + 1);
        },
        onError: (error) => {
          sendingAnswer.current = false;
          setSendingAnswerId(null);
          setAnswerErrors((current) => ({
            ...current,
            [questionId]: errorText(error),
          }));
        },
      },
    );
  }

  const pane = (
    <ConversationPane
      item={item}
      station={station}
      shownVersion={shownVersion}
      onStationChange={onStationChange}
      draft={draft}
      kind={kind}
      onDraftChange={setDraft}
      onKindChange={setKind}
      onSend={send}
      sending={create.isPending}
      sendError={sendError}
      answerDrafts={answerDrafts}
      answerErrors={answerErrors}
      sendingAnswerId={sendingAnswerId}
      onAnswerDraft={(id, value) => {
        setAnswerDrafts((current) => ({ ...current, [id]: value }));
      }}
      onSendAnswer={sendAnswer}
      scrollNonce={scrollNonce}
      fill={false}
      hideComposer={hideComposer}
      messages={messages}
    />
  );

  const composer =
    hideComposer && !readOnly ? (
      <ConversationComposer
        kind={kind}
        text={draft}
        pending={create.isPending}
        error={sendError}
        onKindChange={setKind}
        onTextChange={setDraft}
        onSend={send}
        onRetry={send}
      />
    ) : null;

  return (
    <>
      <aside
        data-slot="conversation"
        id="conversation"
        aria-label="Conversation"
        className="flex min-h-0 min-w-0 flex-col"
      >
        {pane}
      </aside>
      {composer && composerHost ? createPortal(composer, composerHost) : null}
    </>
  );
}
