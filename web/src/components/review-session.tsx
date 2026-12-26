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
  markNoLongerWaiting,
  nextTodoIndex,
  parseReviewPosition,
  patchItemDraft,
  type ReviewDecision,
  type ReviewEntry,
  type ReviewSession,
  type ReviewStartPage,
  resetReviewSession,
  reviewEntriesFromGroups,
  reviewHasUnsentText,
  reviewIsDeciding,
  reviewStartLocation,
  setEntryResult,
  setReviewDecisionHandler,
  setReviewViewItem,
  startReviewSession,
  stillWaiting,
  subscribeReviewSession,
} from "@/lib/review-session";

type LeaveKind = "exit" | "end";

type ReviewViewValue = {
  session: ReviewSession | null;
  inReviewView: boolean;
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
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useRouterState({ select: (state) => state.location });
  const [leaveOpen, setLeaveOpen] = useState(false);
  const advancing = useRef(false);
  const exitButtonRef = useRef<HTMLButtonElement | null>(null);

  const reviewPos = parseReviewPosition(
    (location.search as { review?: unknown }).review,
  );
  const onItemPage = location.pathname.startsWith("/items/");
  const inReviewView = Boolean(session && onItemPage && reviewPos != null);
  const position = inReviewView ? (reviewPos ?? null) : null;
  const entry =
    session && position != null
      ? (session.entries[position - 1] ?? null)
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
            if (reviewHasUnsentText()) {
              setLeaveOpen(true);
              return;
            }
            goStart();
            return;
          }
          const row = current.entries[next];
          if (!row) return;
          const item = await loadItem(queryClient, row.itemId);
          if (!item || !stillWaiting(item, row.stationId)) {
            markNoLongerWaiting(next);
            cursor = next;
            continue;
          }
          await navigate({
            to: "/items/$itemId",
            params: { itemId: row.itemId },
            search: { review: next + 1 },
          });
          return;
        }
        if (reviewHasUnsentText()) {
          setLeaveOpen(true);
          return;
        }
        goStart();
      } finally {
        advancing.current = false;
      }
    },
    [goStart, navigate, queryClient],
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
      startReviewSession(entries, startProject, startPage);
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
          await navigate({
            to: "/items/$itemId",
            params: { itemId: row.itemId },
            search: { review: next + 1 },
          });
          return;
        }
        markNoLongerWaiting(next);
        cursor = next;
      }
      goStart();
    },
    [goStart, navigate, queryClient],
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
    if (position == null || position <= 1) return;
    await openIndex(position - 2);
  }, [openIndex, position]);

  const openPosition = useCallback(
    async (nextPosition: number) => {
      await openIndex(nextPosition - 1);
    },
    [openIndex],
  );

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
      toast.success(decisionMessage(item.number, decision));
      await advanceFrom(index);
    },
    [advanceFrom],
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
    setReviewViewItem(inReviewView && entry ? entry.itemId : null);
    return () => setReviewViewItem(null);
  }, [entry, inReviewView]);

  useEffect(() => {
    if (reviewPos == null) return;
    if (!session) {
      void navigate({ to: "/review", replace: true });
      return;
    }
    if (!onItemPage) return;
    const row = session.entries[reviewPos - 1];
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
    const itemId = location.pathname.slice("/items/".length);
    if (itemId !== row.itemId) {
      void navigate({
        to: "/items/$itemId",
        params: { itemId: row.itemId },
        search: { review: reviewPos },
        replace: true,
      });
    }
  }, [location.pathname, navigate, onItemPage, reviewPos, session]);

  const value = useMemo<ReviewViewValue>(
    () => ({
      session,
      inReviewView,
      position,
      entry,
      startReview,
      skip,
      next,
      previous,
      openPosition,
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
      openPosition,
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
