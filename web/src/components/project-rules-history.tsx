import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import {
  projectRulesHistoryQueryOptions,
  projectRulesRevisionQueryOptions,
} from "@/lib/api/projects";
import type { ProjectRulesRevision } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

function errorMessage(error: unknown, fallback: string): string {
  if (error instanceof ApiError && error.message) return error.message;
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

function savedLine(entry: ProjectRulesRevision | undefined): string {
  const name = entry?.savedBy ?? "Unknown user";
  if (!entry) return name;
  return `${name}, ${formatLastSaved(entry.savedAt)}`;
}

export function ProjectRulesHistory({
  projectId,
  onLoad,
}: {
  projectId: string;
  onLoad: (rules: string) => void;
}) {
  const history = useQuery({
    ...projectRulesHistoryQueryOptions(projectId),
    enabled: projectId !== "",
  });
  const [viewing, setViewing] = useState<number | null>(null);
  const returnTo = useRef<number | null>(null);

  useEffect(() => {
    if (viewing !== null) return;
    const revision = returnTo.current;
    if (revision === null) return;
    returnTo.current = null;
    document.getElementById(`view-rules-revision-${revision}`)?.focus();
  }, [viewing]);

  if (viewing !== null) {
    const entry = history.data?.revisions.find(
      (item) => item.revision === viewing,
    );
    return (
      <RevisionView
        projectId={projectId}
        revision={viewing}
        entry={entry}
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
      <p role="status" className="text-sm text-muted-foreground">
        Loading history…
      </p>
    );
  }

  if (history.isError) {
    return (
      <HistoryAlert
        message={errorMessage(
          history.error,
          "Could not load the rules history.",
        )}
        onRetry={() => void history.refetch()}
      />
    );
  }

  const revisions = (history.data?.revisions ?? []).slice(0, 100);
  if (revisions.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">No changes saved yet.</p>
    );
  }

  return (
    <ol
      aria-label="Rules revisions"
      className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto"
    >
      {revisions.map((revision) => (
        <li
          key={revision.revision}
          className="flex items-start justify-between gap-3 text-sm"
        >
          <p className="min-w-0">
            <span className="font-medium">r{revision.revision}</span>{" "}
            {revision.savedBy ?? "Unknown user"},{" "}
            {formatLastSaved(revision.savedAt)}
          </p>
          <Button
            type="button"
            id={`view-rules-revision-${revision.revision}`}
            variant="outline"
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
  projectId,
  revision,
  entry,
  onBack,
  onLoad,
}: {
  projectId: string;
  revision: number;
  entry: ProjectRulesRevision | undefined;
  onBack: () => void;
  onLoad: (rules: string) => void;
}) {
  const query = useQuery({
    ...projectRulesRevisionQueryOptions(projectId, revision),
    enabled: projectId !== "",
  });
  const headingRef = useRef<HTMLHeadingElement>(null);
  const data = query.data;

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div>
        <Button type="button" variant="outline" onClick={onBack}>
          {"< Back to history"}
        </Button>
      </div>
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
          message={errorMessage(query.error, "Could not load this revision.")}
          onRetry={() => void query.refetch()}
          onBack={onBack}
        />
      ) : null}
      {data ? (
        <>
          <p className="text-sm text-muted-foreground">{savedLine(entry)}</p>
          <p className="min-h-0 flex-1 overflow-y-auto text-sm whitespace-pre-wrap">
            {data.rules}
          </p>
          <div>
            <Button type="button" onClick={() => onLoad(data.rules)}>
              Load into form
            </Button>
          </div>
        </>
      ) : null}
    </div>
  );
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
    <div role="alert" className="flex flex-col items-start gap-2 text-sm">
      <p>{message}</p>
      <div className="flex gap-2">
        {onRetry ? (
          <Button type="button" variant="outline" onClick={onRetry}>
            Retry
          </Button>
        ) : null}
        {onBack ? (
          <Button type="button" variant="outline" onClick={onBack}>
            {"< Back to history"}
          </Button>
        ) : null}
      </div>
    </div>
  );
}
