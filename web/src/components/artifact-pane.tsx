import { useId, useState } from "react";
import { DecisionBar } from "@/components/decision-bar";
import { ExactTime } from "@/components/exact-time";
import {
  InspectorPanel,
  useInspectorReview,
} from "@/components/inspector-panel";
import { versionState } from "@/components/lineage-strip";
import { MarkdownView } from "@/components/markdown-view";
import { SubmitArtifactDialog } from "@/components/submit-artifact-dialog";
import { Button } from "@/components/ui/button";
import { useArtifact, useArtifacts } from "@/lib/api/artifacts";
import {
  outdatedSendBack,
  outdatedSendBackLabel,
  useItemSendBacks,
} from "@/lib/api/send-backs";
import { useStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item } from "@/lib/api/types";
import { formatDayMonth } from "@/lib/format";
import { formatRelativeTime } from "@/lib/relative-time";

function byNewest(a: ArtifactSummary, b: ArtifactSummary) {
  if (a.createdAt === b.createdAt) return b.version - a.version;
  return a.createdAt < b.createdAt ? 1 : -1;
}

function badgeFor(status: string): "Outdated" | "Superseded" | null {
  if (status === "current") return null;
  if (status === "outdated") return "Outdated";
  return "Superseded";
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
  const list = useArtifacts(item.id);
  const hasOutdated = (list.data?.artifacts ?? []).some(
    (row) => row.status === "outdated",
  );
  const sendBacks = useItemSendBacks(item.id, list.isSuccess && hasOutdated);
  const stations = useStations();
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
      : (stations.data?.stations.find((station) => station.id === stationId)
          ?.name ?? "this station");

  function pick(version: number | null) {
    setPicked(version);
    onVersionChange(version);
  }

  const panel = viewingCurrent ? <InspectorPanel review={review} /> : null;
  const backToStation = viewingCurrent ? null : (
    <Button type="button" variant="outline" onClick={onBackToStation}>
      Back to current station
    </Button>
  );

  if (list.isPending) {
    return (
      <section aria-label="Artifact" className="flex flex-col gap-4">
        {panel}
        <p role="status" className="text-sm text-muted-foreground">
          Loading artifact…
        </p>
      </section>
    );
  }

  if (list.isError || artifact.isError) {
    return (
      <div className="flex flex-col gap-4">
        {panel}
        <ArtifactError
          onRetry={() => {
            if (list.isError) void list.refetch();
            if (artifact.isError) void artifact.refetch();
          }}
        />
        {backToStation}
      </div>
    );
  }

  if (!viewingCurrent && versions.length === 0) {
    return (
      <section aria-label="Artifact" className="flex flex-col gap-3">
        <p className="text-sm text-muted-foreground">
          {`No artifact at ${stationName}.`}
        </p>
        {backToStation}
      </section>
    );
  }

  if (!item.stationId || versions.length === 0 || !shown) {
    const inbox = item.stationId == null;
    const taking = canTakeFromInbox(item);
    const line = stations.isSuccess ? stations.data.stations : null;
    const first = line?.[0];
    const emptyLine = taking && line !== null && first == null;
    return (
      <section aria-label="Artifact" className="flex flex-col gap-3">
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
        {emptyArtifactAction(item, taking, stations.isPending, first?.name)}
      </section>
    );
  }

  const badge = badgeFor(shown.status);
  const heading = viewingCurrent
    ? badge
      ? `Artifact v${shown.version}`
      : `Artifact v${shown.version} (current)`
    : `Artifact - ${stationName} v${shown.version} (${versionState(shown, item)})`;
  const history =
    shown.status === "outdated" && sendBacks.isSuccess && stations.isSuccess
      ? {
          rows: sendBacks.data.sendBacks,
          stations: stations.data.stations,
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

  return (
    <section aria-label="Artifact" className="flex min-w-0 flex-col gap-4">
      {panel}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-lg font-medium tracking-tight">{heading}</h2>
          {badge ? (
            <span className="inline-flex w-fit items-center rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
              {badge}
            </span>
          ) : null}
          {phrase && found && day ? (
            <span className="text-sm text-muted-foreground">
              {phrase.slice(0, -day.length)}
              <ExactTime value={found.at} />
            </span>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-2 text-sm">
            <label htmlFor={versionId}>Version</label>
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
                  {`v${row.version}`}
                </option>
              ))}
            </select>
          </div>
          {viewingCurrent ? (
            <SubmitArtifactDialog item={item} hasVersion />
          ) : (
            backToStation
          )}
        </div>
      </div>
      {artifact.isLoading ? (
        <p role="status" className="text-sm text-muted-foreground">
          Loading artifact…
        </p>
      ) : artifact.data ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-muted-foreground">
            Submitted by {artifact.data.createdBy} -{" "}
            {formatRelativeTime(artifact.data.createdAt)}
          </p>
          {artifact.data.note != null ? (
            <p className="text-sm">"{artifact.data.note}"</p>
          ) : null}
          <MarkdownView source={artifact.data.content} />
          {onCurrent ? null : (
            <Button type="button" variant="outline" onClick={() => pick(null)}>
              Back to current
            </Button>
          )}
        </div>
      ) : null}
      {viewingCurrent ? (
        <DecisionBar
          item={item}
          blocking={review.blocking}
          findingsPrefill={review.prefill}
        />
      ) : null}
    </section>
  );
}

function ArtifactError({ onRetry }: { onRetry: () => void }) {
  return (
    <section aria-label="Artifact" className="flex flex-col gap-3">
      <p role="alert" className="text-sm text-destructive">
        Could not load the artifact.
      </p>
      <Button type="button" variant="outline" onClick={onRetry}>
        Retry
      </Button>
    </section>
  );
}
