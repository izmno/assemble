import { createFileRoute, Link, useRouter } from "@tanstack/react-router";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArtifactPane } from "@/components/artifact-pane";
import { ConversationRegion } from "@/components/conversation-region";
import { DecisionBox } from "@/components/decision-box";
import { ItemDetails } from "@/components/item-details";
import { ItemFlags } from "@/components/item-flags";
import { ItemHeader } from "@/components/item-header";
import { type ItemPhoneTab, ItemPhoneTabs } from "@/components/item-phone-tabs";
import {
  ItemSideColumn,
  type ItemSideTab,
} from "@/components/item-side-column";
import { LineageStrip } from "@/components/lineage-strip";
import { PhoneBottomBar } from "@/components/phone-bottom-bar";
import { ReviewEndPage } from "@/components/review-end";
import { useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import { useResolvedItem } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import { stationKey, useMessages } from "@/lib/api/messages";
import type { Item, Message } from "@/lib/api/types";
import { phoneScrollFor } from "@/lib/phone-tab-scroll";
import { parseReviewSearch } from "@/lib/review-session";
import { usePaneFillHeight } from "@/lib/use-pane-fill-height";
import { useWideScreen } from "@/lib/use-wide-screen";

type ItemSearch = {
  conversation?: "open";
  tab?: "details" | "conversation";
  review?: number | "end";
};

export const Route = createFileRoute("/_authenticated/items/$itemId")({
  staticData: { title: "Item" },
  validateSearch: (search: Record<string, unknown>): ItemSearch => {
    const next: ItemSearch = {};
    if (search.conversation === "open") next.conversation = "open";
    if (search.tab === "details" || search.tab === "conversation") {
      next.tab = search.tab;
    }
    const review = parseReviewSearch(search.review);
    if (review != null) next.review = review;
    return next;
  },
  component: ItemPage,
});

function countOpen(messages: Message[] | undefined) {
  return (
    messages?.filter(
      (message) => message.kind === "question" && !message.resolved,
    ).length ?? 0
  );
}

function phoneTabFromSearch(search: ItemSearch): ItemPhoneTab {
  if (search.tab === "details") return "details";
  if (search.tab === "conversation" || search.conversation === "open") {
    return "conversation";
  }
  return "document";
}

function phoneTabFromLocation(
  itemId: string,
  location: { pathname: string; search: Record<string, unknown> },
): ItemPhoneTab | null {
  if (location.pathname !== `/items/${itemId}`) return null;
  return phoneTabFromSearch({
    tab:
      location.search.tab === "details" ||
      location.search.tab === "conversation"
        ? location.search.tab
        : undefined,
    conversation: location.search.conversation === "open" ? "open" : undefined,
  });
}

function capturePhoneScroll(
  tab: ItemPhoneTab,
  tabScroll: Record<ItemPhoneTab, number>,
) {
  const y = window.scrollY;
  tabScroll[tab] = y;
  return y;
}

function domPhoneTab(): ItemPhoneTab | null {
  const selected = document.querySelector('[role="tab"][aria-selected="true"]');
  const label = selected?.textContent?.trim() ?? "";
  if (label.startsWith("Conversation")) return "conversation";
  if (label === "Details") return "details";
  if (label === "Document") return "document";
  return null;
}

function ItemPage() {
  const { itemId } = Route.useParams();
  const search = Route.useSearch();
  const item = useResolvedItem(itemId);

  if (search.review === "end") {
    return <ReviewEndPage />;
  }

  if (item.isPending && !item.data) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading item…
      </p>
    );
  }

  if (item.isError && !item.data) {
    if (item.error instanceof ApiError && item.error.status === 401) {
      return null;
    }
    if (item.error instanceof ApiError && item.error.status === 404) {
      return (
        <div className="flex flex-col gap-3">
          <h1 className="text-2xl font-medium tracking-tight">
            Item not found
          </h1>
          <Link
            to="/board"
            aria-label="Back to Board"
            className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            {"< Board"}
          </Link>
        </div>
      );
    }
    return (
      <div className="flex flex-col gap-3">
        <p role="alert" className="text-sm text-destructive">
          Could not load the item.
        </p>
        <Button
          type="button"
          variant="outline"
          onClick={() => void item.refetch()}
        >
          Retry
        </Button>
      </div>
    );
  }

  if (!item.data) return null;

  return <ItemView item={item.data} />;
}

function ItemView({ item }: { item: Item }) {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const router = useRouter();
  const wide = useWideScreen();
  const reviewView = useReviewView();
  const wideReview = Boolean(wide && reviewView?.inReviewView);
  const currentKey = item.stationId ?? "inbox";
  const [selected, setSelected] = useState(currentKey);
  const [tracked, setTracked] = useState(currentKey);
  const [trackedItem, setTrackedItem] = useState(item.id);
  const [version, setVersion] = useState<number | null>(null);
  const [editing, setEditing] = useState(false);
  const [editingId, setEditingId] = useState(item.id);
  const formRef = useRef<HTMLDivElement>(null);
  const panesRef = useRef<HTMLDivElement>(null);
  const composerHostRef = useRef<HTMLDivElement>(null);
  const [composerHost, setComposerHost] = useState<HTMLElement | null>(null);
  const [conversationHost, setConversationHost] = useState<HTMLElement | null>(
    null,
  );
  const [conversationHolder] = useState(() => document.createElement("div"));
  const [barHeight, setBarHeight] = useState(0);
  const tabScroll = phoneScrollFor(item.id);
  const currentMessages = useMessages(item.id, stationKey(item));
  const paneHeight = usePaneFillHeight(wide, panesRef);
  let stationKeySelected = selected;
  let shownVersion = version;
  if (tracked !== currentKey || trackedItem !== item.id) {
    setTracked(currentKey);
    setTrackedItem(item.id);
    setSelected(currentKey);
    setVersion(null);
    stationKeySelected = currentKey;
    shownVersion = null;
  }
  if (editingId !== item.id) {
    setEditingId(item.id);
    setEditing(false);
  }
  const stationId = stationKeySelected === "inbox" ? null : stationKeySelected;
  const sideTab: ItemSideTab =
    search.tab === "details" ? "details" : "conversation";
  const phoneTab = phoneTabFromSearch(search);

  const committedTab = useRef(phoneTab);
  const lastScroll = useRef(0);
  const restoredTab = useRef<ItemPhoneTab | null>(null);
  const frozenScroll = useRef(false);
  const capturedLeavingTab = useRef(false);
  const restoreGen = useRef(0);
  const restoreFrame = useRef(0);

  useLayoutEffect(() => {
    if (wide) {
      restoredTab.current = null;
      committedTab.current = phoneTab;
      frozenScroll.current = false;
      return;
    }
    if (restoredTab.current === null) {
      restoredTab.current = phoneTab;
      committedTab.current = phoneTab;
      lastScroll.current = window.scrollY;
      return;
    }
    if (restoredTab.current === phoneTab) {
      committedTab.current = phoneTab;
      return;
    }
    if (!capturedLeavingTab.current && domPhoneTab() === committedTab.current) {
      lastScroll.current = capturePhoneScroll(committedTab.current, tabScroll);
      capturedLeavingTab.current = true;
      frozenScroll.current = true;
    }
    capturedLeavingTab.current = false;
    restoredTab.current = phoneTab;
    committedTab.current = phoneTab;
    const top = tabScroll[phoneTab] ?? 0;
    const gen = ++restoreGen.current;
    frozenScroll.current = true;
    window.scrollTo(0, top);
    let frames = 0;
    const tick = () => {
      if (gen !== restoreGen.current) return;
      if (Math.abs(window.scrollY - top) > 1) window.scrollTo(0, top);
      frames += 1;
      if (frames < 1) {
        restoreFrame.current = window.requestAnimationFrame(tick);
        return;
      }
      frozenScroll.current = false;
      lastScroll.current = window.scrollY;
    };
    restoreFrame.current = window.requestAnimationFrame(tick);
    return () => {
      restoreGen.current += 1;
      window.cancelAnimationFrame(restoreFrame.current);
    };
  }, [phoneTab, wide, tabScroll]);

  useEffect(() => {
    if (wide) return;
    const previousRestoration = window.history.scrollRestoration;
    window.history.scrollRestoration = "manual";
    const onScroll = () => {
      if (frozenScroll.current) return;
      if (domPhoneTab() !== committedTab.current) return;
      lastScroll.current = window.scrollY;
      tabScroll[committedTab.current] = window.scrollY;
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    const unsubscribe = router.subscribe("onBeforeNavigate", (event) => {
      const nextTab = phoneTabFromLocation(item.id, event.toLocation);
      if (nextTab === committedTab.current) return;
      restoreGen.current += 1;
      window.cancelAnimationFrame(restoreFrame.current);
      lastScroll.current = capturePhoneScroll(committedTab.current, tabScroll);
      capturedLeavingTab.current = true;
      frozenScroll.current = true;
    });
    return () => {
      window.history.scrollRestoration = previousRestoration;
      window.removeEventListener("scroll", onScroll);
      unsubscribe();
    };
  }, [wide, tabScroll, router, item.id]);

  function setSideTab(next: ItemSideTab) {
    if (next === "details") {
      void navigate({
        search: (prev) => ({ ...prev, tab: "details" }),
        replace: true,
      });
      return;
    }
    void navigate({
      search: (prev) => {
        const { tab: _tab, ...rest } = prev;
        return rest;
      },
      replace: true,
    });
  }

  function setPhoneTab(next: ItemPhoneTab) {
    if (next === phoneTab) return;
    restoreGen.current += 1;
    window.cancelAnimationFrame(restoreFrame.current);
    lastScroll.current = capturePhoneScroll(committedTab.current, tabScroll);
    capturedLeavingTab.current = true;
    frozenScroll.current = true;
    void navigate({
      search: (prev) => {
        const { tab: _tab, conversation: _conversation, ...rest } = prev;
        if (next === "document") return rest;
        if (next === "conversation") return { ...rest, tab: "conversation" };
        return { ...rest, tab: "details" };
      },
      replace: false,
      resetScroll: false,
    });
  }

  function startEdit() {
    setEditing(true);
    if (wide) setSideTab("details");
    else setPhoneTab("details");
  }

  const conversation = <div ref={setConversationHost} className="min-w-0" />;
  const conversationRegion = (
    <ConversationRegion
      key={item.id}
      item={item}
      station={stationKeySelected}
      shownVersion={shownVersion}
      onStationChange={(next) => {
        setSelected(next);
        setVersion(null);
      }}
      composerHost={wide ? undefined : composerHost}
      hideComposer={wideReview}
    />
  );

  const details = (
    <ItemDetails
      item={item}
      editing={editing}
      onEdit={startEdit}
      onCloseEdit={() => setEditing(false)}
      formRef={formRef}
    />
  );

  const documentPane = (
    <ArtifactPane
      item={item}
      stationId={stationId}
      requestedVersion={shownVersion}
      onVersionChange={setVersion}
      onBackToStation={() => {
        setSelected(currentKey);
        setVersion(null);
      }}
    />
  );

  const commentBoxAvailable = stationKeySelected === currentKey;
  const showComposerSlot =
    !wide && phoneTab === "conversation" && commentBoxAvailable;

  useLayoutEffect(() => {
    setComposerHost(showComposerSlot ? composerHostRef.current : null);
  }, [showComposerSlot]);

  useLayoutEffect(() => {
    if (!conversationHost) return;
    conversationHost.appendChild(conversationHolder);
    return () => {
      conversationHolder.remove();
    };
  }, [conversationHost, conversationHolder]);

  return (
    <div
      data-slot="item-page"
      className="flex w-full flex-col gap-6"
      style={
        !wide && barHeight > 0 ? { paddingBottom: barHeight + 16 } : undefined
      }
    >
      <ItemHeader
        item={item}
        viewingStationId={stationId}
        viewingVersion={shownVersion}
        onReturnToCurrent={() => {
          setSelected(currentKey);
          setVersion(null);
        }}
        onEdit={startEdit}
        hideDecisions={!wide}
      />
      <ItemFlags item={item} />
      <LineageStrip
        item={item}
        selectedStationId={stationId}
        onSelectStation={(next) => {
          setSelected(next);
          setVersion(null);
        }}
      />
      {wide ? (
        <div
          ref={panesRef}
          data-slot="panes-row"
          className="grid min-h-[400px] grid-cols-[minmax(0,2fr)_minmax(340px,1fr)] grid-rows-[minmax(0,1fr)] items-stretch gap-6"
          style={paneHeight != null ? { height: paneHeight } : undefined}
        >
          {documentPane}
          <ItemSideColumn
            wide={wide}
            tab={sideTab}
            openQuestions={countOpen(currentMessages.data?.messages)}
            onTabChange={setSideTab}
            conversation={conversation}
            details={details}
            footer={
              wideReview ? (
                <DecisionBox
                  key={item.id}
                  item={item}
                  viewingStationId={stationId}
                  viewingVersion={shownVersion}
                  onReturnToCurrent={() => {
                    setSelected(currentKey);
                    setVersion(null);
                  }}
                />
              ) : null
            }
          />
        </div>
      ) : (
        <ItemPhoneTabs
          tab={phoneTab}
          openQuestions={countOpen(currentMessages.data?.messages)}
          onTabChange={setPhoneTab}
          document={documentPane}
          conversation={conversation}
          details={details}
        />
      )}
      {createPortal(conversationRegion, conversationHolder)}
      {wide ? null : (
        <PhoneBottomBar
          item={item}
          tab={phoneTab}
          viewingStationId={stationId}
          viewingVersion={shownVersion}
          commentBox={
            showComposerSlot ? (
              <div
                ref={composerHostRef}
                data-slot="phone-composer"
                className="flex flex-col"
              />
            ) : null
          }
          onReturnToCurrent={() => {
            setSelected(currentKey);
            setVersion(null);
          }}
          onOpenConversation={() => setPhoneTab("conversation")}
          onHeight={setBarHeight}
        />
      )}
    </div>
  );
}
