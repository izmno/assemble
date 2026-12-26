import type { UseQueryResult } from "@tanstack/react-query";
import { cn } from "cn";
import { useEffect, useId, useRef } from "react";
import {
  type ComposerKind,
  ConversationComposer,
} from "@/components/conversation-composer";
import { ConversationMessage } from "@/components/conversation-message";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { useStationConfig, useStations } from "@/lib/api/stations";
import type { Item, MessageList, Station } from "@/lib/api/types";

function openCount(messages: MessageList["messages"] | undefined): number {
  return (messages ?? []).filter(
    (message) => message.kind === "question" && !message.resolved,
  ).length;
}

function openLabel(count: number): string {
  return count === 1 ? "1 open question" : `${count} open questions`;
}

function stationName(
  stations: Station[] | undefined,
  id: string,
): string | null {
  if (id === "inbox") return "Inbox";
  return stations?.find((station) => station.id === id)?.name ?? null;
}

function isLaterStation(
  stations: Station[] | undefined,
  current: string,
  selected: string,
): boolean {
  if (!stations || selected === "inbox" || current === "inbox") return false;
  const currentPosition = stations.find(
    (station) => station.id === current,
  )?.position;
  const selectedPosition = stations.find(
    (station) => station.id === selected,
  )?.position;
  if (currentPosition === undefined || selectedPosition === undefined) {
    return false;
  }
  return selectedPosition > currentPosition;
}

function choicesFor(
  item: Item,
  stations: Station[] | undefined,
  selected: string,
): { value: string; label: string }[] | null {
  const current = item.stationId ?? "inbox";
  if (current === "inbox") return [{ value: "inbox", label: "Inbox" }];
  if (!stations) return null;
  const currentStation = stations.find((station) => station.id === current);
  if (!currentStation) return null;
  const options = [{ value: "inbox", label: "Inbox" }];
  const line = [...stations].sort((a, b) => a.position - b.position);
  for (const station of line) {
    if (station.position > currentStation.position && station.id !== selected) {
      continue;
    }
    options.push({
      value: station.id,
      label:
        station.id === current ? `${station.name} (current)` : station.name,
    });
  }
  return options;
}

export function ConversationPane({
  item,
  station,
  onStationChange,
  draft,
  kind,
  onDraftChange,
  onKindChange,
  onSend,
  sending,
  sendError,
  onRetrySend,
  answeringId,
  answerDraft,
  onAnswerDraft,
  onStartAnswer,
  onCancelAnswer,
  onSendAnswer,
  answerError,
  onRetryAnswer,
  scrollNonce,
  fill,
  messages,
}: {
  item: Item;
  station: string;
  onStationChange: (station: string) => void;
  draft: string;
  kind: ComposerKind;
  onDraftChange: (value: string) => void;
  onKindChange: (kind: ComposerKind) => void;
  onSend: () => void;
  sending: boolean;
  sendError: string | null;
  onRetrySend: () => void;
  answeringId: string | null;
  answerDraft: string;
  onAnswerDraft: (value: string) => void;
  onStartAnswer: (id: string) => void;
  onCancelAnswer: () => void;
  onSendAnswer: () => void;
  answerError: string | null;
  onRetryAnswer: () => void;
  scrollNonce: number;
  fill: boolean;
  messages: UseQueryResult<MessageList, Error>;
}) {
  const stationField = useId();
  const endRef = useRef<HTMLDivElement>(null);
  const stations = useStations();
  const currentKey = item.stationId ?? "inbox";
  const readOnly = station !== currentKey;
  const viewed = stationName(stations.data?.stations, station);
  const viewedStationId = station === "inbox" ? null : station;
  const config = useStationConfig(viewedStationId);
  const informOnly =
    config.isSuccess &&
    config.data.inspector.enabled === true &&
    config.data.inspector.blocksApproval === false;
  const title = viewed ? `Conversation - ${viewed}` : "Conversation";
  const currentName =
    stationName(stations.data?.stations, currentKey) ?? "the current station";
  const choices = choicesFor(item, stations.data?.stations, station);
  const later = isLaterStation(stations.data?.stations, currentKey, station);
  const readOnlyNote = later
    ? `This is a later station. Switch to ${currentName} to write.`
    : `This is an earlier station. Switch to ${currentName} to write.`;
  const rows = messages.data?.messages ?? [];
  const count = openCount(messages.data?.messages);
  const unauthorized =
    messages.isError &&
    messages.error instanceof ApiError &&
    messages.error.status === 401;

  useEffect(() => {
    if (scrollNonce === 0 || rows.length === 0) return;
    endRef.current?.scrollIntoView?.();
  }, [scrollNonce, rows.length]);

  if (unauthorized) return null;

  return (
    <div
      className={cn("flex min-h-0 flex-col gap-4", fill && "min-h-0 flex-1")}
    >
      <div className="flex shrink-0 items-baseline justify-between gap-3">
        <h2
          id="conversation-heading"
          tabIndex={-1}
          className="text-lg font-medium tracking-tight outline-none"
        >
          {title}
        </h2>
        {count > 0 ? (
          <p className="shrink-0 text-sm text-muted-foreground">
            {openLabel(count)}
          </p>
        ) : null}
      </div>
      {choices && choices.length > 1 ? (
        <div className="flex shrink-0 items-center gap-2 text-sm">
          <label htmlFor={stationField}>Station</label>
          <select
            id={stationField}
            className="h-8 rounded-lg border border-input bg-transparent px-2 text-sm"
            value={station}
            onChange={(event) => onStationChange(event.target.value)}
          >
            {choices.map((choice) => (
              <option key={choice.value} value={choice.value}>
                {choice.label}
              </option>
            ))}
          </select>
        </div>
      ) : null}
      <div
        className={cn(
          "flex min-h-0 flex-col gap-4 overflow-y-auto",
          fill ? "flex-1" : "max-h-[70dvh]",
        )}
      >
        {messages.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            Loading conversation…
          </p>
        ) : messages.isError ? (
          <div className="flex flex-col items-start gap-3">
            <p role="alert" className="text-sm text-destructive">
              Could not load the conversation.
            </p>
            <Button
              type="button"
              variant="outline"
              onClick={() => void messages.refetch()}
            >
              Retry
            </Button>
          </div>
        ) : rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {readOnly
              ? "No messages yet."
              : "No messages yet. Start the conversation below."}
          </p>
        ) : (
          rows.map((message) => (
            <ConversationMessage
              key={message.id}
              message={message}
              itemId={item.id}
              stationId={viewedStationId}
              stationName={viewed ?? "this station"}
              informOnly={informOnly}
              readOnly={readOnly}
              answering={answeringId === message.id && !readOnly}
              answerText={answerDraft}
              answerError={answeringId === message.id ? answerError : null}
              pending={sending}
              onAnswer={() => onStartAnswer(message.id)}
              onAnswerText={onAnswerDraft}
              onCancelAnswer={onCancelAnswer}
              onSendAnswer={onSendAnswer}
              onRetryAnswer={onRetryAnswer}
            />
          ))
        )}
        <div ref={endRef} />
      </div>
      {readOnly ? (
        <p className="shrink-0 text-sm text-muted-foreground">{readOnlyNote}</p>
      ) : (
        <ConversationComposer
          kind={kind}
          text={draft}
          pending={sending}
          error={sendError}
          onKindChange={onKindChange}
          onTextChange={onDraftChange}
          onSend={onSend}
          onRetry={onRetrySend}
        />
      )}
    </div>
  );
}
