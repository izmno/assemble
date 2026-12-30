import { cn } from "cn";
import { rawHref, type StoredDocument } from "@/components/html-page-view";

const linkClass =
  "rounded-sm text-sm text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export const noPdfText = "This PDF has no text that can be read.";

// The browser reports whether it will show PDF pages inline. A missing
// property (jsdom, or an older browser) still tries the viewer.
export function pdfViewerShowsPages(): boolean {
  if (typeof navigator === "undefined") return true;
  return navigator.pdfViewerEnabled !== false;
}

export function PdfPageView({
  document: stored,
  content,
  wide,
}: {
  document: StoredDocument;
  content: string;
  wide: boolean;
}) {
  const inline = rawHref(stored);
  const showPages = wide && pdfViewerShowsPages();
  const words = content === "" ? noPdfText : content;

  return (
    <div
      data-slot="pdf-page"
      className="flex min-h-0 min-w-0 flex-1 flex-col gap-3"
    >
      <div className="flex shrink-0 flex-wrap items-center gap-3">
        <p className="text-sm font-medium">PDF</p>
        <a
          href={inline}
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
      {showPages ? (
        <iframe
          title="PDF"
          src={inline}
          className="min-h-[10rem] w-full min-w-0 flex-1 border-0 bg-background"
        />
      ) : null}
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
            {words}
          </pre>
        </section>
      </details>
    </div>
  );
}
