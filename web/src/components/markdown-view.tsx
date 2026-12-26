import { cn } from "cn";
import {
  Children,
  createElement,
  isValidElement,
  type KeyboardEvent,
  type ReactElement,
  type ReactNode,
  useId,
  useState,
} from "react";
import ReactMarkdown, {
  type Components,
  type ExtraProps,
} from "react-markdown";
import remarkBreaks from "remark-breaks";
import remarkGfm from "remark-gfm";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

const linkClass = "break-all text-primary underline-offset-4 hover:underline";
const allowedProtocols = new Set(["http:", "https:", "mailto:"]);
const remarkPlugins = [remarkGfm, remarkBreaks];
const documentRemarkPlugins = [remarkGfm, remarkBreaks, remarkLabelTable];

const baselineHeadingClass = "font-medium tracking-tight";
const documentHeadingClass = {
  h1: "mt-8 mb-3 text-3xl font-medium tracking-tight",
  h2: "mt-6 mb-2 text-2xl font-medium tracking-tight",
  h3: "mt-5 mb-2 text-xl font-medium tracking-tight",
  h4: "mt-4 mb-1 text-lg font-medium tracking-tight",
  h5: "mt-4 mb-1 text-base font-medium tracking-tight",
  h6: "mt-3 mb-1 text-sm font-medium tracking-tight",
} as const;

const tableCellClass =
  "min-w-[12ch] px-2 py-1 text-left align-top break-words whitespace-normal";

type HeadingTag = "h1" | "h2" | "h3" | "h4" | "h5" | "h6";

type MdNode = {
  type: string;
  depth?: number;
  children?: MdNode[];
  data?: { hProperties?: Record<string, unknown> };
};

// Raw HTML stays text (the renderer never parses it into elements). Links are
// limited to http, https, and mailto. Images become links and are not loaded.
function markdownComponents(document: boolean): Components {
  return {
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
    h1: ({ children }) => renderHeading("h1", children, document),
    h2: ({ children }) => renderHeading("h2", children, document),
    h3: ({ children }) => renderHeading("h3", children, document),
    h4: ({ children }) => renderHeading("h4", children, document),
    h5: ({ children }) => renderHeading("h5", children, document),
    h6: ({ children }) => renderHeading("h6", children, document),
    ul: ({ children }) => (
      <ul className="list-disc pl-5 [&_li:has(input)]:list-none">{children}</ul>
    ),
    ol: ({ children }) => <ol className="list-decimal pl-5">{children}</ol>,
    blockquote: ({ children }) => (
      <blockquote className="border-l-2 border-border pl-3 text-muted-foreground">
        {children}
      </blockquote>
    ),
    table: ({ children, node }) => {
      if (document && isLabelTableNode(node)) {
        return <LabelTable>{children}</LabelTable>;
      }
      return (
        <div className="w-full min-w-0 overflow-x-auto">
          <table className="w-full border-collapse text-sm [&_tbody>tr:last-child]:border-b-0">
            {children}
          </table>
        </div>
      );
    },
    tr: ({ children }) => (
      <tr className="border-b border-border">{children}</tr>
    ),
    th: ({ children }) => (
      <th className={cn(tableCellClass, "font-medium")}>{children}</th>
    ),
    td: ({ children }) => <td className={tableCellClass}>{children}</td>,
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
}

const proseComponents = markdownComponents(false);
const documentComponents = markdownComponents(true);

function renderHeading(
  tag: HeadingTag,
  children: ReactNode,
  document: boolean,
) {
  return createElement(
    tag,
    {
      className: document ? documentHeadingClass[tag] : baselineHeadingClass,
    },
    children,
  );
}

function remarkLabelTable() {
  return (tree: MdNode) => {
    const blocks = tree.children ?? [];
    const first = blocks[0];
    let table: MdNode | undefined;
    if (first?.type === "table") {
      table = first;
    } else if (
      first?.type === "heading" &&
      first.depth === 1 &&
      blocks[1]?.type === "table"
    ) {
      table = blocks[1];
    }
    if (!table || !isTwoColumnTable(table)) return;
    table.data = {
      ...table.data,
      hProperties: {
        ...table.data?.hProperties,
        dataLabelTable: true,
      },
    };
  };
}

function isTwoColumnTable(table: MdNode): boolean {
  const rows = table.children ?? [];
  if (rows.length === 0) return false;
  return rows.every((row) => (row.children?.length ?? 0) === 2);
}

function isLabelTableNode(node: ExtraProps["node"]): boolean {
  if (node?.type !== "element") return false;
  const properties = node.properties ?? {};
  return (
    properties.dataLabelTable === true ||
    properties.dataLabelTable === "" ||
    properties["data-label-table"] === true ||
    properties["data-label-table"] === ""
  );
}

function LabelTable({ children }: { children: ReactNode }) {
  const rows = tableRowsFromChildren(children);
  const header = rows[0] ?? [];
  const body = rows.slice(1);
  const skipHeader = omitLabelHeader(header);
  const pairs = skipHeader ? body : rows;

  return (
    <dl data-label-table="" className="flex flex-col text-sm">
      {pairs.map((pair, index) => (
        <div
          // Duplicate label/value pairs are valid; the row index keeps keys unique.
          // biome-ignore lint/suspicious/noArrayIndexKey: markdown table rows have no ids
          key={`${index}:${nodeText(pair[0])}\u0000${nodeText(pair[1])}`}
          className="grid grid-cols-[minmax(12ch,40%)_minmax(0,1fr)] gap-x-4 border-b border-border py-1 last:border-b-0"
        >
          <dt className="min-w-0 font-medium break-words">{pair[0] ?? null}</dt>
          <dd className="min-w-0 break-words">{pair[1] ?? null}</dd>
        </div>
      ))}
    </dl>
  );
}

function omitLabelHeader(header: ReactNode[]): boolean {
  const left = nodeText(header[0]).trim();
  const right = nodeText(header[1]).trim();
  if (left === "" && right === "") return true;
  return left.toLowerCase() === "field" && right.toLowerCase() === "content";
}

function tableRowsFromChildren(children: ReactNode): ReactNode[][] {
  const rows: ReactNode[][] = [];
  for (const child of elementChildren(children)) {
    const tag = elementTag(child);
    if (tag === "thead" || tag === "tbody" || tag === "tfoot") {
      for (const row of elementChildren(child.props.children)) {
        rows.push(rowCells(row));
      }
    } else {
      rows.push(rowCells(child));
    }
  }
  return rows;
}

function rowCells(row: ReactElement<{ children?: ReactNode }>): ReactNode[] {
  return elementChildren(row.props.children).map((cell) => cell.props.children);
}

function elementChildren(
  node: ReactNode,
): ReactElement<{ children?: ReactNode }>[] {
  const elements: ReactElement<{ children?: ReactNode }>[] = [];
  for (const child of Children.toArray(node)) {
    if (isValidElement<{ children?: ReactNode }>(child)) {
      elements.push(child);
    }
  }
  return elements;
}

function elementTag(node: ReactElement): string | null {
  return typeof node.type === "string" ? node.type : null;
}

function nodeText(node: ReactNode): string {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(nodeText).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) {
    return nodeText(node.props.children);
  }
  return "";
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

export function MarkdownView({
  source,
  document: asDocument = false,
}: {
  source: string;
  document?: boolean;
}) {
  return (
    <div
      data-markdown={asDocument ? "document" : "prose"}
      className={cn(
        "flex w-full min-w-0 flex-col gap-3 text-sm leading-6 break-words",
        asDocument && "max-w-[90ch]",
      )}
    >
      <ReactMarkdown
        remarkPlugins={asDocument ? documentRemarkPlugins : remarkPlugins}
        components={asDocument ? documentComponents : proseComponents}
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
