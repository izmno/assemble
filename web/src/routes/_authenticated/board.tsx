import { createFileRoute, Link } from "@tanstack/react-router";
import { PlusIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { AddItemDialog } from "@/components/add-item-dialog";
import { BoardColumn } from "@/components/board-column";
import { ItemSearch } from "@/components/item-search";
import {
  ProjectFilterMenu,
  ProjectsLoadError,
  UnknownProjectNotice,
} from "@/components/project-filter";
import { useReviewView } from "@/components/review-session";
import { statusOptions } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import { useItems, useWaitingItems } from "@/lib/api/items";
import { useLines } from "@/lib/api/lines";
import { useAllStations, useStations } from "@/lib/api/stations";
import type { Item, Line, Station } from "@/lib/api/types";
import { buildColumns } from "@/lib/board-columns";
import {
  activeCardCount,
  awaitingReviewCount,
  type BoardLineChoice,
  inboxBoardChoice,
  itemsForBoardChoice,
  lineAfterEmptyProject,
  readRememberedBoardLine,
  rememberBoardLine,
  resolveBoardLineChoice,
  switcherTabLabel,
} from "@/lib/board-line";
import {
  type BoardSearchParams,
  joinStatuses,
  parseBoardSearch,
  parseStatuses,
} from "@/lib/item-search";
import { isSingleProjectFilter } from "@/lib/project-filter";
import { groupWaitingByStation, statusesHideWaiting } from "@/lib/review-queue";
import type { ReviewBoardStart } from "@/lib/review-session";
import { stationsOnLine } from "@/lib/station-label";
import { useBoardFillHeight } from "@/lib/use-board-fill-height";
import { useBoardWideScreen } from "@/lib/use-board-wide-screen";
import { useProjectFilter } from "@/lib/use-project-filter";
import { wipCount } from "@/lib/wip";

const showRejectedKey = "assemble.board.showRejected";

function readShowRejected(): boolean {
  try {
    return localStorage.getItem(showRejectedKey) === "1";
  } catch {
    return false;
  }
}

function rememberShowRejected(value: boolean) {
  try {
    localStorage.setItem(showRejectedKey, value ? "1" : "0");
  } catch {
    // Storage can be blocked. The choice stays for this view and starts off next time.
  }
}

function withoutRejected(items: Item[], showRejected: boolean): Item[] {
  if (showRejected) return items;
  return items.filter((item) => item.status !== "rejected");
}

type BoardSearch = BoardSearchParams;

type BoardColumnModel = {
  key: string;
  headingId: string;
  title: string;
  items: Item[];
  emptyText: string;
  wipLimit?: number | null;
  inbox?: boolean;
  wipTotal?: number;
};

function atStation(items: Item[], stationId: string) {
  return items.filter((item) => item.stationId === stationId);
}

function inboxItems(items: Item[]) {
  return items.filter((item) => item.stationId == null);
}

function stationColumn(
  station: Station,
  items: Item[],
  wipTotal?: number,
): BoardColumnModel {
  return {
    key: station.id,
    headingId: `column-${station.id}`,
    title: station.name,
    items: atStation(items, station.id),
    emptyText: "No items",
    wipLimit: station.wipLimit,
    wipTotal,
  };
}

function inboxColumn(items: Item[]): BoardColumnModel {
  return {
    key: "inbox",
    headingId: "inbox-heading",
    title: "Inbox",
    items,
    emptyText: "No items",
    inbox: true,
  };
}

export const Route = createFileRoute("/_authenticated/board")({
  staticData: { title: "Board" },
  validateSearch: (search: Record<string, unknown>): BoardSearch =>
    parseBoardSearch(search),
  component: BoardPage,
});

function columnsFor(
  stationRows: Station[],
  list: Item[],
  stationId: string | undefined,
  allProjects: Item[] | null,
  includeInbox: boolean,
): BoardColumnModel[] {
  if (stationId === "inbox") return [inboxColumn(inboxItems(list))];
  if (stationRows.length === 0) return [];
  const wipTotalFor = (station: Station) =>
    allProjects && typeof station.wipLimit === "number"
      ? wipCount(atStation(allProjects, station.id))
      : undefined;
  const station = stationId
    ? stationRows.find((row) => row.id === stationId)
    : undefined;
  if (station) {
    return [stationColumn(station, list, wipTotalFor(station))];
  }
  const columns = buildColumns(stationRows, list).map((column) =>
    stationColumn(column.station, column.items, wipTotalFor(column.station)),
  );
  if (!includeInbox) return columns;
  const inbox = inboxItems(list);
  if (inbox.length === 0) return columns;
  return [inboxColumn(inbox), ...columns];
}

function filterLabel(stationRows: Station[] | null, stationId?: string) {
  if (!stationId || !stationRows) return null;
  if (stationId === "inbox") return "Showing Inbox";
  const station = stationRows.find((row) => row.id === stationId);
  return station
    ? `Showing ${station.name}`
    : "That station is not on the line.";
}

function StatusChips({
  selected,
  onChange,
}: {
  selected: string[];
  onChange: (statuses: string[]) => void;
}) {
  return (
    // biome-ignore lint/a11y/useSemanticElements: a row of toggle buttons, not a form fieldset
    <div role="group" aria-label="Status" className="flex flex-wrap gap-2">
      {statusOptions.map((option) => {
        const pressed = selected.includes(option.value);
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={pressed}
            onClick={() =>
              onChange(
                pressed
                  ? selected.filter((status) => status !== option.value)
                  : [...selected, option.value],
              )
            }
            className={`rounded-full px-3 py-1 text-xs font-medium ring-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring ${
              pressed
                ? "bg-primary text-primary-foreground ring-primary"
                : "bg-background text-muted-foreground ring-foreground/15 hover:bg-muted"
            }`}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

function LineSwitcher({
  lines,
  choice,
  counts,
  onSelect,
}: {
  lines: Line[];
  choice: BoardLineChoice;
  counts: Map<string, { cards: number; review: number }>;
  onSelect: (choice: BoardLineChoice) => void;
}) {
  const tabs: { id: BoardLineChoice; name: string; review: boolean }[] = [
    { id: inboxBoardChoice, name: "Inbox", review: false },
    ...lines.map((line) => ({ id: line.id, name: line.name, review: true })),
  ];
  return (
    <nav
      aria-label="Lines"
      className="flex min-w-0 max-w-full gap-2 overflow-x-auto pb-1"
    >
      {tabs.map((tab) => {
        const count = counts.get(tab.id) ?? { cards: 0, review: 0 };
        const selected = choice === tab.id;
        return (
          <button
            key={tab.id}
            type="button"
            aria-pressed={selected}
            onClick={() => onSelect(tab.id)}
            className={`shrink-0 rounded-full px-3 py-1 text-sm font-medium ring-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring ${
              selected
                ? "bg-primary text-primary-foreground ring-primary"
                : "bg-background text-muted-foreground ring-foreground/15 hover:bg-muted"
            }`}
          >
            {switcherTabLabel(
              tab.name,
              count.cards,
              tab.review ? count.review : 0,
            )}
          </button>
        );
      })}
    </nav>
  );
}

function UnknownLineNotice({ onOpenFirst }: { onOpenFirst: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="alert" className="text-sm text-destructive">
        This line does not exist
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onOpenFirst}>
        Open the first line
      </Button>
    </div>
  );
}

function BoardPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const { stationId, q, status, line: urlLine } = search;
  const statuses = parseStatuses(status);
  const projectFilter = useProjectFilter(search, navigate);
  const review = useReviewView();
  const items = useItems(
    {
      q,
      status,
      ...(projectFilter.apiProjectId
        ? { projectId: projectFilter.apiProjectId }
        : {}),
    },
    { enabled: projectFilter.ready && !projectFilter.unknown },
  );
  const hideWaiting = statusesHideWaiting(statuses);
  const waiting = useWaitingItems({
    enabled: projectFilter.ready && !projectFilter.unknown && !hideWaiting,
    q,
    projectId: projectFilter.apiProjectId,
  });
  const allProjectItems = useItems(
    { q, status },
    {
      enabled:
        projectFilter.ready &&
        !projectFilter.unknown &&
        projectFilter.singleProject,
    },
  );
  const linesQuery = useLines();
  const firstLineStations = useStations();
  const lineRows = linesQuery.isSuccess ? linesQuery.data.lines : null;
  const multiLine = (lineRows?.length ?? 0) > 1;
  const allStations = useAllStations(multiLine);
  // Keep the one-line Board on the first-line stations request, matching
  // the previous load path. All stations are only required for the switcher.
  const stations = multiLine ? allStations : firstLineStations;
  const [addOpen, setAddOpen] = useState(false);
  const [showRejected, setShowRejected] = useState(readShowRejected);
  const filtered = Boolean(q || status);
  const showRejectedItems = showRejected || statuses.length > 0;
  // Picking statuses shows exactly those, rejected included.
  const list =
    items.isSuccess && (!items.isPlaceholderData || !projectFilter.apiProjectId)
      ? withoutRejected(items.data, showRejectedItems)
      : null;
  const allProjectsList =
    projectFilter.singleProject &&
    allProjectItems.isSuccess &&
    !allProjectItems.isPlaceholderData
      ? withoutRejected(allProjectItems.data, showRejectedItems)
      : null;
  const allStationRows = stations.isSuccess ? stations.data.stations : null;
  const resolved =
    lineRows && allStationRows
      ? resolveBoardLineChoice({
          urlLine,
          storedLine: readRememberedBoardLine(),
          stationId,
          stations: allStationRows,
          lines: lineRows,
        })
      : null;
  const unknownLine = Boolean(multiLine && resolved?.unknown);
  const choice = resolved?.choice;
  const stationRows =
    allStationRows === null
      ? null
      : multiLine && choice && choice !== inboxBoardChoice
        ? stationsOnLine(allStationRows, choice)
        : multiLine && choice === inboxBoardChoice
          ? []
          : allStationRows;
  const viewStationId =
    stationId &&
    multiLine &&
    choice &&
    choice !== inboxBoardChoice &&
    stationId !== "inbox" &&
    stationRows &&
    !stationRows.some((row) => row.id === stationId)
      ? undefined
      : stationId;
  const ready =
    projectFilter.ready &&
    !projectFilter.unknown &&
    !items.isPending &&
    !stations.isPending &&
    (!multiLine || !linesQuery.isPending);
  const includeInbox = !multiLine;
  const columns =
    !unknownLine && list !== null && stationRows !== null
      ? multiLine && choice === inboxBoardChoice
        ? [inboxColumn(inboxItems(list))]
        : columnsFor(
            stationRows,
            list,
            viewStationId,
            allProjectsList,
            includeInbox,
          )
      : [];
  const showInbox =
    ready &&
    list !== null &&
    columns.length === 0 &&
    !unknownLine &&
    (!multiLine || choice === inboxBoardChoice);
  const emptyLine =
    ready &&
    multiLine &&
    !unknownLine &&
    choice !== inboxBoardChoice &&
    stationRows !== null &&
    stationRows.length === 0;
  const chip = unknownLine ? null : filterLabel(allStationRows, viewStationId);
  const switcherCounts = useMemo(() => {
    const counts = new Map<string, { cards: number; review: number }>();
    if (!list || !allStationRows || !lineRows) return counts;
    const inbox = itemsForBoardChoice(
      list,
      allStationRows,
      lineRows,
      inboxBoardChoice,
    );
    counts.set(inboxBoardChoice, {
      cards: activeCardCount(inbox),
      review: 0,
    });
    for (const line of lineRows) {
      const lineItems = itemsForBoardChoice(
        list,
        allStationRows,
        lineRows,
        line.id,
      );
      counts.set(line.id, {
        cards: activeCardCount(lineItems),
        review: awaitingReviewCount(lineItems),
      });
    }
    return counts;
  }, [allStationRows, lineRows, list]);
  const waitingGroups = useMemo(() => {
    if (
      hideWaiting ||
      !waiting.isSuccess ||
      !waiting.data ||
      stationRows === null
    ) {
      return [];
    }
    return groupWaitingByStation(waiting.data, stationRows, "all");
  }, [hideWaiting, stationRows, waiting.data, waiting.isSuccess]);
  const waitingByStation = useMemo(() => {
    const counts = new Map<string, number>();
    for (const group of waitingGroups) {
      counts.set(group.station.id, group.items.length);
    }
    return counts;
  }, [waitingGroups]);
  const boardStart: ReviewBoardStart = {
    kind: "board",
    ...(q ? { q } : {}),
    ...(search.project ? { project: search.project } : {}),
    ...(status ? { status } : {}),
    ...(viewStationId ? { stationId: viewStationId } : {}),
    ...(multiLine && choice ? { line: choice } : {}),
  };
  const wide = useBoardWideScreen();
  const columnsRef = useRef<HTMLDivElement>(null);
  const columnsReady =
    (showInbox && list !== null) || columns.length > 0 || emptyLine;
  const boardFill = useBoardFillHeight(wide, columnsRef, columnsReady);
  const columnRegionStyle =
    boardFill.height != null ? { height: boardFill.height } : undefined;
  const lastProject = useRef<string | undefined>(undefined);
  const skipProjectSwitch = useRef(Boolean(urlLine));
  const projectPicked = useRef(false);

  const selectChoice = (next: BoardLineChoice, clearStation: boolean) => {
    rememberBoardLine(next);
    void navigate({
      search: (prev) => ({
        ...prev,
        line: next,
        ...(clearStation ? { stationId: undefined } : {}),
      }),
      replace: true,
    });
  };

  useEffect(() => {
    if (!multiLine || !resolved || resolved.unknown) return;
    rememberBoardLine(resolved.choice);
    if (urlLine === resolved.choice) return;
    void navigate({
      search: (prev) => ({ ...prev, line: resolved.choice }),
      replace: true,
    });
  }, [multiLine, navigate, resolved, urlLine]);

  useEffect(() => {
    if (!multiLine || unknownLine || !choice || list === null || !ready) {
      return;
    }
    if (!isSingleProjectFilter(projectFilter.value)) {
      lastProject.current = projectFilter.value;
      return;
    }
    if (lastProject.current === projectFilter.value && !projectPicked.current) {
      return;
    }
    const first = lastProject.current === undefined;
    lastProject.current = projectFilter.value;
    const picked = projectPicked.current;
    projectPicked.current = false;
    if (first && skipProjectSwitch.current && !picked) return;
    skipProjectSwitch.current = false;
    if (!lineRows || !allStationRows) return;
    const next = lineAfterEmptyProject({
      current: choice,
      inboxCount: switcherCounts.get(inboxBoardChoice)?.cards ?? 0,
      lines: lineRows.map((line) => ({
        id: line.id,
        count: switcherCounts.get(line.id)?.cards ?? 0,
      })),
    });
    if (next === choice) return;
    rememberBoardLine(next);
    void navigate({
      search: (prev) => ({
        ...prev,
        line: next,
        stationId: undefined,
      }),
      replace: true,
    });
  }, [
    allStationRows,
    choice,
    lineRows,
    list,
    multiLine,
    navigate,
    projectFilter.value,
    ready,
    switcherCounts,
    unknownLine,
  ]);

  return (
    <div
      className="flex w-full flex-col gap-6"
      data-board-layout={boardFill.layout}
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-2xl font-medium tracking-tight">Board</h1>
        <div className="flex flex-wrap items-center gap-4">
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4 accent-primary"
              checked={showRejected}
              onChange={(event) => {
                const next = event.currentTarget.checked;
                setShowRejected(next);
                rememberShowRejected(next);
              }}
            />
            Show rejected
          </label>
          <Button type="button" onClick={() => setAddOpen(true)}>
            <PlusIcon aria-hidden="true" />
            Add item
          </Button>
        </div>
      </div>
      {ready && items.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {items.error instanceof Error
            ? items.error.message
            : "Could not load items."}
        </p>
      ) : null}
      {ready && stations.isError && !items.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {stations.error instanceof Error
            ? stations.error.message
            : "Could not load the stations."}
        </p>
      ) : null}
      {ready && linesQuery.isError && !items.isError && !stations.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {linesQuery.error instanceof Error
            ? linesQuery.error.message
            : "Could not load the lines."}
        </p>
      ) : null}
      {projectFilter.projectsFailed ? (
        <ProjectsLoadError onRetry={projectFilter.retryProjects} />
      ) : null}
      {projectFilter.unknown ? (
        <UnknownProjectNotice onShowAll={projectFilter.showAll} />
      ) : null}
      {unknownLine ? (
        <UnknownLineNotice
          onOpenFirst={() => {
            const first = lineRows?.[0]?.id;
            if (first) selectChoice(first, true);
          }}
        />
      ) : null}
      <div className="flex flex-wrap items-center gap-4">
        <ItemSearch
          value={q ?? ""}
          onSearch={(next) =>
            navigate({
              search: (prev) => ({ ...prev, q: next || undefined }),
              replace: true,
            })
          }
        />
        {projectFilter.showMenu ? (
          <ProjectFilterMenu
            value={projectFilter.value}
            projects={projectFilter.projects}
            onChange={(next) => {
              projectPicked.current = true;
              skipProjectSwitch.current = false;
              projectFilter.select(next);
            }}
          />
        ) : null}
        <StatusChips
          selected={statuses}
          onChange={(next) =>
            navigate({
              search: (prev) => ({ ...prev, status: joinStatuses(next) }),
              replace: true,
            })
          }
        />
      </div>
      {multiLine && lineRows && list ? (
        <LineSwitcher
          lines={lineRows}
          choice={unknownLine ? "" : (choice ?? lineRows[0]?.id ?? "")}
          counts={switcherCounts}
          onSelect={(next) => selectChoice(next, true)}
        />
      ) : null}
      {chip ? (
        <div className="flex w-fit flex-wrap items-center gap-3 rounded-full bg-muted px-3 py-1 text-sm">
          <span>{chip}</span>
          <Link
            to="/board"
            search={(prev) => ({ ...prev, stationId: undefined })}
            className="underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            Show all stations
          </Link>
        </div>
      ) : null}
      {emptyLine ? (
        <p className="text-sm text-muted-foreground">
          Add a station on the Line to start moving items.
        </p>
      ) : null}
      {showInbox && list ? (
        <>
          {stations.isSuccess && !multiLine ? (
            <p className="text-sm text-muted-foreground">
              Add a station on the Line to start moving items.
            </p>
          ) : null}
          <div
            ref={columnsRef}
            className="board-column-region flex items-stretch"
            style={columnRegionStyle}
          >
            <BoardColumn
              headingId="inbox-heading"
              title="Inbox"
              items={multiLine ? inboxItems(list) : list}
              emptyText={
                filtered
                  ? "No items match"
                  : multiLine
                    ? "No items"
                    : "No items yet. Add the first one."
              }
            />
          </div>
        </>
      ) : null}
      {columns.length > 0 ? (
        // biome-ignore lint/a11y/useSemanticElements: horizontal scroller for the columns
        <div
          ref={columnsRef}
          role="region"
          aria-label="Board columns"
          className="board-column-region flex items-stretch gap-4 overflow-x-auto overflow-y-hidden pb-2"
          style={columnRegionStyle}
        >
          {columns.map((column) => {
            const reviewCount = column.inbox
              ? undefined
              : waitingByStation.get(column.key);
            return (
              <BoardColumn
                key={column.key}
                headingId={column.headingId}
                title={column.title}
                items={column.items}
                emptyText={filtered ? "No items match" : column.emptyText}
                wipLimit={column.wipLimit}
                inbox={column.inbox}
                wipTotal={column.wipTotal}
                showVisibleCount={
                  projectFilter.singleProject &&
                  typeof column.wipLimit === "number"
                }
                reviewCount={reviewCount}
                onReview={
                  reviewCount && reviewCount >= 1
                    ? () =>
                        void review?.startReview(
                          waitingGroups,
                          projectFilter.value,
                          column.key,
                          boardStart,
                        )
                    : undefined
                }
              />
            );
          })}
        </div>
      ) : null}
      <AddItemDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        defaultProjectId={projectFilter.defaultAddProjectId}
      />
    </div>
  );
}
