import type { UseQueryResult } from "@tanstack/react-query";
import { cn } from "cn";
import { useEffect, useRef, useState } from "react";
import {
  type ComposerKind,
  ConversationComposer,
} from "@/components/conversation-composer";
import {
  ConversationEntries,
  EarlierStations,
  FoldedPart,
  ReadingStationNotice,
} from "@/components/conversation-fold";
import { Button } from "@/components/ui/button";
import { useArtifacts } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import { useStationConfig } from "@/lib/api/stations";
import type { Item, MessageList, Station } from "@/lib/api/types";
import {
  groupConversation,
  newestVersion,
  type PartKey,
  versionsForStation,
} from "@/lib/conversation-fold";
import { conversationEntries } from "@/lib/conversation-messages";
import { useItemStations } from "@/lib/item-line";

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

function partId(key: PartKey): string {
  return key === "before" ? "before" : String(key);
}

export function ConversationPane({
  item,
  station,
  shownVersion,
  onStationChange,
  draft,
  kind,
  onDraftChange,
  onKindChange,
  onSend,
  sending,
  sendError,
  answerDrafts,
  answerErrors,
  sendingAnswerId,
  onAnswerDraft,
  onSendAnswer,
  scrollNonce,
  fill,
  hideComposer = false,
  messages,
}: {
  item: Item;
  station: string;
  shownVersion: number | null;
  onStationChange: (station: string) => void;
  draft: string;
  kind: ComposerKind;
  onDraftChange: (value: string) => void;
  onKindChange: (kind: ComposerKind) => void;
  onSend: () => void;
  sending: boolean;
  sendError: string | null;
  answerDrafts: Record<string, string>;
  answerErrors: Record<string, string | null>;
  sendingAnswerId: string | null;
  onAnswerDraft: (id: string, value: string) => void;
  onSendAnswer: (id: string) => void;
  scrollNonce: number;
  fill: boolean;
  hideComposer?: boolean;
  messages: UseQueryResult<MessageList, Error>;
}) {
  const endRef = useRef<HTMLDivElement>(null);
  const stations = useItemStations(item);
  const artifacts = useArtifacts(item.id);
  const currentKey = item.stationId ?? "inbox";
  const readOnly = station !== currentKey;
  const viewed = stationName(stations.allStations, station);
  const viewedStationId = station === "inbox" ? null : station;
  const config = useStationConfig(viewedStationId);
  const informOnly =
    config.isSuccess &&
    config.data.inspector.enabled === true &&
    config.data.inspector.blocksApproval === false;
  const title = viewed ? `Conversation - ${viewed}` : "Conversation";
  const currentName =
    stationName(stations.allStations, currentKey) ?? "the current station";
  const choices = choicesFor(
    item,
    stations.stationsReady ? stations.lineStations : undefined,
    station,
  );
  const later = isLaterStation(
    stations.stationsReady ? stations.lineStations : undefined,
    currentKey,
    station,
  );
  const readOnlyNote = later
    ? `This is a later station. Switch to ${currentName} to write.`
    : `This is an earlier station. Switch to ${currentName} to write.`;
  const rows = messages.data?.messages ?? [];
  const count = openCount(messages.data?.messages);
  const unauthorized =
    messages.isError &&
    messages.error instanceof ApiError &&
    messages.error.status === 401;
  const versionsReady = artifacts.isSuccess;
  const versions = versionsReady
    ? versionsForStation(artifacts.data.artifacts, viewedStationId)
    : [];
  const fold = versions.length > 0;
  const newest = newestVersion(versions);
  const parts = fold ? groupConversation(rows, versions) : [];
  const [manualOpen, setManualOpen] = useState<Set<string>>(new Set());
  const [foldStation, setFoldStation] = useState(station);
  const [foldItem, setFoldItem] = useState(item.id);
  const [seenVersion, setSeenVersion] = useState(shownVersion);
  if (foldStation !== station || foldItem !== item.id) {
    setFoldStation(station);
    setFoldItem(item.id);
    setManualOpen(new Set());
    setSeenVersion(shownVersion);
  } else if (seenVersion !== shownVersion) {
    setSeenVersion(shownVersion);
    if (shownVersion != null) {
      setManualOpen((current) => {
        const next = new Set(current);
        next.add(String(shownVersion));
        return next;
      });
    }
  }

  const scrolledNonce = useRef(scrollNonce);
  useEffect(() => {
    if (scrollNonce === scrolledNonce.current) return;
    scrolledNonce.current = scrollNonce;
    if (scrollNonce === 0 || rows.length === 0) return;
    const end = endRef.current;
    if (!end || end.closest("[hidden]")) return;
    end.scrollIntoView?.();
  }, [scrollNonce, rows.length]);

  if (unauthorized) return null;

  const earlierNames =
    choices
      ?.filter((choice) => choice.value !== currentKey)
      .map((choice) =>
        choice.label.endsWith(" (current)")
          ? choice.label.slice(0, -" (current)".length)
          : choice.label,
      ) ?? [];

  const answers = {
    readOnly,
    answerDrafts,
    answerErrors,
    sending,
    sendingAnswerId,
    onAnswerDraft,
    onSendAnswer,
  };

  function partOpen(key: PartKey): boolean {
    if (newest != null && key === newest) return true;
    if (shownVersion != null && key === shownVersion) return true;
    return manualOpen.has(partId(key));
  }

  return (
    <div
      className={cn("flex min-h-0 flex-col gap-4", fill && "min-h-0 flex-1")}
    >
      {readOnly && viewed ? (
        <ReadingStationNotice
          shown={viewed}
          current={currentName}
          onBack={() => onStationChange(currentKey)}
        />
      ) : null}
      <div className="flex shrink-0 items-baseline justify-between gap-3">
        <h2
          id="conversation-heading"
          tabIndex={-1}
          className="min-w-0 text-lg font-medium tracking-tight break-words [overflow-wrap:anywhere] outline-none"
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
        <EarlierStations
          names={earlierNames}
          choices={choices}
          selected={station}
          onStationChange={onStationChange}
        />
      ) : null}
      <div
        className={cn(
          "flex min-h-0 flex-col gap-4",
          fill && "flex-1 overflow-y-auto",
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
        ) : fold ? (
          parts.map((part) => (
            <FoldedPart
              key={partId(part.key)}
              part={part}
              open={partOpen(part.key)}
              onToggle={() => {
                setManualOpen((current) => {
                  const next = new Set(current);
                  next.add(partId(part.key));
                  return next;
                });
              }}
              itemId={item.id}
              stationId={viewedStationId}
              stationName={viewed ?? "this station"}
              informOnly={informOnly}
              answers={answers}
            />
          ))
        ) : (
          <ConversationEntries
            entries={conversationEntries(rows)}
            itemId={item.id}
            stationId={viewedStationId}
            stationName={viewed ?? "this station"}
            informOnly={informOnly}
            answers={answers}
          />
        )}
        <div ref={endRef} />
      </div>
      {readOnly ? (
        <p className="shrink-0 text-sm text-muted-foreground">{readOnlyNote}</p>
      ) : hideComposer ? null : (
        <ConversationComposer
          kind={kind}
          text={draft}
          pending={sending}
          error={sendError}
          onKindChange={onKindChange}
          onTextChange={onDraftChange}
          onSend={onSend}
        />
      )}
    </div>
  );
}
