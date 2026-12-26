import { useId, useState } from "react";
import { useArtifact } from "@/lib/api/artifacts";
import { useStationConfig } from "@/lib/api/stations";
import type { Artifact, Item } from "@/lib/api/types";

type Inspection = Artifact["inspections"][number];
type Finding = Inspection["findings"][number];

export type InspectorReview = {
  waiting: boolean;
  showPanel: boolean;
  passed: boolean;
  blocking: boolean;
  informOnly: boolean;
  findings: Finding[];
  major: number;
  minor: number;
  prefill: string;
};

// The artifact lists active inspections oldest first. Keep that order inside each severity.
function orderedFindings(inspections: Inspection[]): Finding[] {
  const findings = inspections.flatMap((inspection) => inspection.findings);
  return [
    ...findings.filter((finding) => finding.severity === "major"),
    ...findings.filter((finding) => finding.severity === "minor"),
  ];
}

function reviewFrom(
  status: Item["status"],
  inspections: Inspection[],
  artifactReady: boolean,
  inspector: { enabled: boolean; blocksApproval: boolean } | null,
): InspectorReview {
  const active = artifactReady ? inspections : [];
  const ordered = orderedFindings(active);
  const passed =
    active.length > 0 &&
    ordered.length === 0 &&
    active.every((inspection) => inspection.verdict === "pass");
  const showPanel = status === "awaiting_review" && active.length > 0;
  const blocking =
    showPanel &&
    inspector?.enabled === true &&
    inspector.blocksApproval === true &&
    ordered.some((finding) => finding.severity === "major");
  const findings = showPanel && !passed ? ordered : [];
  return {
    waiting: status === "inspecting",
    showPanel,
    passed: showPanel && passed,
    blocking,
    informOnly:
      showPanel &&
      inspector?.enabled === true &&
      inspector.blocksApproval === false,
    findings,
    major: findings.filter((finding) => finding.severity === "major").length,
    minor: findings.filter((finding) => finding.severity === "minor").length,
    prefill: ordered
      .map((finding) => `${finding.severity.toUpperCase()}: ${finding.text}`)
      .join("\n"),
  };
}

export function useInspectorReview(
  item: Item,
  version: number | null,
): InspectorReview {
  // Only a review reads the current version and the station config.
  const reviewing = item.status === "awaiting_review";
  const versionReady = version != null && version > 0;
  const artifact = useArtifact(
    item.id,
    reviewing && versionReady ? (item.stationId ?? null) : null,
    reviewing && versionReady ? version : null,
  );
  const config = useStationConfig(reviewing ? (item.stationId ?? null) : null);
  return reviewFrom(
    item.status,
    artifact.data?.inspections ?? [],
    artifact.isSuccess,
    config.isSuccess ? (config.data?.inspector ?? null) : null,
  );
}

function keyedFindings(findings: Finding[]) {
  const seen = new Map<string, number>();
  return findings.map((finding) => {
    const base = `${finding.severity}:${finding.text}`;
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return { finding, key: count === 0 ? base : `${base}:${count}` };
  });
}

function findingsHeading(count: number, blocking: boolean) {
  const noun = count === 1 ? "finding" : "findings";
  const suffix = blocking ? " (blocks approval)" : "";
  return `Inspector: ${count} ${noun}${suffix}`;
}

export function InspectorPanel({
  review,
  showFindings = true,
}: {
  review: InspectorReview;
  showFindings?: boolean;
}) {
  const [expanded, setExpanded] = useState(true);
  const detailsId = useId();
  if (review.waiting) {
    return (
      <p
        role="status"
        className="rounded-lg border border-border bg-muted px-3 py-2 text-sm text-muted-foreground"
      >
        Waiting for the inspector. Review opens after it.
      </p>
    );
  }
  if (!showFindings || !review.showPanel) return null;
  return (
    <section
      aria-label="Inspector"
      className="flex flex-col gap-2 rounded-lg border border-border px-3 py-3"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          {review.passed ? (
            <p className="text-sm text-emerald-600">Inspector: passed</p>
          ) : (
            <h3 className="text-sm font-medium">
              {findingsHeading(review.findings.length, review.blocking)}
            </h3>
          )}
          {review.informOnly ? (
            <p className="text-sm text-muted-foreground">For information</p>
          ) : null}
        </div>
        <button
          type="button"
          className="shrink-0 text-sm text-muted-foreground underline-offset-4 hover:underline"
          aria-expanded={expanded}
          aria-controls={detailsId}
          onClick={() => setExpanded((current) => !current)}
        >
          {expanded ? "hide" : "show"}
        </button>
      </div>
      {expanded && review.findings.length > 0 ? (
        <ul id={detailsId} className="flex flex-col gap-1">
          {keyedFindings(review.findings).map(({ finding, key }) => (
            <li key={key} className="text-sm">
              <span className="font-medium">
                {finding.severity.toUpperCase()}
              </span>{" "}
              <span>{finding.text}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}
