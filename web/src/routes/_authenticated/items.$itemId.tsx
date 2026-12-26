import { createFileRoute, Link, useRouter } from "@tanstack/react-router";
import { useState } from "react";
import { ArtifactPane } from "@/components/artifact-pane";
import { ConversationRegion } from "@/components/conversation-region";
import { ItemFlags } from "@/components/item-flags";
import { ItemHeader } from "@/components/item-header";
import { ItemHistory } from "@/components/item-history";
import { ItemLinks } from "@/components/item-links";
import { ItemProperties } from "@/components/item-properties";
import { LineageStrip } from "@/components/lineage-strip";
import { Button } from "@/components/ui/button";
import { useResolvedItem } from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import type { Item } from "@/lib/api/types";

type ItemSearch = { conversation?: "open" };

export const Route = createFileRoute("/_authenticated/items/$itemId")({
  staticData: { title: "Item" },
  validateSearch: (search: Record<string, unknown>): ItemSearch => {
    if (search.conversation === "open") return { conversation: "open" };
    return {};
  },
  component: ItemPage,
});

function ItemPage() {
  const { itemId } = Route.useParams();
  const item = useResolvedItem(itemId);

  if (item.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading item…
      </p>
    );
  }

  if (item.isError) {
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
  const currentKey = item.stationId ?? "inbox";
  const [selected, setSelected] = useState(currentKey);
  const [tracked, setTracked] = useState(currentKey);
  const [trackedItem, setTrackedItem] = useState(item.id);
  const [version, setVersion] = useState<number | null>(null);
  let stationKey = selected;
  let shownVersion = version;
  if (tracked !== currentKey || trackedItem !== item.id) {
    setTracked(currentKey);
    setTrackedItem(item.id);
    setSelected(currentKey);
    setVersion(null);
    stationKey = currentKey;
    shownVersion = null;
  }
  const stationId = stationKey === "inbox" ? null : stationKey;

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
      />
      <ItemFlags item={item} />
      <ItemProperties item={item} />
      <LineageStrip
        item={item}
        selectedStationId={stationId}
        onSelectStation={(next) => {
          setSelected(next);
          setVersion(null);
        }}
        onSelectVersion={(next, picked) => {
          setSelected(next);
          setVersion(picked);
        }}
      />
      <div id="conversation-jump" className="empty:hidden lg:hidden" />
      <div className="grid items-start gap-6 lg:grid-cols-2">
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
        <ConversationRegion
          item={item}
          station={stationKey}
          onStationChange={(next) => {
            setSelected(next);
            setVersion(null);
          }}
          sheetRequested={search.conversation === "open"}
          onOpenSheet={() => {
            void navigate({ search: { conversation: "open" } });
          }}
          onCloseSheet={() => {
            void navigate({ search: {}, replace: true });
          }}
          onBack={() => {
            router.history.back();
          }}
        />
      </div>
      <ItemLinks item={item} />
      <ItemHistory item={item} />
    </div>
  );
}
