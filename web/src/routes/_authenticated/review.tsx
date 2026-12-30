import { createFileRoute, Link } from "@tanstack/react-router";
import { Fragment, useState } from "react";
import { itemHeadingText } from "@/components/item-number";
import {
  ProjectFilterMenu,
  ProjectsLoadError,
  UnknownProjectNotice,
} from "@/components/project-filter";
import { useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import { useWaitingItems } from "@/lib/api/items";
import { useLines } from "@/lib/api/lines";
import { useAllStations, useStations } from "@/lib/api/stations";
import type { Item } from "@/lib/api/types";
import { parseProjectParam } from "@/lib/project-filter";
import { formatRelativeTime } from "@/lib/relative-time";
import {
  flattenReviewLineGroups,
  groupWaitingByLineAndStation,
  notOnALineId,
  otherProjectsLine,
  waitingCountLine,
  waitingItemsForProject,
  waitingItemsInOtherProjects,
  waitingSince,
} from "@/lib/review-queue";
import { useProjectFilter } from "@/lib/use-project-filter";

const visiblePerStation = 3;
const loadFailure = "Could not load the items that wait for a decision.";

type ReviewSearch = {
  project?: string;
};

export const Route = createFileRoute("/_authenticated/review")({
  staticData: { title: "Review" },
  validateSearch: (search: Record<string, unknown>): ReviewSearch => {
    const project = parseProjectParam(search.project);
    return project ? { project } : {};
  },
  component: ReviewPage,
});

function ReviewItemRow({ item }: { item: Item }) {
  return (
    <li>
      <Link
        to="/items/$itemId"
        params={{ itemId: item.id }}
        className="flex w-full min-w-0 flex-col gap-1 rounded-xl bg-card px-4 py-3 text-left ring-1 ring-foreground/10 hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <span className="font-medium break-words">
          {itemHeadingText(item.number, item.title)}
        </span>
        <span className="text-sm text-muted-foreground">
          {formatRelativeTime(waitingSince(item))}
        </span>
      </Link>
    </li>
  );
}

function ReviewStation({
  headingId,
  headingLevel = 2,
  name,
  items,
  onReview,
}: {
  headingId: string;
  headingLevel?: 2 | 3;
  name: string;
  items: Item[];
  onReview: () => void;
}) {
  const [expanded, setExpanded] = useState(false);
  const hidden = Math.max(0, items.length - visiblePerStation);
  const visible =
    expanded || hidden === 0 ? items : items.slice(0, visiblePerStation);
  const Heading = headingLevel === 3 ? "h3" : "h2";
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Heading id={headingId} className="text-sm font-medium">
          {name} {items.length} waiting
        </Heading>
        <Button type="button" variant="outline" onClick={onReview}>
          {`Review ${items.length}`}
        </Button>
      </div>
      <ul className="flex flex-col gap-3">
        {visible.map((item) => (
          <ReviewItemRow key={item.id} item={item} />
        ))}
      </ul>
      {hidden > 0 ? (
        <Button
          type="button"
          variant="outline"
          className="w-fit"
          aria-expanded={expanded}
          onClick={() => setExpanded((current) => !current)}
        >
          {hidden} more
        </Button>
      ) : null}
    </section>
  );
}

function ReviewPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const projectFilter = useProjectFilter(search, navigate);
  const review = useReviewView();
  const waiting = useWaitingItems();
  const lines = useLines();
  const lineRows = lines.data?.lines;
  const multiLine = (lineRows?.length ?? 0) > 1;
  const firstLineStations = useStations();
  const allStations = useAllStations(lines.isSuccess && multiLine);
  // One line keeps the first-line stations request from #72. More than one
  // line loads every station so later lines are not hidden.
  const stations = multiLine ? allStations : firstLineStations;
  const loadFailed = waiting.isError || lines.isError || stations.isError;
  const ready =
    projectFilter.ready &&
    !projectFilter.unknown &&
    waiting.isSuccess &&
    lines.isSuccess &&
    stations.isSuccess;
  const chosenItems =
    ready && waiting.data
      ? waitingItemsForProject(waiting.data, projectFilter.value)
      : [];
  const otherCount =
    ready && waiting.data
      ? waitingItemsInOtherProjects(waiting.data, projectFilter.value).length
      : 0;
  const lineGroups =
    ready && waiting.data && stations.data && lineRows
      ? groupWaitingByLineAndStation(
          waiting.data,
          stations.data.stations,
          lineRows,
          projectFilter.value,
        )
      : [];
  const groups = flattenReviewLineGroups(lineGroups);
  const showLineHeadings = multiLine;
  const showOtherProjects =
    ready &&
    projectFilter.value !== "all" &&
    chosenItems.length === 0 &&
    otherCount >= 1;

  const retry = () => {
    if (waiting.isError) void waiting.refetch();
    if (lines.isError) void lines.refetch();
    if (stations.isError) void stations.refetch();
  };

  return (
    <div className="flex w-full flex-col gap-6">
      <h1 className="text-2xl font-medium tracking-tight">Review</h1>
      {projectFilter.projectsFailed ? (
        <ProjectsLoadError onRetry={projectFilter.retryProjects} />
      ) : null}
      {projectFilter.unknown ? (
        <UnknownProjectNotice onShowAll={projectFilter.showAll} />
      ) : null}
      {projectFilter.showMenu ? (
        <ProjectFilterMenu
          value={projectFilter.value}
          projects={projectFilter.projects}
          onChange={projectFilter.select}
        />
      ) : null}
      {projectFilter.ready && !projectFilter.unknown && loadFailed ? (
        <div className="flex flex-col items-start gap-3">
          <p role="alert" className="text-sm text-destructive">
            {loadFailure}
          </p>
          <Button type="button" variant="outline" onClick={retry}>
            Retry
          </Button>
        </div>
      ) : null}
      {ready && chosenItems.length > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-sm text-muted-foreground">
            {waitingCountLine(chosenItems.length)}
          </p>
          <Button
            type="button"
            onClick={() =>
              void review?.startReview(groups, projectFilter.value)
            }
          >
            {`Review all ${chosenItems.length}`}
          </Button>
        </div>
      ) : null}
      {ready && chosenItems.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          Nothing waits for a decision.
        </p>
      ) : null}
      {showOtherProjects ? (
        <p className="text-sm text-muted-foreground">
          {otherProjectsLine(otherCount)}
        </p>
      ) : null}
      {showLineHeadings
        ? lineGroups.map((lineGroup) => {
            const stationsForLine = lineGroup.stations.map((group) => (
              <ReviewStation
                key={group.station.id}
                headingId={`review-station-${group.station.id}`}
                headingLevel={lineGroup.id === notOnALineId ? 2 : 3}
                name={group.station.name}
                items={group.items}
                onReview={() =>
                  void review?.startReview(
                    groups,
                    projectFilter.value,
                    group.station.id,
                  )
                }
              />
            ));
            if (lineGroup.id === notOnALineId) {
              return <Fragment key={lineGroup.id}>{stationsForLine}</Fragment>;
            }
            const headingId = `review-line-${lineGroup.id}`;
            return (
              <section
                key={lineGroup.id}
                aria-labelledby={headingId}
                className="flex flex-col gap-6"
              >
                <h2
                  id={headingId}
                  className="font-mono text-xs tracking-[0.16em] text-muted-foreground uppercase"
                >
                  {lineGroup.name}
                </h2>
                {stationsForLine}
              </section>
            );
          })
        : groups.map((group) => (
            <ReviewStation
              key={group.station.id}
              headingId={`review-station-${group.station.id}`}
              name={group.station.name}
              items={group.items}
              onReview={() =>
                void review?.startReview(
                  groups,
                  projectFilter.value,
                  group.station.id,
                )
              }
            />
          ))}
    </div>
  );
}
