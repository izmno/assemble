import { cn } from "cn";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import type { ArtifactSummary } from "@/lib/api/types";

export const shortenedMarker = "[Shortened to 100,000 characters.]";

export type StoredDocument = {
  artifactId: string;
  artifactVersion: number;
  mediaType: string | null;
};

export function storedDocument(
  row: ArtifactSummary | null | undefined,
): StoredDocument | null {
  if (!row) return null;
  const artifactId = row.artifactId;
  const artifactVersion = row.artifactVersion;
  if (
    typeof artifactId !== "string" ||
    artifactId === "" ||
    typeof artifactVersion !== "number" ||
    artifactVersion < 1
  ) {
    return null;
  }
  return {
    artifactId,
    artifactVersion,
    mediaType: row.mediaType ?? null,
  };
}

export function htmlDocument(
  row: ArtifactSummary | null | undefined,
): StoredDocument | null {
  const stored = storedDocument(row);
  return stored?.mediaType === "text/html" ? stored : null;
}

export function pdfDocument(
  row: ArtifactSummary | null | undefined,
): StoredDocument | null {
  const stored = storedDocument(row);
  return stored?.mediaType === "application/pdf" ? stored : null;
}

export function isShortenedMarkdown(
  row: ArtifactSummary | null | undefined,
  content: string,
): boolean {
  const stored = storedDocument(row);
  return (
    stored != null &&
    stored.mediaType === "text/markdown" &&
    content.endsWith(shortenedMarker)
  );
}

export function renderedHref(doc: StoredDocument): string {
  return `/api/artifacts/${doc.artifactId}/versions/${doc.artifactVersion}/rendered`;
}

export function rawHref(doc: StoredDocument, download = false): string {
  const path = `/api/artifacts/${doc.artifactId}/versions/${doc.artifactVersion}/raw`;
  return download ? `${path}?download=true` : path;
}

const linkClass =
  "rounded-sm text-sm text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export function HtmlPageView({
  document: stored,
  content,
  wide,
}: {
  document: StoredDocument;
  content: string;
  wide: boolean;
}) {
  const rendered = renderedHref(stored);
  const [frameKey, setFrameKey] = useState(0);

  return (
    <div
      data-slot="html-page"
      className="flex min-h-0 min-w-0 flex-1 flex-col gap-3"
    >
      <div className="flex shrink-0 flex-wrap items-center gap-3">
        <p className="text-sm font-medium">HTML page</p>
        <Button
          type="button"
          variant="outline"
          onClick={() => setFrameKey((key) => key + 1)}
        >
          Back to the document
        </Button>
        <a
          href={rendered}
          target="_blank"
          rel="noopener noreferrer"
          className={linkClass}
        >
          Open
        </a>
        <a href={rawHref(stored, true)} className={linkClass}>
          Download
        </a>
      </div>
      <iframe
        key={frameKey}
        title="HTML page"
        src={rendered}
        sandbox=""
        className={cn(
          "w-full min-w-0 flex-1 border-0 bg-background",
          wide ? "min-h-[10rem]" : "min-h-[70vh]",
        )}
      />
      <details className="shrink-0">
        <summary className="cursor-pointer rounded-sm text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">
          Show the text
        </summary>
        <section
          aria-label="Document text"
          tabIndex={wide ? 0 : undefined}
          style={
            wide
              ? { maxHeight: "min(40vh, 240px)", overflowY: "auto" }
              : undefined
          }
          className={cn(
            "mt-2",
            wide &&
              "max-h-[min(40vh,240px)] overflow-y-auto focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
          )}
        >
          <pre className="whitespace-pre-wrap break-words font-sans text-sm">
            {content}
          </pre>
        </section>
      </details>
    </div>
  );
}

export function ShortenedDocumentNotice({
  document: stored,
}: {
  document: StoredDocument;
}) {
  return (
    <div role="status" className="flex flex-wrap items-center gap-3 text-sm">
      <p>This document is shortened.</p>
      <a
        href={rawHref(stored)}
        target="_blank"
        rel="noopener noreferrer"
        className={linkClass}
      >
        Open
      </a>
      <a href={rawHref(stored, true)} className={linkClass}>
        Download
      </a>
    </div>
  );
}
