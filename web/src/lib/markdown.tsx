import { createElement, type ReactNode } from "react";

const linkClass = "break-all text-primary underline-offset-4 hover:underline";

// Headings shift down one level so the page title stays the only h1.
// ###### stays h6. Only http, https, and mailto URLs become links.
const allowedProtocols = new Set(["http:", "https:", "mailto:"]);

type Block =
  | { kind: "heading"; level: number; text: string }
  | { kind: "paragraph"; lines: string[] }
  | { kind: "list"; ordered: boolean; items: string[] }
  | { kind: "quote"; lines: string[] }
  | { kind: "code"; text: string };

type Fence = { char: string; size: number };

export function Markdown({ source }: { source: string }) {
  const blocks = parseBlocks(source);
  if (blocks.length === 0) return null;
  return (
    <div className="flex flex-col gap-3 text-sm leading-6 break-words">
      {blocks.map((block, index) => renderBlock(block, index))}
    </div>
  );
}

function headingTag(level: number): "h2" | "h3" | "h4" | "h5" | "h6" {
  const mapped = Math.min(Math.max(level + 1, 2), 6);
  if (mapped === 2) return "h2";
  if (mapped === 3) return "h3";
  if (mapped === 4) return "h4";
  if (mapped === 5) return "h5";
  return "h6";
}

function renderBlock(block: Block, index: number) {
  const key = `${block.kind}-${index}`;
  if (block.kind === "heading") {
    return createElement(
      headingTag(block.level),
      { key, className: "font-medium tracking-tight" },
      parseInline(block.text, key),
    );
  }
  if (block.kind === "paragraph") {
    return <p key={key}>{joinLines(block.lines, key)}</p>;
  }
  if (block.kind === "list") {
    const Tag = block.ordered ? "ol" : "ul";
    return (
      <Tag
        key={key}
        className={block.ordered ? "list-decimal pl-5" : "list-disc pl-5"}
      >
        {occurrenceKeys(block.items).map(({ value, key: itemKey }) => (
          <li key={`${key}:${itemKey}`}>
            {parseInline(value, `${key}:${itemKey}`)}
          </li>
        ))}
      </Tag>
    );
  }
  if (block.kind === "quote") {
    return (
      <blockquote
        key={key}
        className="border-l-2 border-border pl-3 text-muted-foreground"
      >
        {joinLines(block.lines, key)}
      </blockquote>
    );
  }
  return (
    <pre key={key} className="overflow-x-auto rounded-lg bg-muted p-3">
      <code className="font-mono text-sm">{block.text}</code>
    </pre>
  );
}

function joinLines(lines: string[], key: string) {
  const nodes: ReactNode[] = [];
  for (const { value, key: lineKey } of occurrenceKeys(lines)) {
    nodes.push(
      <span key={`${key}:${lineKey}`}>
        {nodes.length > 0 ? <br /> : null}
        {parseInline(value, `${key}:${lineKey}`)}
      </span>,
    );
  }
  return nodes;
}

function occurrenceKeys(values: string[]) {
  const seen = new Map<string, number>();
  return values.map((value) => {
    const count = seen.get(value) ?? 0;
    seen.set(value, count + 1);
    return { value, key: `${count}:${value}` };
  });
}

function parseBlocks(source: string): Block[] {
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const blocks: Block[] = [];
  let index = 0;
  while (index < lines.length) {
    const line = lines[index] ?? "";
    if (line.trim() === "") {
      index += 1;
      continue;
    }
    const fence = openingFence(line);
    if (fence) {
      const collected: string[] = [];
      index += 1;
      while (index < lines.length && !closingFence(lines[index] ?? "", fence)) {
        collected.push(lines[index] ?? "");
        index += 1;
      }
      if (index < lines.length) index += 1;
      blocks.push({ kind: "code", text: collected.join("\n") });
      continue;
    }
    const heading = /^(#{1,6})[ \t]+(.*)$/.exec(line);
    if (heading) {
      blocks.push({
        kind: "heading",
        level: heading[1]?.length ?? 1,
        text: (heading[2] ?? "").trim(),
      });
      index += 1;
      continue;
    }
    if (isUnordered(line)) {
      const items: string[] = [];
      while (index < lines.length && isUnordered(lines[index] ?? "")) {
        items.push(listText(lines[index] ?? ""));
        index += 1;
      }
      blocks.push({ kind: "list", ordered: false, items });
      continue;
    }
    if (isOrdered(line)) {
      const items: string[] = [];
      while (index < lines.length && isOrdered(lines[index] ?? "")) {
        items.push(listText(lines[index] ?? ""));
        index += 1;
      }
      blocks.push({ kind: "list", ordered: true, items });
      continue;
    }
    if (isQuote(line)) {
      const quoteLines: string[] = [];
      while (index < lines.length && isQuote(lines[index] ?? "")) {
        quoteLines.push(quoteText(lines[index] ?? ""));
        index += 1;
      }
      blocks.push({ kind: "quote", lines: quoteLines });
      continue;
    }
    const paragraph: string[] = [];
    while (index < lines.length && !breaksParagraph(lines[index] ?? "")) {
      paragraph.push(lines[index] ?? "");
      index += 1;
    }
    blocks.push({ kind: "paragraph", lines: paragraph });
  }
  return blocks;
}

function breaksParagraph(line: string): boolean {
  return (
    line.trim() === "" ||
    openingFence(line) !== null ||
    /^(#{1,6})[ \t]+/.test(line) ||
    isUnordered(line) ||
    isOrdered(line) ||
    isQuote(line)
  );
}

function openingFence(line: string): Fence | null {
  const match = /^[ \t]{0,3}(`{3,}|~{3,})(.*)$/.exec(line);
  if (!match) return null;
  const token = match[1] ?? "";
  const info = match[2] ?? "";
  const char = token[0];
  if (!char || (char === "`" && info.includes("`"))) return null;
  return { char, size: token.length };
}

function closingFence(line: string, fence: Fence): boolean {
  const match = /^[ \t]{0,3}(`{3,}|~{3,})[ \t]*$/.exec(line);
  if (!match) return false;
  const token = match[1] ?? "";
  return token[0] === fence.char && token.length >= fence.size;
}

function isUnordered(line: string): boolean {
  return /^[ \t]{0,3}[-*+][ \t]+/.test(line);
}

function isOrdered(line: string): boolean {
  return /^[ \t]{0,3}\d{1,9}[.)][ \t]+/.test(line);
}

function listText(line: string): string {
  return line.replace(/^[ \t]{0,3}(?:[-*+]|\d{1,9}[.)])[ \t]+/, "");
}

function isQuote(line: string): boolean {
  return /^[ \t]{0,3}>/.test(line);
}

function quoteText(line: string): string {
  return line.replace(/^[ \t]{0,3}>[ \t]?/, "");
}

function parseInline(
  text: string,
  key: string,
  allowLinks = true,
): ReactNode[] {
  const nodes: ReactNode[] = [];
  let index = 0;
  let buffer = "";
  const flush = () => {
    if (buffer === "") return;
    nodes.push(buffer);
    buffer = "";
  };
  while (index < text.length) {
    const code = readCode(text, index);
    if (code) {
      flush();
      nodes.push(
        <code key={`${key}-c${index}`} className="font-mono text-[0.9em]">
          {code.body}
        </code>,
      );
      index = code.next;
      continue;
    }
    if (allowLinks) {
      const link = readLink(text, index);
      if (link) {
        flush();
        const href = safeHref(link.href);
        const children = parseInline(link.label, `${key}-a${index}`, false);
        nodes.push(
          href ? (
            <a key={`${key}-a${index}`} className={linkClass} {...anchor(href)}>
              {children}
            </a>
          ) : (
            <span key={`${key}-t${index}`}>{children}</span>
          ),
        );
        index = link.next;
        continue;
      }
      const angled = readAngleLink(text, index);
      if (angled) {
        flush();
        nodes.push(
          <a
            key={`${key}-g${index}`}
            className={linkClass}
            {...anchor(angled.href)}
          >
            {angled.href}
          </a>,
        );
        index = angled.next;
        continue;
      }
      const url = readUrl(text, index);
      if (url) {
        flush();
        nodes.push(
          <a
            key={`${key}-u${index}`}
            className={linkClass}
            {...anchor(url.href)}
          >
            {url.href}
          </a>,
        );
        index = url.next;
        continue;
      }
    }
    const emphasis = readEmphasis(text, index);
    if (emphasis) {
      flush();
      const children = parseInline(
        emphasis.body,
        `${key}-e${index}`,
        allowLinks,
      );
      nodes.push(
        emphasis.strong ? (
          <strong key={`${key}-b${index}`}>{children}</strong>
        ) : (
          <em key={`${key}-i${index}`}>{children}</em>
        ),
      );
      index = emphasis.next;
      continue;
    }
    buffer += text[index] ?? "";
    index += 1;
  }
  flush();
  return nodes;
}

function anchor(href: string) {
  return {
    href,
    target: "_blank" as const,
    rel: "noopener noreferrer",
  };
}

function hasControlCharacter(value: string): boolean {
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0;
    if (code <= 31 || code === 127) return true;
  }
  return false;
}

function safeHref(value: string): string | null {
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

function readCode(
  text: string,
  index: number,
): { body: string; next: number } | null {
  if (text[index] !== "`") return null;
  const end = text.indexOf("`", index + 1);
  if (end <= index + 1) return null;
  return { body: text.slice(index + 1, end), next: end + 1 };
}

function readLink(
  text: string,
  index: number,
): { label: string; href: string; next: number } | null {
  if (text[index] !== "[") return null;
  const labelEnd = text.indexOf("]", index + 1);
  if (labelEnd < 0 || text[labelEnd + 1] !== "(") return null;
  const close = text.indexOf(")", labelEnd + 2);
  if (close < 0) return null;
  const label = text.slice(index + 1, labelEnd);
  let href = text.slice(labelEnd + 2, close).trim();
  const space = href.search(/\s/);
  if (space >= 0) href = href.slice(0, space);
  if (label === "" || href === "") return null;
  return { label, href, next: close + 1 };
}

function readAngleLink(
  text: string,
  index: number,
): { href: string; next: number } | null {
  if (text[index] !== "<") return null;
  const end = text.indexOf(">", index + 1);
  if (end < 0) return null;
  const href = safeHref(text.slice(index + 1, end));
  if (!href) return null;
  return { href, next: end + 1 };
}

function readUrl(
  text: string,
  index: number,
): { href: string; next: number } | null {
  const rest = text.slice(index);
  if (!/^(https?:\/\/|mailto:)/.test(rest)) return null;
  let end = index;
  while (end < text.length) {
    const char = text[end];
    if (char == null || /\s/.test(char) || char === "<" || char === ">") break;
    end += 1;
  }
  let href = text.slice(index, end);
  while (/[.,;:!?)]$/.test(href)) {
    href = href.slice(0, -1);
    end -= 1;
  }
  if (!safeHref(href)) return null;
  return { href, next: end };
}

function readEmphasis(
  text: string,
  index: number,
): { strong: boolean; body: string; next: number } | null {
  const marker = text[index];
  if (marker !== "*" && marker !== "_") return null;
  const strong = text[index + 1] === marker;
  const token = strong ? marker + marker : marker;
  if (marker === "_" && !underscoreBoundary(text, index, token.length, true)) {
    return null;
  }
  const start = index + token.length;
  const end = findClose(text, start, token);
  if (end == null || end === start) return null;
  if (marker === "_" && !underscoreBoundary(text, end, token.length, false)) {
    return null;
  }
  return {
    strong,
    body: text.slice(start, end),
    next: end + token.length,
  };
}

function findClose(text: string, from: number, token: string): number | null {
  let index = from;
  while (index < text.length) {
    const found = text.indexOf(token, index);
    if (found < 0) return null;
    if (token.length === 1 && text[found + 1] === token) {
      index = found + 2;
      continue;
    }
    return found;
  }
  return null;
}

function underscoreBoundary(
  text: string,
  index: number,
  size: number,
  opening: boolean,
): boolean {
  const edge = opening ? text[index - 1] : text[index + size];
  return edge == null || !/[\p{L}\p{N}]/u.test(edge);
}
