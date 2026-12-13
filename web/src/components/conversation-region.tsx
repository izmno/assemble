import { ChevronUpIcon, XIcon } from "lucide-react";
import { Dialog as DialogPrimitive } from "radix-ui";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import type { ComposerKind } from "@/components/conversation-composer";
import { ConversationPane } from "@/components/conversation-pane";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { stationKey, useCreateMessage, useMessages } from "@/lib/api/messages";
import type { Item, Message } from "@/lib/api/types";
import { useConversationLayout } from "@/lib/use-conversation-layout";
import { useVerticalSwipe } from "@/lib/use-vertical-swipe";

const wideQuery = "(min-width: 1024px)";

function subscribeWide(onStoreChange: () => void) {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return () => {};
  }
  const media = window.matchMedia(wideQuery);
  media.addEventListener("change", onStoreChange);
  return () => media.removeEventListener("change", onStoreChange);
}

function wideSnapshot() {
  if (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function"
  ) {
    return false;
  }
  return window.matchMedia(wideQuery).matches;
}

function useWideScreen() {
  return useSyncExternalStore(subscribeWide, wideSnapshot, () => false);
}

function countOpen(messages: Message[] | undefined) {
  return messages?.filter(
    (message) => message.kind === "question" && !message.resolved,
  ).length;
}

function jumpLabel(count: number) {
  if (count === 1) return "Conversation - 1 open question";
  if (count > 1) return `Conversation - ${count} open questions`;
  return "Conversation";
}

function errorText(error: unknown) {
  if (error instanceof Error && error.message !== "") return error.message;
  return "Could not send the message. Check your connection and try again.";
}

function focusConversation() {
  const aside = document.getElementById("conversation");
  if (aside && typeof aside.scrollIntoView === "function") {
    aside.scrollIntoView();
  }
  const heading = document.getElementById("conversation-heading");
  if (heading instanceof HTMLElement) heading.focus();
}

export function ConversationRegion({
  item,
  sheetRequested,
  onOpenSheet,
  onCloseSheet,
  onBack,
}: {
  item: Item;
  sheetRequested: boolean;
  onOpenSheet: () => void;
  onCloseSheet: () => void;
  onBack: () => void;
}) {
  const layout = useConversationLayout();
  const wide = useWideScreen();
  const currentKey = stationKey(item);
  const [picked, setPicked] = useState(currentKey);
  const [tracked, setTracked] = useState(currentKey);
  if (tracked !== currentKey) {
    setTracked(currentKey);
    setPicked(currentKey);
  }
  const [draft, setDraft] = useState("");
  const [kind, setKind] = useState<ComposerKind>("comment");
  const [sendError, setSendError] = useState<string | null>(null);
  const [answeringId, setAnsweringId] = useState<string | null>(null);
  const [answerDraft, setAnswerDraft] = useState("");
  const [answerError, setAnswerError] = useState<string | null>(null);
  const [scrollNonce, setScrollNonce] = useState(0);
  const [jumpHost, setJumpHost] = useState<HTMLElement | null>(null);
  const barRef = useRef<HTMLButtonElement>(null);
  // True after this page pushed conversation=open, so closing can go back.
  const openedByPush = useRef(false);
  const closing = useRef(false);
  const sawOpen = useRef(false);

  const messages = useMessages(item.id, picked);
  const currentMessages = useMessages(item.id, currentKey);
  const create = useCreateMessage(item.id);

  if (!sheetRequested) closing.current = false;
  if (sawOpen.current && !sheetRequested) openedByPush.current = false;
  sawOpen.current = sheetRequested;

  useEffect(() => {
    setJumpHost(document.getElementById("conversation-jump"));
  }, []);

  function openSheet() {
    if (sheetRequested || openedByPush.current) return;
    openedByPush.current = true;
    onOpenSheet();
  }

  function closeSheet() {
    if (!sheetRequested || closing.current) return;
    closing.current = true;
    barRef.current?.focus();
    if (openedByPush.current) {
      openedByPush.current = false;
      onBack();
      return;
    }
    onCloseSheet();
  }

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

  function sendAnswer() {
    const body = answerDraft.trim();
    if (answeringId == null || body === "" || create.isPending) return;
    setAnswerError(null);
    create.mutate(
      { kind: "answer", body, replyTo: answeringId },
      {
        onSuccess: () => {
          setAnsweringId(null);
          setAnswerDraft("");
          setAnswerError(null);
          setScrollNonce((value) => value + 1);
        },
        onError: (error) => setAnswerError(errorText(error)),
      },
    );
  }

  const openQuestions = countOpen(currentMessages.data?.messages) ?? 0;
  const showJump = layout === "inline" && !wide;
  const barSwipe = useVerticalSwipe({ onSwipeUp: openSheet });
  const sheetSwipe = useVerticalSwipe({ onSwipeDown: closeSheet });
  const sheetOpen = layout === "sheet" && sheetRequested;

  const pane = (
    <ConversationPane
      item={item}
      station={picked}
      onStationChange={setPicked}
      draft={draft}
      kind={kind}
      onDraftChange={setDraft}
      onKindChange={setKind}
      onSend={send}
      sending={create.isPending}
      sendError={sendError}
      onRetrySend={send}
      answeringId={answeringId}
      answerDraft={answerDraft}
      onAnswerDraft={setAnswerDraft}
      onStartAnswer={(id) => {
        if (id !== answeringId) {
          setAnswerDraft("");
          setAnswerError(null);
        }
        setAnsweringId(id);
      }}
      onCancelAnswer={() => {
        setAnsweringId(null);
        setAnswerDraft("");
        setAnswerError(null);
      }}
      onSendAnswer={sendAnswer}
      answerError={answerError}
      onRetryAnswer={sendAnswer}
      scrollNonce={scrollNonce}
      fill={layout === "sheet"}
      messages={messages}
    />
  );

  return (
    <>
      {showJump && jumpHost
        ? createPortal(
            <button
              type="button"
              className="w-fit text-sm font-medium underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring lg:hidden"
              onClick={focusConversation}
            >
              {jumpLabel(openQuestions)}
            </button>,
            jumpHost,
          )
        : null}
      {layout === "inline" ? (
        <aside
          data-slot="conversation"
          id="conversation"
          aria-label="Conversation"
          className="flex min-h-0 min-w-0 flex-col"
        >
          {pane}
        </aside>
      ) : null}
      {layout === "sheet"
        ? createPortal(
            <button
              ref={barRef}
              type="button"
              aria-haspopup="dialog"
              className="fixed inset-x-0 bottom-0 z-40 flex touch-none items-center justify-center gap-2 border-t border-border bg-background px-4 py-3 text-sm font-medium"
              onClick={openSheet}
              onPointerDown={barSwipe.onPointerDown}
              onPointerMove={barSwipe.onPointerMove}
              onPointerUp={barSwipe.onPointerUp}
              onPointerCancel={barSwipe.onPointerCancel}
            >
              <span>Conversation</span>
              {openQuestions > 0 ? (
                <span>{`${openQuestions} open`}</span>
              ) : null}
              <ChevronUpIcon aria-hidden="true" />
            </button>,
            document.body,
          )
        : null}
      {layout === "sheet" ? (
        <Sheet
          open={sheetOpen}
          onOpenChange={(next) => {
            if (!next) closeSheet();
          }}
        >
          <SheetContent
            aria-label="Conversation"
            style={
              sheetSwipe.offset > 0
                ? { transform: `translateY(${sheetSwipe.offset}px)` }
                : undefined
            }
          >
            <div
              data-slot="sheet-handle"
              className="flex shrink-0 touch-none flex-col"
              onPointerDown={sheetSwipe.onPointerDown}
              onPointerMove={sheetSwipe.onPointerMove}
              onPointerUp={sheetSwipe.onPointerUp}
              onPointerCancel={sheetSwipe.onPointerCancel}
            >
              <div className="flex justify-center py-2" aria-hidden="true">
                <div className="h-1.5 w-10 rounded-full bg-muted-foreground/40" />
              </div>
              <div className="flex items-center justify-end px-2 pb-1">
                <SheetTitle className="sr-only">Conversation</SheetTitle>
                <DialogPrimitive.Close asChild>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    aria-label="Close conversation"
                  >
                    <XIcon aria-hidden="true" />
                  </Button>
                </DialogPrimitive.Close>
              </div>
            </div>
            <div className="flex min-h-0 flex-1 flex-col px-4 pb-4">{pane}</div>
          </SheetContent>
        </Sheet>
      ) : null}
    </>
  );
}
