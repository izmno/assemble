import { createFileRoute, Link } from "@tanstack/react-router";
import { itemNumberText } from "@/components/item-number";
import { ItemSearch } from "@/components/item-search";
import {
  ProjectFilterMenu,
  ProjectsLoadError,
  UnknownProjectNotice,
} from "@/components/project-filter";
import { StatusChip, statusOptions } from "@/components/status-chip";
import { Button } from "@/components/ui/button";
import { useItemPages } from "@/lib/api/items";
import { useLines } from "@/lib/api/lines";
import { useAllStations } from "@/lib/api/stations";
import type { Item, Line, Station } from "@/lib/api/types";
import { listStationLabel } from "@/lib/item-line";
import { displayedProjectName, useProjectCatalog } from "@/lib/item-project";
import {
  type ItemSearchParams,
  parseItemSearch,
  parseStatuses,
} from "@/lib/item-search";
import { formatRelativeTime } from "@/lib/relative-time";
import { compareStationsAcrossLines } from "@/lib/station-label";
import { useProjectFilter } from "@/lib/use-project-filter";

export const Route = createFileRoute("/_authenticated/items/")({
  staticData: { title: "Items" },
  // The page filters by one status at a time, so only the first is kept.
  validateSearch: (search: Record<string, unknown>): ItemSearchParams => ({
    ...parseItemSearch(search),
    status: parseStatuses(search.status)[0],
  }),
  component: ItemsPage,
});

const selectClass =
  "h-8 max-w-full min-w-0 rounded-lg border border-input bg-transparent px-2 text-sm focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none dark:bg-input/30";

function stationName(item: Item, stations: Station[], lines: Line[]): string {
  if (item.stationId == null) return "Inbox";
  const station = stations.find((row) => row.id === item.stationId);
  return station ? listStationLabel(station, lines) : "";
}

function FilterSelect({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: { value: string; label: string }[];
  onChange: (value: string | undefined) => void;
}) {
  return (
    <label className="flex min-w-0 max-w-full items-center gap-2 text-sm">
      {label}
      <select
        className={selectClass}
        value={value}
        onChange={(event) => onChange(event.currentTarget.value || undefined)}
      >
        <option value="">All</option>
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
    </label>
  );
}

function ItemsPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const projectFilter = useProjectFilter(search, navigate);
  const pages = useItemPages(
    {
      q: search.q,
      status: search.status,
      stationId: search.stationId,
      ...(projectFilter.apiProjectId
        ? { projectId: projectFilter.apiProjectId }
        : {}),
    },
    { enabled: projectFilter.ready && !projectFilter.unknown },
  );
  const stations = useAllStations();
  const linesQuery = useLines();
  const catalog = useProjectCatalog();
  const lineRows = linesQuery.data?.lines ?? [];
  const stationRows = stations.isSuccess
    ? [...stations.data.stations].sort((a, b) =>
        compareStationsAcrossLines(a, b, lineRows),
      )
    : [];
  const rows =
    projectFilter.unknown ||
    !projectFilter.ready ||
    (projectFilter.apiProjectId && pages.isPlaceholderData)
      ? []
      : (pages.data?.pages.flatMap((page) => page.items) ?? []);
  const update = (patch: ItemSearchParams) =>
    navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true });

  return (
    <div className="flex w-full flex-col gap-6">
      <h1 className="text-2xl font-medium tracking-tight">Items</h1>
      {projectFilter.projectsFailed ? (
        <ProjectsLoadError onRetry={projectFilter.retryProjects} />
      ) : null}
      {projectFilter.unknown ? (
        <UnknownProjectNotice onShowAll={projectFilter.showAll} />
      ) : null}
      <div className="flex flex-wrap items-center gap-4">
        <ItemSearch
          value={search.q ?? ""}
          onSearch={(q) => update({ q: q || undefined })}
        />
        {projectFilter.showMenu ? (
          <ProjectFilterMenu
            value={projectFilter.value}
            projects={projectFilter.projects}
            onChange={projectFilter.select}
          />
        ) : null}
        <FilterSelect
          label="Station"
          value={search.stationId ?? ""}
          options={[
            { value: "inbox", label: "Inbox" },
            ...stationRows.map((row) => ({
              value: row.id,
              label: listStationLabel(row, lineRows),
            })),
          ]}
          onChange={(stationId) => update({ stationId })}
        />
        <FilterSelect
          label="Status"
          value={search.status ?? ""}
          options={statusOptions}
          onChange={(status) => update({ status })}
        />
      </div>
      {pages.isError && !projectFilter.unknown ? (
        <p role="alert" className="text-sm text-destructive">
          {pages.error instanceof Error
            ? pages.error.message
            : "Could not load items."}
        </p>
      ) : null}
      {pages.isSuccess &&
      rows.length === 0 &&
      !projectFilter.unknown &&
      projectFilter.ready ? (
        <p className="text-sm text-muted-foreground">No items match</p>
      ) : null}
      {rows.length > 0 ? (
        <div className="overflow-x-auto rounded-xl ring-1 ring-foreground/10">
          <table className="w-full text-left text-sm">
            <thead className="bg-muted/50 text-muted-foreground">
              <tr>
                <th scope="col" className="px-3 py-2 font-medium">
                  #
                </th>
                <th scope="col" className="px-3 py-2 font-medium">
                  Title
                </th>
                {catalog.exists ? (
                  <th scope="col" className="px-3 py-2 font-medium">
                    Project
                  </th>
                ) : null}
                <th scope="col" className="px-3 py-2 font-medium">
                  Station
                </th>
                <th scope="col" className="px-3 py-2 font-medium">
                  Status
                </th>
                <th scope="col" className="px-3 py-2 font-medium">
                  Changed
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((item) => (
                <tr key={item.id} className="border-t">
                  <td className="px-3 py-2 text-muted-foreground">
                    {itemNumberText(item.number)}
                  </td>
                  <td className="px-3 py-2">
                    <Link
                      to="/items/$itemId"
                      params={{ itemId: item.id }}
                      className="font-medium break-words underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                    >
                      {item.title}
                    </Link>
                  </td>
                  {catalog.exists ? (
                    <td className="px-3 py-2">
                      {displayedProjectName(item, catalog.projects) ??
                        "No project"}
                    </td>
                  ) : null}
                  <td className="px-3 py-2 break-words [overflow-wrap:anywhere]">
                    {stationName(item, stationRows, lineRows)}
                  </td>
                  <td className="px-3 py-2">
                    <StatusChip status={item.status} />
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap text-muted-foreground">
                    {formatRelativeTime(item.statusChangedAt ?? item.createdAt)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
      {pages.hasNextPage &&
      !pages.isPlaceholderData &&
      !projectFilter.unknown ? (
        <Button
          type="button"
          variant="outline"
          className="w-fit"
          disabled={pages.isFetchingNextPage}
          onClick={() => void pages.fetchNextPage()}
        >
          Load more
        </Button>
      ) : null}
    </div>
  );
}
