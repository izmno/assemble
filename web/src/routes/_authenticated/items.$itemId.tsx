import { createFileRoute, Link, useRouter } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { ArtifactPane } from "@/components/artifact-pane";
import { ConversationRegion } from "@/components/conversation-region";
import { DecisionBox } from "@/components/decision-box";
import { ItemDetails } from "@/components/item-details";
import { ItemFlags } from "@/components/item-flags";
import { ItemHeader } from "@/components/item-header";
import {
  ItemSideColumn,
  type ItemSideTab,
} from "@/components/item-side-column";
import { LineageStrip } from "@/components/lineage-strip";
import { ReviewEndPage } from "@/components/review-end";
import { useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import { useResolvedItem } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import { stationKey, useMessages } from "@/lib/api/messages";
import type { Item, Message } from "@/lib/api/types";
import { parseReviewSearch } from "@/lib/review-session";
import { usePaneFillHeight } from "@/lib/use-pane-fill-height";
import { useWideScreen } from "@/lib/use-wide-screen";

type ItemSearch = {
  conversation?: "open";
  tab?: "details";
  review?: number | "end";
};

export const Route = createFileRoute("/_authenticated/items/$itemId")({
  staticData: { title: "Item" },
  validateSearch: (search: Record<string, unknown>): ItemSearch => {
    const next: ItemSearch = {};
    if (search.conversation === "open") next.conversation = "open";
    if (search.tab === "details") next.tab = "details";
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
  const tab: ItemSideTab =
    search.tab === "details" ? "details" : "conversation";

  function setTab(next: ItemSideTab) {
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

  function startEdit() {
    setEditing(true);
    if (wide) setTab("details");
  }

  const conversation = (
    <ConversationRegion
      key={item.id}
      item={item}
      station={stationKeySelected}
      shownVersion={shownVersion}
      onStationChange={(next) => {
        setSelected(next);
        setVersion(null);
      }}
      sheetRequested={search.conversation === "open"}
      onOpenSheet={() => {
        void navigate({
          search: (prev) => ({ ...prev, conversation: "open" }),
        });
      }}
      onCloseSheet={() => {
        void navigate({
          search: (prev) => {
            const { conversation: _conversation, ...rest } = prev;
            return rest;
          },
          replace: true,
        });
      }}
      onBack={() => {
        router.history.back();
      }}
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

  return (
    <div
      data-slot="item-page"
      className="flex w-full flex-col gap-6 pb-16 sm:pb-0"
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
      <div id="conversation-jump" className="empty:hidden lg:hidden" />
      <div
        ref={panesRef}
        data-slot="panes-row"
        className={
          wide
            ? "grid min-h-[400px] grid-cols-[minmax(0,2fr)_minmax(340px,1fr)] grid-rows-[minmax(0,1fr)] items-stretch gap-6"
            : "grid grid-cols-1 items-start gap-6"
        }
        style={wide && paneHeight != null ? { height: paneHeight } : undefined}
      >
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
        <ItemSideColumn
          wide={wide}
          tab={tab}
          openQuestions={countOpen(currentMessages.data?.messages)}
          onTabChange={setTab}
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
      {wide ? null : details}
    </div>
  );
}
