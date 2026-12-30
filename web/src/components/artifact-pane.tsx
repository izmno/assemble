import { cn } from "cn";
import { type ReactNode, useId, useState } from "react";
import { ExactTime } from "@/components/exact-time";
import {
  HtmlPageView,
  htmlDocument,
  isShortenedMarkdown,
  pdfDocument,
  ShortenedDocumentNotice,
  storedDocument,
} from "@/components/html-page-view";
import {
  InspectorPanel,
  useInspectorReview,
} from "@/components/inspector-panel";
import { versionState } from "@/components/lineage-strip";
import { MarkdownView } from "@/components/markdown-view";
import { PdfPageView } from "@/components/pdf-page-view";
import {
  artifactSubmitReason,
  SubmitArtifactDialog,
} from "@/components/submit-artifact-dialog";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useArtifact, useArtifacts } from "@/lib/api/artifacts";
import {
  outdatedSendBack,
  outdatedSendBackLabel,
  useItemSendBacks,
} from "@/lib/api/send-backs";
import type { Artifact, ArtifactSummary, Item } from "@/lib/api/types";
import { formatDayMonth } from "@/lib/format";
import { useItemStations } from "@/lib/item-line";
import { formatRelativeTime } from "@/lib/relative-time";
import { useWideScreen } from "@/lib/use-wide-screen";
import { documentHeaderAttribution } from "@/lib/version-attribution";

function byNewest(a: ArtifactSummary, b: ArtifactSummary) {
  if (a.createdAt === b.createdAt) return b.version - a.version;
  return a.createdAt < b.createdAt ? 1 : -1;
}

function canTakeFromInbox(item: Item): boolean {
  return (
    item.stationId == null &&
    (item.status == null || item.status === "in_progress")
  );
}

function emptyArtifactAction(
  item: Item,
  taking: boolean,
  pending: boolean,
  firstName: string | undefined,
) {
  if (taking && pending) return null;
  if (taking && firstName) {
    return (
      <SubmitArtifactDialog
        item={item}
        hasVersion={false}
        allowInbox
        buttonLabel={`Write the ${firstName} artifact`}
      />
    );
  }
  return <SubmitArtifactDialog item={item} hasVersion={false} />;
}

function versionOptionLabel(row: ArtifactSummary, item: Item): string {
  return `v${row.version} ${versionState(row, item)}`;
}

function SubmittedStamp({
  createdBy,
  createdAt,
  agent,
}: {
  createdBy: string;
  createdAt: string;
  agent?: Artifact["agent"];
}) {
  const tipId = useId();
  const [open, setOpen] = useState(false);
  const attribution = documentHeaderAttribution(agent, createdBy);
  return (
    <span className="relative inline-flex min-w-0 max-w-full flex-wrap items-center gap-2">
      <button
        type="button"
        aria-describedby={attribution ? undefined : tipId}
        className="rounded-sm text-sm text-muted-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onMouseEnter={() => setOpen(true)}
        onMouseLeave={() => setOpen(false)}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
      >
        {`Submitted ${formatRelativeTime(createdAt)}`}
      </button>
      {attribution ? (
        <span className="min-w-0 max-w-full break-words text-sm text-foreground">
          {attribution}
        </span>
      ) : open ? (
        <span id={tipId} className="text-sm text-foreground">
          {createdBy}
        </span>
      ) : (
        <span id={tipId} className="sr-only">
          {createdBy}
        </span>
      )}
    </span>
  );
}

function DocumentMenu({ item }: { item: Item }) {
  const [open, setOpen] = useState(false);
  const reason = artifactSubmitReason(item, false);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Document actions"
          >
            <span aria-hidden="true">…</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-44">
          <DropdownMenuItem
            disabled={reason !== null}
            title={reason ?? undefined}
            onSelect={() => setOpen(true)}
          >
            Submit new version
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <SubmitArtifactDialog
        item={item}
        hasVersion
        hideTrigger
        open={open}
        onOpenChange={setOpen}
      />
    </>
  );
}

function DocumentPane({
  wide,
  children,
}: {
  wide: boolean;
  children: ReactNode;
}) {
  return (
    <section
      data-slot="document-pane"
      aria-label="Document"
      tabIndex={wide ? 0 : undefined}
      style={wide ? { overflowY: "auto" } : undefined}
      className={cn(
        "flex min-w-0 flex-col gap-4 rounded-xl border border-border bg-card p-4 text-card-foreground",
        wide && "min-h-[400px] min-w-0 flex-1 overflow-y-auto",
      )}
    >
      {children}
    </section>
  );
}

function paneShell(wide: boolean) {
  return cn("flex min-h-0 min-w-0 flex-col gap-3", wide && "h-full");
}

export function ArtifactPane({
  item,
  stationId,
  requestedVersion,
  onVersionChange,
  onBackToStation,
}: {
  item: Item;
  stationId: string | null;
  requestedVersion: number | null;
  onVersionChange: (version: number | null) => void;
  onBackToStation: () => void;
}) {
  const wide = useWideScreen();
  const list = useArtifacts(item.id);
  const hasOutdated = (list.data?.artifacts ?? []).some(
    (row) => row.status === "outdated",
  );
  const sendBacks = useItemSendBacks(item.id, list.isSuccess && hasOutdated);
  const stations = useItemStations(item);
  const versions = (list.data?.artifacts ?? [])
    .filter((row) => row.stationId === stationId)
    .sort(byNewest);
  const current =
    versions.find((row) => row.status === "current") ?? versions[0] ?? null;
  const review = useInspectorReview(item, current?.version ?? null);
  const currentVersion = current?.version ?? null;
  const viewingCurrent = stationId === (item.stationId ?? null);
  const [picked, setPicked] = useState<number | null>(requestedVersion);
  const [stamp, setStamp] = useState({
    stationId,
    requestedVersion,
    currentVersion,
  });
  let selection = picked;
  if (
    stamp.stationId !== stationId ||
    stamp.requestedVersion !== requestedVersion
  ) {
    setStamp({ stationId, requestedVersion, currentVersion });
    setPicked(requestedVersion);
    selection = requestedVersion;
  } else if (stamp.currentVersion !== currentVersion) {
    setStamp({ stationId, requestedVersion, currentVersion });
    setPicked(null);
    selection = null;
  }
  const shown =
    versions.find((row) => row.version === selection) ?? current ?? null;
  const versionId = useId();
  const artifact = useArtifact(
    item.id,
    shown && stationId ? stationId : null,
    shown?.version ?? null,
  );
  const stationName =
    stationId == null
      ? "Inbox"
      : (stations.allStations.find((station) => station.id === stationId)
          ?.name ?? "this station");

  function pick(version: number | null) {
    setPicked(version);
    onVersionChange(version);
  }

  const inspectorVisible = viewingCurrent && review.waiting;
  const panel = inspectorVisible ? (
    <InspectorPanel review={review} showFindings={false} />
  ) : null;
  const backToStation = viewingCurrent ? null : (
    <Button type="button" variant="outline" onClick={onBackToStation}>
      Back to current station
    </Button>
  );

  if (list.isPending) {
    return (
      <section aria-label="Artifact" className={paneShell(wide)}>
        <DocumentPane wide={wide}>
          {panel}
          <p role="status" className="text-sm text-muted-foreground">
            Loading artifact…
          </p>
        </DocumentPane>
      </section>
    );
  }

  if (list.isError || artifact.isError) {
    return (
      <section aria-label="Artifact" className={paneShell(wide)}>
        {backToStation ? (
          <div
            data-slot="version-row"
            className="flex min-w-0 flex-wrap items-center gap-2"
          >
            <p className="min-w-0 text-sm font-medium break-words [overflow-wrap:anywhere]">
              {stationName}
            </p>
            {backToStation}
          </div>
        ) : null}
        <DocumentPane wide={wide}>
          {panel}
          <ArtifactError
            onRetry={() => {
              if (list.isError) void list.refetch();
              if (artifact.isError) void artifact.refetch();
            }}
          />
        </DocumentPane>
      </section>
    );
  }

  if (!viewingCurrent && versions.length === 0) {
    return (
      <section aria-label="Artifact" className={paneShell(wide)}>
        <div
          data-slot="version-row"
          className="flex min-w-0 flex-wrap items-center gap-2"
        >
          <p className="min-w-0 text-sm font-medium break-words [overflow-wrap:anywhere]">
            {stationName}
          </p>
          {backToStation}
        </div>
        <DocumentPane wide={wide}>
          <p className="text-sm text-muted-foreground break-words [overflow-wrap:anywhere]">
            {`No artifact at ${stationName}.`}
          </p>
        </DocumentPane>
      </section>
    );
  }

  if (!item.stationId || versions.length === 0 || !shown) {
    const inbox = item.stationId == null;
    const taking = canTakeFromInbox(item);
    const line = stations.stationsReady ? stations.lineStations : null;
    const first = line?.[0];
    const emptyLine = taking && line !== null && first == null;
    return (
      <section aria-label="Artifact" className={paneShell(wide)}>
        <DocumentPane wide={wide}>
          {panel}
          <p className="text-sm text-muted-foreground">
            {inbox
              ? "No artifact yet. This item is in the Inbox."
              : "No artifact yet. The builder of this station has not submitted one."}
          </p>
          {emptyLine ? (
            <p className="text-sm text-muted-foreground">
              Add a station on the Line first.
            </p>
          ) : null}
          {emptyArtifactAction(
            item,
            taking,
            stations.stationsQuery.isPending,
            first?.name,
          )}
        </DocumentPane>
      </section>
    );
  }

  const history =
    shown.status === "outdated" && sendBacks.isSuccess && stations.stationsReady
      ? {
          rows: sendBacks.data.sendBacks,
          stations: stations.lineStations,
        }
      : null;
  const found = history
    ? outdatedSendBack(history.rows, history.stations, shown)
    : null;
  const phrase = history
    ? outdatedSendBackLabel(history.rows, history.stations, shown)
    : null;
  const day = found ? formatDayMonth(found.at) : null;
  const onCurrent = shown.version === current?.version;
  const outdated = shown.status === "outdated";
  const html = htmlDocument(shown);
  const pdf = pdfDocument(shown);
  const stored = storedDocument(shown);
  const framed = html ?? pdf;

  return (
    <section aria-label="Artifact" className={paneShell(wide)}>
      <div
        data-slot="version-row"
        className="flex min-w-0 flex-wrap items-center gap-2"
      >
        <p className="min-w-0 text-sm font-medium break-words [overflow-wrap:anywhere]">
          {stationName}
        </p>
        <div className="flex items-center gap-2 text-sm">
          <label htmlFor={versionId} className="sr-only">
            Version
          </label>
          <select
            id={versionId}
            className="h-8 rounded-lg border border-input bg-transparent px-2 text-sm"
            value={String(shown.version)}
            onChange={(event) => {
              const version = Number(event.target.value);
              pick(version === current?.version ? null : version);
            }}
          >
            {versions.map((row) => (
              <option key={row.version} value={row.version}>
                {versionOptionLabel(row, item)}
              </option>
            ))}
          </select>
        </div>
        {artifact.data ? (
          <SubmittedStamp
            createdBy={artifact.data.createdBy}
            createdAt={artifact.data.createdAt}
            agent={artifact.data.agent}
          />
        ) : null}
        {outdated ? (
          <span className="inline-flex w-fit items-center rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
            Outdated
          </span>
        ) : null}
        {phrase && found && day ? (
          <span className="text-sm text-muted-foreground">
            {phrase.slice(0, -day.length)}
            <ExactTime value={found.at} />
          </span>
        ) : null}
        {onCurrent ? null : (
          <Button type="button" variant="outline" onClick={() => pick(null)}>
            Back to current
          </Button>
        )}
        {backToStation}
        {viewingCurrent ? <DocumentMenu item={item} /> : null}
      </div>
      {artifact.data?.note != null ? (
        <p className="text-sm">"{artifact.data.note}"</p>
      ) : null}
      <DocumentPane
        key={`${stationId ?? "inbox"}-${shown.version}`}
        wide={wide}
      >
        {panel && framed && wide ? (
          <section
            data-slot="html-inspector"
            aria-label="Inspector"
            tabIndex={wide ? 0 : undefined}
            className="max-h-[30%] min-h-0 shrink-0 overflow-y-auto focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            {panel}
          </section>
        ) : (
          panel
        )}
        {artifact.isLoading ? (
          <p role="status" className="text-sm text-muted-foreground">
            Loading artifact…
          </p>
        ) : artifact.data && html ? (
          <HtmlPageView
            document={html}
            content={artifact.data.content}
            wide={wide}
          />
        ) : artifact.data && pdf ? (
          <PdfPageView
            document={pdf}
            content={artifact.data.content}
            wide={wide}
          />
        ) : artifact.data ? (
          <>
            {stored && isShortenedMarkdown(shown, artifact.data.content) ? (
              <ShortenedDocumentNotice document={stored} />
            ) : null}
            <MarkdownView source={artifact.data.content} document />
          </>
        ) : null}
      </DocumentPane>
    </section>
  );
}

function ArtifactError({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="flex flex-col gap-3">
      <p role="alert" className="text-sm text-destructive">
        Could not load the artifact.
      </p>
      <Button type="button" variant="outline" onClick={onRetry}>
        Retry
      </Button>
    </div>
  );
}
