import { cn } from "cn";
import {
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useRef,
} from "react";

export type ItemPhoneTab = "document" | "conversation" | "details";

export function phoneConversationTabLabel(count: number) {
  return count >= 1 ? `Conversation (${count})` : "Conversation";
}

export function ItemPhoneTabs({
  tab,
  openQuestions,
  onTabChange,
  onBeforeTabChange,
  document,
  conversation,
  details,
}: {
  tab: ItemPhoneTab;
  openQuestions: number;
  onTabChange: (tab: ItemPhoneTab) => void;
  onBeforeTabChange?: () => void;
  document: ReactNode;
  conversation: ReactNode;
  details: ReactNode;
}) {
  const documentRef = useRef<HTMLButtonElement>(null);
  const conversationRef = useRef<HTMLButtonElement>(null);
  const detailsRef = useRef<HTMLButtonElement>(null);
  const tabs: ItemPhoneTab[] = ["document", "conversation", "details"];

  function nodeFor(next: ItemPhoneTab) {
    if (next === "document") return documentRef.current;
    if (next === "conversation") return conversationRef.current;
    return detailsRef.current;
  }

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const index = tabs.indexOf(tab);
    let next = index;
    if (event.key === "ArrowRight") {
      next = (index + 1) % tabs.length;
    } else if (event.key === "ArrowLeft") {
      next = (index - 1 + tabs.length) % tabs.length;
    } else if (event.key === "Home") {
      next = 0;
    } else if (event.key === "End") {
      next = tabs.length - 1;
    } else return;
    event.preventDefault();
    const selected = tabs[next];
    if (!selected) return;
    onTabChange(selected);
    nodeFor(selected)?.focus();
  }

  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-3">
      <div
        role="tablist"
        aria-label="Item"
        className="sticky top-0 z-10 flex shrink-0 gap-4 bg-background"
        onKeyDown={onKeyDown}
        onPointerDownCapture={() => onBeforeTabChange?.()}
      >
        <PhoneTab
          buttonRef={documentRef}
          id="item-document-tab"
          panelId="item-document-panel"
          selected={tab === "document"}
          onSelect={() => onTabChange("document")}
        >
          Document
        </PhoneTab>
        <PhoneTab
          buttonRef={conversationRef}
          id="item-conversation-tab"
          panelId="item-conversation-panel"
          selected={tab === "conversation"}
          onSelect={() => onTabChange("conversation")}
        >
          {phoneConversationTabLabel(openQuestions)}
        </PhoneTab>
        <PhoneTab
          buttonRef={detailsRef}
          id="item-details-tab"
          panelId="item-details-panel"
          selected={tab === "details"}
          onSelect={() => onTabChange("details")}
        >
          Details
        </PhoneTab>
      </div>
      <div
        role="tabpanel"
        id="item-document-panel"
        aria-labelledby="item-document-tab"
        hidden={tab !== "document"}
      >
        {document}
      </div>
      <div
        role="tabpanel"
        id="item-conversation-panel"
        aria-labelledby="item-conversation-tab"
        hidden={tab !== "conversation"}
      >
        {conversation}
      </div>
      <div
        role="tabpanel"
        id="item-details-panel"
        aria-labelledby="item-details-tab"
        hidden={tab !== "details"}
      >
        {details}
      </div>
    </div>
  );
}

function PhoneTab({
  buttonRef,
  id,
  panelId,
  selected,
  onSelect,
  children,
}: {
  buttonRef: RefObject<HTMLButtonElement | null>;
  id: string;
  panelId: string;
  selected: boolean;
  onSelect: () => void;
  children: ReactNode;
}) {
  return (
    <button
      ref={buttonRef}
      type="button"
      role="tab"
      id={id}
      aria-controls={panelId}
      aria-selected={selected}
      tabIndex={selected ? 0 : -1}
      className={cn(
        "border-b-2 px-1 pb-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        selected
          ? "border-foreground text-foreground"
          : "border-transparent text-muted-foreground hover:text-foreground",
      )}
      onClick={onSelect}
    >
      {children}
    </button>
  );
}
