import { cn } from "cn";
import {
  createElement,
  type KeyboardEvent,
  type ReactNode,
  useId,
  useState,
} from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkBreaks from "remark-breaks";
import remarkGfm from "remark-gfm";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

const linkClass = "break-all text-primary underline-offset-4 hover:underline";
const allowedProtocols = new Set(["http:", "https:", "mailto:"]);
const remarkPlugins = [remarkGfm, remarkBreaks];

// Raw HTML stays text (the renderer never parses it into elements). Links are
// limited to http, https, and mailto. Images become links and are not loaded.
const components: Components = {
  a: ({ href, children }) => {
    const safe = safeHref(href);
    if (!safe) return <>{children}</>;
    return (
      <a
        href={safe}
        target="_blank"
        rel="noopener noreferrer"
        className={linkClass}
      >
        {children}
      </a>
    );
  },
  img: ({ src, alt }) => {
    const safe = safeHref(typeof src === "string" ? src : undefined);
    const label = alt && alt.trim() !== "" ? alt : safe;
    if (!safe || !label) return alt ? <span>{alt}</span> : null;
    return (
      <a
        href={safe}
        target="_blank"
        rel="noopener noreferrer"
        className={linkClass}
      >
        {label}
      </a>
    );
  },
  h1: ({ children }) => renderHeading("h1", children),
  h2: ({ children }) => renderHeading("h2", children),
  h3: ({ children }) => renderHeading("h3", children),
  h4: ({ children }) => renderHeading("h4", children),
  h5: ({ children }) => renderHeading("h5", children),
  h6: ({ children }) => renderHeading("h6", children),
  ul: ({ children }) => (
    <ul className="list-disc pl-5 [&_li:has(input)]:list-none">{children}</ul>
  ),
  ol: ({ children }) => <ol className="list-decimal pl-5">{children}</ol>,
  blockquote: ({ children }) => (
    <blockquote className="border-l-2 border-border pl-3 text-muted-foreground">
      {children}
    </blockquote>
  ),
  table: ({ children }) => (
    <div className="w-full min-w-0 overflow-x-auto">
      <table className="w-max border-collapse text-sm">{children}</table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border border-border px-2 py-1 text-left font-medium whitespace-nowrap">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border border-border px-2 py-1 align-top whitespace-nowrap">
      {children}
    </td>
  ),
  pre: ({ children }) => (
    <pre className="min-w-0 overflow-x-auto rounded-lg bg-muted p-3 break-normal whitespace-pre [&_code]:bg-transparent [&_code]:p-0">
      {children}
    </pre>
  ),
  code: ({ children }) => (
    <code className="rounded bg-muted px-1 font-mono text-[0.9em]">
      {children}
    </code>
  ),
};

function renderHeading(
  tag: "h1" | "h2" | "h3" | "h4" | "h5" | "h6",
  children: ReactNode,
) {
  return createElement(
    tag,
    { className: "font-medium tracking-tight" },
    children,
  );
}

function hasControlCharacter(value: string): boolean {
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0;
    if (code <= 31 || code === 127) return true;
  }
  return false;
}

function safeHref(value: string | undefined): string | null {
  if (!value) return null;
  const href = value.trim();
  if (href === "" || hasControlCharacter(href)) return null;
  let url: URL;
  try {
    url = new URL(href);
  } catch {
    return null;
  }
  if (!allowedProtocols.has(url.protocol)) return null;
  if (url.protocol !== "mailto:" && url.hostname === "") return null;
  return href;
}

export function MarkdownView({ source }: { source: string }) {
  return (
    <div className="flex w-full min-w-0 flex-col gap-3 text-sm leading-6 break-words">
      <ReactMarkdown
        remarkPlugins={remarkPlugins}
        components={components}
        urlTransform={(url) => safeHref(url) ?? ""}
      >
        {source}
      </ReactMarkdown>
    </div>
  );
}

export function MarkdownField({
  id,
  label,
  value,
  onChange,
  required = false,
  invalid = false,
  describedBy,
  name,
  placeholder,
  onKeyDown,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  required?: boolean;
  invalid?: boolean;
  describedBy?: string;
  name?: string;
  placeholder?: string;
  onKeyDown?: (event: KeyboardEvent<HTMLTextAreaElement>) => void;
}) {
  const [tab, setTab] = useState<"write" | "preview">("write");
  const writeTabId = useId();
  const previewTabId = useId();
  const writePanelId = `${id}-write`;
  const previewPanelId = `${id}-preview`;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          <Label htmlFor={id}>{label}</Label>
          {required ? (
            <span aria-hidden="true" className="text-destructive">
              *
            </span>
          ) : null}
        </div>
        <div
          role="tablist"
          aria-label="Write or preview"
          className="flex gap-1"
        >
          <TabButton
            id={writeTabId}
            selected={tab === "write"}
            controls={writePanelId}
            onSelect={() => setTab("write")}
          >
            Write
          </TabButton>
          <TabButton
            id={previewTabId}
            selected={tab === "preview"}
            controls={previewPanelId}
            onSelect={() => setTab("preview")}
          >
            Preview
          </TabButton>
        </div>
      </div>
      {tab === "write" ? (
        <div role="tabpanel" id={writePanelId} aria-labelledby={writeTabId}>
          <Textarea
            id={id}
            name={name}
            value={value}
            placeholder={placeholder}
            aria-required={required || undefined}
            aria-invalid={invalid || undefined}
            aria-describedby={describedBy}
            onChange={(event) => onChange(event.target.value)}
            onKeyDown={onKeyDown}
          />
        </div>
      ) : (
        <div
          role="tabpanel"
          id={previewPanelId}
          aria-labelledby={previewTabId}
          aria-describedby={describedBy}
          className="min-h-24 rounded-lg border border-input px-2.5 py-2"
        >
          {value === "" ? (
            <p className="text-sm text-muted-foreground">Nothing to preview</p>
          ) : (
            <MarkdownView source={value} />
          )}
        </div>
      )}
    </div>
  );
}

function TabButton({
  id,
  selected,
  controls,
  onSelect,
  children,
}: {
  id: string;
  selected: boolean;
  controls: string;
  onSelect: () => void;
  children: string;
}) {
  return (
    <button
      type="button"
      role="tab"
      id={id}
      aria-selected={selected}
      aria-controls={controls}
      className={cn(
        "rounded-md px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        selected ? "bg-muted font-medium" : "text-muted-foreground",
      )}
      onClick={onSelect}
    >
      {children}
    </button>
  );
}
