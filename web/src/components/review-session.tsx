import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import {
  createContext,
  type ReactNode,
  type RefObject,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { toast } from "sonner";
import { getItem, itemQueryKey, useItem } from "@/lib/api/artifacts";
import type { Item } from "@/lib/api/types";
import type { ReviewStationGroup } from "@/lib/review-queue";
import {
  decisionMessage,
  firstTodoIndex,
  getReviewSession,
  lastShownEntry,
  markNoLongerWaiting,
  nextTodoIndex,
  parseReviewSearch,
  patchItemDraft,
  type ReviewDecision,
  type ReviewEntry,
  type ReviewSession,
  type ReviewStartPage,
  reopenSkippedEntries,
  resetReviewSession,
  reviewEntriesFromGroups,
  reviewHasUnsentText,
  reviewIsDeciding,
  reviewIsFinished,
  reviewStartLocation,
  setEntryResult,
  setLastShownIndex,
  setReviewDecisionHandler,
  setReviewViewItem,
  startReviewSession,
  stillWaiting,
  subscribeReviewSession,
} from "@/lib/review-session";
import { useWideScreen } from "@/lib/use-wide-screen";

type LeaveKind = "exit" | "end";

type ReviewViewValue = {
  session: ReviewSession | null;
  inReviewView: boolean;
  onEndPage: boolean;
  position: number | null;
  entry: ReviewEntry | null;
  startReview: (
    groups: ReviewStationGroup[],
    startProject: string | undefined,
    stationId?: string,
    startPage?: ReviewStartPage,
  ) => Promise<void>;
  skip: () => Promise<void>;
  next: () => Promise<void>;
  previous: () => Promise<void>;
  openPosition: (position: number) => Promise<void>;
  openSkipped: () => Promise<void>;
  requestLeave: (kind: LeaveKind) => void;
  confirmLeave: () => void;
  cancelLeave: () => void;
  leaveOpen: boolean;
  completeDecision: (item: Item, decision: ReviewDecision) => Promise<void>;
  markCurrentNotReviewable: () => void;
  exitButtonRef: RefObject<HTMLButtonElement | null>;
};

const ReviewViewContext = createContext<ReviewViewValue | null>(null);

function useSessionSnapshot() {
  return useSyncExternalStore(
    subscribeReviewSession,
    getReviewSession,
    getReviewSession,
  );
}

export function useReviewView() {
  return useContext(ReviewViewContext);
}

export function useReviewDrafts(itemId: string) {
  const view = useReviewView();
  const active = Boolean(view?.session);
  return {
    active,
    draft: active ? (view?.session?.drafts[itemId] ?? null) : null,
    save: (patch: Parameters<typeof patchItemDraft>[1]) => {
      if (active) patchItemDraft(itemId, patch);
    },
  };
}

async function loadItem(
  queryClient: ReturnType<typeof useQueryClient>,
  itemId: string,
): Promise<Item | null> {
  try {
    return await queryClient.fetchQuery({
      queryKey: itemQueryKey(itemId),
      queryFn: () => getItem(itemId),
    });
  } catch {
    return null;
  }
}

export function ReviewSessionProvider({ children }: { children: ReactNode }) {
  const session = useSessionSnapshot();
  const wide = useWideScreen();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useRouterState({ select: (state) => state.location });
  const [leaveOpen, setLeaveOpen] = useState(false);
  const advancing = useRef(false);
  const exitButtonRef = useRef<HTMLButtonElement | null>(null);

  const reviewSearch = parseReviewSearch(
    (location.search as { review?: unknown }).review,
  );
  const reviewPos = typeof reviewSearch === "number" ? reviewSearch : null;
  const onEndPage = Boolean(
    session &&
      location.pathname.startsWith("/items/") &&
      reviewSearch === "end" &&
      reviewIsFinished(session.entries),
  );
  const onItemPage = location.pathname.startsWith("/items/");
  const inReviewView = Boolean(
    session && onItemPage && (reviewPos != null || onEndPage),
  );
  const position = inReviewView && !onEndPage ? (reviewPos ?? null) : null;
  const entry =
    session && position != null
      ? (session.entries[position - 1] ?? null)
      : onEndPage
        ? lastShownEntry(session)
        : null;

  const goStart = useCallback(() => {
    const current = getReviewSession();
    const start = reviewStartLocation(current);
    setLeaveOpen(false);
    resetReviewSession();
    if (start.to === "/board") {
      void navigate({ to: "/board", search: start.search, replace: true });
      return;
    }
    void navigate({ to: "/review", search: start.search, replace: true });
  }, [navigate]);

  const goEnd = useCallback(() => {
    const current = getReviewSession();
    const last = lastShownEntry(current);
    if (!current || !last) {
      goStart();
      return;
    }
    void navigate({
      to: "/items/$itemId",
      params: { itemId: last.itemId },
      search: { review: "end" },
    });
  }, [goStart, navigate]);

  const openIndex = useCallback(
    async (index: number) => {
      const current = getReviewSession();
      const row = current?.entries[index];
      if (!current || !row) return;
      if (row.result === "open") {
        const item = await loadItem(queryClient, row.itemId);
        if (!item || !stillWaiting(item, row.stationId)) {
          markNoLongerWaiting(index);
        }
      }
      setLastShownIndex(index);
      await navigate({
        to: "/items/$itemId",
        params: { itemId: row.itemId },
        search: { review: index + 1 },
      });
    },
    [navigate, queryClient],
  );

  const advanceFrom = useCallback(
    async (currentIndex: number) => {
      if (advancing.current) return;
      advancing.current = true;
      try {
        let cursor = currentIndex;
        const total = getReviewSession()?.entries.length ?? 0;
        for (let step = 0; step < total; step += 1) {
          const current = getReviewSession();
          if (!current) return;
          const next = nextTodoIndex(current.entries, cursor);
          if (next == null) {
            goEnd();
            return;
          }
          const row = current.entries[next];
          if (!row) return;
          const item = await loadItem(queryClient, row.itemId);
          if (!item || !stillWaiting(item, row.stationId)) {
            markNoLongerWaiting(next);
            setLastShownIndex(next);
            cursor = next;
            continue;
          }
          setLastShownIndex(next);
          await navigate({
            to: "/items/$itemId",
            params: { itemId: row.itemId },
            search: { review: next + 1 },
          });
          return;
        }
        goEnd();
      } finally {
        advancing.current = false;
      }
    },
    [goEnd, navigate, queryClient],
  );

  const startReview = useCallback(
    async (
      groups: ReviewStationGroup[],
      startProject: string | undefined,
      stationId?: string,
      startPage?: ReviewStartPage,
    ) => {
      const entries = reviewEntriesFromGroups(groups, stationId);
      if (entries.length === 0) return;
      startReviewSession(entries, startProject, startPage, stationId);
      let cursor = -1;
      const total = entries.length;
      for (let step = 0; step < total; step += 1) {
        const current = getReviewSession();
        if (!current) return;
        const next =
          cursor < 0
            ? firstTodoIndex(current.entries)
            : nextTodoIndex(current.entries, cursor);
        if (next == null) break;
        const row = current.entries[next];
        if (!row) break;
        const item = await loadItem(queryClient, row.itemId);
        if (item && stillWaiting(item, row.stationId)) {
          setLastShownIndex(next);
          await navigate({
            to: "/items/$itemId",
            params: { itemId: row.itemId },
            search: { review: next + 1 },
          });
          return;
        }
        markNoLongerWaiting(next);
        setLastShownIndex(next);
        cursor = next;
      }
      goEnd();
    },
    [goEnd, navigate, queryClient],
  );

  const skip = useCallback(async () => {
    if (position == null || !entry || entry.result !== "open") return;
    setEntryResult(position - 1, "skipped");
    await advanceFrom(position - 1);
  }, [advanceFrom, entry, position]);

  const next = useCallback(async () => {
    if (position == null) return;
    await advanceFrom(position - 1);
  }, [advanceFrom, position]);

  const previous = useCallback(async () => {
    if (onEndPage) {
      const current = getReviewSession();
      if (!current) return;
      await openIndex(current.lastShownIndex);
      return;
    }
    if (position == null || position <= 1) return;
    await openIndex(position - 2);
  }, [onEndPage, openIndex, position]);

  const openPosition = useCallback(
    async (nextPosition: number) => {
      await openIndex(nextPosition - 1);
    },
    [openIndex],
  );

  const openSkipped = useCallback(async () => {
    const first = reopenSkippedEntries();
    if (first == null) return;
    await openIndex(first);
  }, [openIndex]);

  const requestLeave = useCallback(
    (_kind: LeaveKind) => {
      if (reviewHasUnsentText()) {
        setLeaveOpen(true);
        return;
      }
      goStart();
    },
    [goStart],
  );

  const confirmLeave = useCallback(() => {
    goStart();
  }, [goStart]);

  const cancelLeave = useCallback(() => {
    setLeaveOpen(false);
    queueMicrotask(() => exitButtonRef.current?.focus());
  }, []);

  const completeDecision = useCallback(
    async (item: Item, decision: ReviewDecision) => {
      const current = getReviewSession();
      if (!current) return;
      const index = current.entries.findIndex(
        (entry) => entry.itemId === item.id,
      );
      if (index < 0 || current.entries[index]?.result !== "open") return;
      if (decision.kind === "approved") {
        setEntryResult(index, "approved");
      } else if (decision.kind === "changes_requested") {
        setEntryResult(index, "changes_requested");
      } else if (decision.kind === "sent_back") {
        setEntryResult(index, "sent_back", { sentBackTo: decision.station });
      } else {
        setEntryResult(index, "rejected");
      }
      patchItemDraft(item.id, {
        ...(wide ? { composer: "", kind: "comment" as const } : {}),
        changesComment: "",
        changesEdited: false,
        changesOpen: false,
        sendBackReason: "",
        sendBackTarget: "",
        sendBackOpen: false,
        rejectReason: "",
        rejectOpen: false,
      });
      toast.success(decisionMessage(item.number, decision));
      await advanceFrom(index);
    },
    [advanceFrom, wide],
  );

  const markCurrentNotReviewable = useCallback(() => {
    if (position == null) return;
    markNoLongerWaiting(position - 1);
  }, [position]);

  useEffect(() => {
    setReviewDecisionHandler((item, decision) => {
      void completeDecision(item, decision);
    });
    return () => setReviewDecisionHandler(null);
  }, [completeDecision]);

  useEffect(() => {
    setReviewViewItem(
      inReviewView && !onEndPage && entry ? entry.itemId : null,
    );
    return () => setReviewViewItem(null);
  }, [entry, inReviewView, onEndPage]);

  useEffect(() => {
    if (reviewSearch == null) return;
    if (!session) {
      void navigate({ to: "/review", replace: true });
      return;
    }
    if (!onItemPage) return;
    const itemId = location.pathname.slice("/items/".length);
    if (reviewSearch === "end") {
      if (!reviewIsFinished(session.entries)) {
        const row = lastShownEntry(session);
        if (!row) {
          const start = reviewStartLocation(session);
          if (start.to === "/board") {
            void navigate({
              to: "/board",
              search: start.search,
              replace: true,
            });
            return;
          }
          void navigate({
            to: "/review",
            search: start.search,
            replace: true,
          });
          return;
        }
        void navigate({
          to: "/items/$itemId",
          params: { itemId: row.itemId },
          search: { review: session.lastShownIndex + 1 },
          replace: true,
        });
        return;
      }
      const last = lastShownEntry(session);
      if (last && itemId !== last.itemId) {
        void navigate({
          to: "/items/$itemId",
          params: { itemId: last.itemId },
          search: { review: "end" },
          replace: true,
        });
      }
      return;
    }
    const row = session.entries[reviewSearch - 1];
    if (!row) {
      const start = reviewStartLocation(session);
      if (start.to === "/board") {
        void navigate({ to: "/board", search: start.search, replace: true });
        return;
      }
      void navigate({
        to: "/review",
        search: start.search,
        replace: true,
      });
      return;
    }
    if (itemId !== row.itemId) {
      void navigate({
        to: "/items/$itemId",
        params: { itemId: row.itemId },
        search: { review: reviewSearch },
        replace: true,
      });
    }
  }, [location.pathname, navigate, onItemPage, reviewSearch, session]);

  const value = useMemo<ReviewViewValue>(
    () => ({
      session,
      inReviewView,
      onEndPage,
      position,
      entry,
      startReview,
      skip,
      next,
      previous,
      openPosition,
      openSkipped,
      requestLeave,
      confirmLeave,
      cancelLeave,
      leaveOpen,
      completeDecision,
      markCurrentNotReviewable,
      exitButtonRef,
    }),
    [
      cancelLeave,
      completeDecision,
      confirmLeave,
      entry,
      inReviewView,
      leaveOpen,
      markCurrentNotReviewable,
      next,
      onEndPage,
      openPosition,
      openSkipped,
      position,
      previous,
      requestLeave,
      session,
      skip,
      startReview,
    ],
  );

  return (
    <ReviewViewContext.Provider value={value}>
      <ReviewCurrentWatch
        enabled={Boolean(
          inReviewView && entry?.result === "open" && position != null,
        )}
        itemId={entry?.itemId ?? ""}
        stationId={entry?.stationId ?? ""}
        position={position}
      />
      {children}
    </ReviewViewContext.Provider>
  );
}

function ReviewCurrentWatch({
  enabled,
  itemId,
  stationId,
  position,
}: {
  enabled: boolean;
  itemId: string;
  stationId: string;
  position: number | null;
}) {
  const item = useItem(enabled ? itemId : "");
  useEffect(() => {
    if (!enabled || position == null || !item.data) return;
    if (!stillWaiting(item.data, stationId) && !reviewIsDeciding(itemId)) {
      markNoLongerWaiting(position - 1);
    }
  }, [enabled, item.data, itemId, position, stationId]);
  return null;
}
