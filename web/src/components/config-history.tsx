import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { useConfigHistory, useConfigRevision } from "@/lib/api/stations";
import type { ConfigRevision, StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

const sectionLabels: Record<string, string> = {
  guidelines: "Guidelines",
  builder: "Builder",
  inspector: "Inspector",
  sendBack: "Send-back",
};

const sendBackLabels: Record<StationConfig["sendBack"], string> = {
  any_earlier: "Any earlier station",
  previous_only: "Previous station only",
  none: "No send-back",
};

export function ConfigHistory({
  stationId,
  busy,
  onLoad,
}: {
  stationId: string;
  busy: boolean;
  onLoad: (config: StationConfig) => void;
}) {
  const history = useConfigHistory(stationId);
  const [viewing, setViewing] = useState<number | null>(null);
  const returnTo = useRef<number | null>(null);

  useEffect(() => {
    if (viewing !== null) return;
    const revision = returnTo.current;
    if (revision === null) return;
    returnTo.current = null;
    document.getElementById(`view-revision-${revision}`)?.focus();
  }, [viewing]);

  if (viewing !== null) {
    const entry = history.data?.revisions.find(
      (item) => item.revision === viewing,
    );
    return (
      <RevisionView
        stationId={stationId}
        revision={viewing}
        entry={entry}
        busy={busy}
        onBack={() => {
          returnTo.current = viewing;
          setViewing(null);
        }}
        onLoad={onLoad}
      />
    );
  }

  if (history.isPending) {
    return (
      <p role="status" className="px-4 py-4 text-sm text-muted-foreground">
        Loading history…
      </p>
    );
  }

  if (history.isError) {
    return (
      <div className="px-4 py-4">
        <HistoryAlert
          message="The server cannot be reached."
          onRetry={() => void history.refetch()}
        />
      </div>
    );
  }

  const revisions = history.data?.revisions ?? [];
  if (revisions.length === 0) {
    return (
      <p className="px-4 py-4 text-sm text-muted-foreground">
        No changes saved yet.
      </p>
    );
  }

  return (
    <ol
      aria-label="Configuration revisions"
      className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-4"
    >
      {revisions.map((revision) => (
        <li
          key={revision.revision}
          className="flex items-start justify-between gap-3 text-sm"
        >
          <div className="min-w-0">
            <p>
              <span className="font-medium">r{revision.revision}</span>{" "}
              {revision.savedBy ?? "Unknown user"}{" "}
              {formatLastSaved(revision.savedAt)}
              {revision.revision === 1 ? " (first)" : ""}
            </p>
            <p className="text-muted-foreground">
              {changedSummary(revision.changed)}
            </p>
          </div>
          <Button
            type="button"
            id={`view-revision-${revision.revision}`}
            variant="outline"
            aria-label={`View revision ${revision.revision}`}
            onClick={() => setViewing(revision.revision)}
          >
            View
          </Button>
        </li>
      ))}
    </ol>
  );
}

function RevisionView({
  stationId,
  revision,
  entry,
  busy,
  onBack,
  onLoad,
}: {
  stationId: string;
  revision: number;
  entry: ConfigRevision | undefined;
  busy: boolean;
  onBack: () => void;
  onLoad: (config: StationConfig) => void;
}) {
  const query = useConfigRevision(stationId, revision);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const data = query.data;
  const missing = query.error instanceof ApiError && query.error.status === 404;
  const changed = new Set(entry?.changed ?? []);

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-1 flex-col gap-4 overflow-y-auto px-4 py-4">
        {query.isError ? null : (
          <div>
            <Button type="button" variant="outline" onClick={onBack}>
              Back to history
            </Button>
          </div>
        )}
        <h3
          ref={headingRef}
          tabIndex={-1}
          className="text-base font-medium outline-none"
        >
          Revision {revision}
        </h3>
        {query.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            Loading revision…
          </p>
        ) : null}
        {query.isError ? (
          <HistoryAlert
            message={
              missing
                ? "This revision is no longer available."
                : "The server cannot be reached."
            }
            onRetry={missing ? undefined : () => void query.refetch()}
            onBack={onBack}
          />
        ) : null}
        {data ? (
          <>
            <p className="text-sm text-muted-foreground">{savedLine(entry)}</p>
            <Section heading="Guidelines" changed={changed.has("guidelines")}>
              <ReadText value={data.guidelines} />
            </Section>
            <Section heading="Builder agent" changed={changed.has("builder")}>
              <ReadText value={data.builder.instructions} />
            </Section>
            <Section
              heading="Inspector agent"
              changed={changed.has("inspector")}
            >
              <p className="text-sm">
                {data.inspector.enabled
                  ? "Inspection is on"
                  : "Inspection is off"}
              </p>
              <ReadText value={data.inspector.instructions} />
              <p className="text-sm">
                {data.inspector.blocksApproval
                  ? "Findings block approval"
                  : "Findings inform only"}
              </p>
            </Section>
            <Section heading="Send-back" changed={changed.has("sendBack")}>
              <p className="text-sm">{sendBackLabels[data.sendBack]}</p>
            </Section>
          </>
        ) : null}
      </div>
      {data ? (
        <div className="border-t px-4 py-3">
          <Button type="button" disabled={busy} onClick={() => onLoad(data)}>
            Load into form
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function Section({
  heading,
  changed,
  children,
}: {
  heading: string;
  changed: boolean;
  children: ReactNode;
}) {
  const headingId = useId();
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        <h4 id={headingId} className="text-sm font-medium">
          {heading}
        </h4>
        {changed ? (
          <span className="inline-flex w-fit items-center rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground">
            Changed
          </span>
        ) : null}
      </div>
      {children}
    </section>
  );
}

function ReadText({ value }: { value: string }) {
  if (value === "") {
    return (
      <p className="text-sm whitespace-pre-wrap text-muted-foreground">
        (empty)
      </p>
    );
  }
  return <p className="text-sm whitespace-pre-wrap">{value}</p>;
}

function HistoryAlert({
  message,
  onRetry,
  onBack,
}: {
  message: string;
  onRetry?: () => void;
  onBack?: () => void;
}) {
  return (
    <div role="alert" className="flex flex-col gap-2 text-sm">
      <p>{message}</p>
      <div className="flex gap-2">
        {onRetry ? (
          <Button type="button" variant="outline" onClick={onRetry}>
            Retry
          </Button>
        ) : null}
        {onBack ? (
          <Button type="button" variant="outline" onClick={onBack}>
            Back to history
          </Button>
        ) : null}
      </div>
    </div>
  );
}

function changedSummary(changed: string[]): string {
  const labels = changed.flatMap((name) => {
    const label = sectionLabels[name];
    return label ? [label] : [];
  });
  if (labels.length === 0) return "No section changes";
  return labels.join(", ");
}

function savedLine(entry: ConfigRevision | undefined): string {
  const name = entry?.savedBy ?? "an unknown user";
  if (!entry) return `Saved by ${name}`;
  return `Saved by ${name}, ${formatLastSaved(entry.savedAt)}`;
}
