import { useId, useState } from "react";
import { DecisionBar } from "@/components/decision-bar";
import {
  InspectorPanel,
  useInspectorReview,
} from "@/components/inspector-panel";
import { SubmitArtifactDialog } from "@/components/submit-artifact-dialog";
import { Button } from "@/components/ui/button";
import { useArtifact, useArtifacts } from "@/lib/api/artifacts";
import { outdatedSendBackLabel, useItemSendBacks } from "@/lib/api/send-backs";
import { useStations } from "@/lib/api/stations";
import type { ArtifactSummary, Item } from "@/lib/api/types";
import { Markdown } from "@/lib/markdown";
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

export function ArtifactPane({ item }: { item: Item }) {
  const list = useArtifacts(item.id);
  const hasOutdated = (list.data?.artifacts ?? []).some(
    (row) => row.status === "outdated",
  );
  const sendBacks = useItemSendBacks(item.id, list.isSuccess && hasOutdated);
  const stations = useStations();
  const versions = (list.data?.artifacts ?? [])
    .filter((row) => row.stationId === item.stationId)
    .sort(byNewest);
  const current =
    versions.find((row) => row.status === "current") ?? versions[0] ?? null;
  const review = useInspectorReview(item, current?.version ?? null);
  const currentVersion = current?.version ?? null;
  const [picked, setPicked] = useState<number | null>(null);
  const [tracked, setTracked] = useState<number | null>(currentVersion);
  let selection = picked;
  if (tracked !== currentVersion) {
    setTracked(currentVersion);
    setPicked(null);
    selection = null;
  }
  const shown =
    versions.find((row) => row.version === selection) ?? current ?? null;
  const versionId = useId();
  const artifact = useArtifact(
    item.id,
    shown && item.stationId ? item.stationId : null,
    shown?.version ?? null,
  );

  const panel = <InspectorPanel review={review} />;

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
      </div>
    );
  }

  if (!item.stationId || versions.length === 0 || !shown) {
    const inbox = item.stationId == null;
    return (
      <section aria-label="Artifact" className="flex flex-col gap-3">
        {panel}
        <p className="text-sm text-muted-foreground">
          {inbox
            ? "No artifact yet. This item is in the Inbox."
            : "No artifact yet. The builder of this station has not submitted one."}
        </p>
        <SubmitArtifactDialog item={item} hasVersion={false} />
      </section>
    );
  }

  const badge = badgeFor(shown.status);
  const outdatedText =
    shown.status === "outdated" && sendBacks.isSuccess && stations.isSuccess
      ? outdatedSendBackLabel(
          sendBacks.data.sendBacks,
          stations.data.stations,
          shown,
        )
      : null;
  const onCurrent = shown.version === current?.version;

  return (
    <section aria-label="Artifact" className="flex min-w-0 flex-col gap-4">
      {panel}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-lg font-medium tracking-tight">
            {badge
              ? `Artifact v${shown.version}`
              : `Artifact v${shown.version} (current)`}
          </h2>
          {badge ? (
            <span className="inline-flex w-fit items-center rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
              {badge}
            </span>
          ) : null}
          {outdatedText ? (
            <span className="text-sm text-muted-foreground">
              {outdatedText}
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
                setPicked(version === current?.version ? null : version);
              }}
            >
              {versions.map((row) => (
                <option key={row.version} value={row.version}>
                  {`v${row.version}`}
                </option>
              ))}
            </select>
          </div>
          <SubmitArtifactDialog item={item} hasVersion />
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
          <Markdown source={artifact.data.content} />
          {onCurrent ? null : (
            <Button
              type="button"
              variant="outline"
              onClick={() => setPicked(null)}
            >
              Back to current
            </Button>
          )}
        </div>
      ) : null}
      <DecisionBar
        item={item}
        blocking={review.blocking}
        findingsPrefill={review.prefill}
      />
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
