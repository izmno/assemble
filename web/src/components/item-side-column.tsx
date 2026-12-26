import { cn } from "cn";
import { type KeyboardEvent, type ReactNode, useRef } from "react";

export type ItemSideTab = "conversation" | "details";

function conversationTabLabel(count: number) {
  if (count === 1) return "Conversation (1 question)";
  if (count > 1) return `Conversation (${count} questions)`;
  return "Conversation";
}

export function ItemSideColumn({
  wide,
  tab,
  openQuestions,
  onTabChange,
  conversation,
  details,
  footer,
}: {
  wide: boolean;
  tab: ItemSideTab;
  openQuestions: number;
  onTabChange: (tab: ItemSideTab) => void;
  conversation: ReactNode;
  details: ReactNode;
  footer?: ReactNode;
}) {
  const conversationRef = useRef<HTMLButtonElement>(null);
  const detailsRef = useRef<HTMLButtonElement>(null);
  const tabs: ItemSideTab[] = ["conversation", "details"];

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const index = tab === "details" ? 1 : 0;
    let next = index;
    if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
      next = index === 0 ? 1 : 0;
    } else if (event.key === "Home") {
      next = 0;
    } else if (event.key === "End") {
      next = tabs.length - 1;
    } else return;
    event.preventDefault();
    const selected = tabs[next];
    if (!selected) return;
    onTabChange(selected);
    const node =
      selected === "conversation"
        ? conversationRef.current
        : detailsRef.current;
    node?.focus();
  }

  return (
    <div
      className={
        wide
          ? "flex h-full min-h-0 min-w-0 flex-col gap-3"
          : "flex min-h-0 min-w-0 flex-col gap-3"
      }
    >
      <div
        role="tablist"
        aria-label="Item"
        hidden={!wide}
        className="flex shrink-0 gap-4"
        onKeyDown={onKeyDown}
      >
        <button
          ref={conversationRef}
          type="button"
          role="tab"
          id="item-conversation-tab"
          aria-controls="item-conversation-panel"
          aria-selected={tab === "conversation"}
          tabIndex={tab === "conversation" ? 0 : -1}
          className={tabClass(tab === "conversation")}
          onClick={() => onTabChange("conversation")}
        >
          {conversationTabLabel(openQuestions)}
        </button>
        <button
          ref={detailsRef}
          type="button"
          role="tab"
          id="item-details-tab"
          aria-controls="item-details-panel"
          aria-selected={tab === "details"}
          tabIndex={tab === "details" ? 0 : -1}
          className={tabClass(tab === "details")}
          onClick={() => onTabChange("details")}
        >
          Details
        </button>
      </div>
      <section
        data-slot="side-pane"
        aria-label="Side column"
        tabIndex={wide ? 0 : undefined}
        className={
          wide
            ? footer
              ? "flex min-h-[400px] min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-border bg-card text-card-foreground"
              : "min-h-[400px] min-w-0 flex-1 overflow-y-auto rounded-xl border border-border bg-card p-4 text-card-foreground"
            : "flex min-w-0 flex-col gap-3"
        }
      >
        <div
          className={
            wide && footer
              ? "min-h-0 flex-1 overflow-y-auto p-4"
              : wide
                ? undefined
                : "flex flex-col gap-3"
          }
        >
          <div
            role="tabpanel"
            id="item-conversation-panel"
            aria-labelledby="item-conversation-tab"
            hidden={wide && tab !== "conversation"}
          >
            {conversation}
          </div>
          {wide ? (
            <div
              role="tabpanel"
              id="item-details-panel"
              aria-labelledby="item-details-tab"
              hidden={tab !== "details"}
            >
              {details}
            </div>
          ) : null}
        </div>
        {wide && footer ? (
          <div className="shrink-0 border-t border-border p-4">{footer}</div>
        ) : null}
      </section>
    </div>
  );
}

function tabClass(selected: boolean) {
  return cn(
    "border-b-2 px-1 pb-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
    selected
      ? "border-foreground text-foreground"
      : "border-transparent text-muted-foreground hover:text-foreground",
  );
}
