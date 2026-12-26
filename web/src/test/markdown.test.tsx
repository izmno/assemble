import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { MarkdownView } from "@/components/markdown-view";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-01-15T09:00:00.000Z";
const scope = "## Scope\n\n- a\n\n| A | B |\n|---|---|\n| 1 | 2 |";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(content: string): MockArtifact {
  return {
    version: 1,
    stationId: specId,
    type: "text",
    status: "current",
    content,
    note: null,
    createdBy: "Ada Lovelace",
    createdAt: created,
  };
}

function message(body: string): MockMessage {
  return {
    id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
    stationId: specId,
    kind: "comment",
    role: "human",
    author: "Ada Lovelace",
    body,
    replyTo: null,
    resolved: false,
    createdAt: created,
  };
}

function seedItem(description: string, content: string | null, body: string) {
  db.authenticated = true;
  db.stations = [station(specId, "Spec", 1)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description,
      source: null,
      createdAt: created,
      stationId: specId,
      status: "in_progress",
    },
  ];
  db.artifacts = content == null ? {} : { [itemId]: [artifact(content)] };
  db.messages = { [itemId]: [message(body)] };
}

describe("markdown view", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("renders description, artifact content, and message bodies", async () => {
    seedItem("## Note", scope, "**ready**");
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();

    expect(
      await screen.findByRole("heading", { level: 2, name: "Scope" }),
    ).toBeInTheDocument();
    const region = screen.getByRole("region", { name: "Artifact" });
    expect(within(region).getByRole("listitem")).toHaveTextContent("a");
    const table = screen.getByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((cell) => cell.textContent),
    ).toEqual(["A", "B"]);
    expect(within(table).getByRole("cell", { name: "1" })).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "2" })).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 2, name: "Note" }),
    ).toBeInTheDocument();
    expect(screen.getByText("ready").tagName).toBe("STRONG");
  });

  it("keeps heading levels", () => {
    render(<MarkdownView source={"# One\n## Two\n### Three"} />);
    expect(
      screen.getByRole("heading", { level: 1, name: "One" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 2, name: "Two" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 3, name: "Three" }),
    ).toBeInTheDocument();
  });

  it("shows HTML as text and does not run it", () => {
    const { container } = render(
      <MarkdownView
        source={
          '<img src="https://example.com/a.png" onerror="window.hacked=2"><script>window.hacked=2</script>'
        }
      />,
    );
    expect(container.querySelector("img, script")).toBeNull();
    expect(container).toHaveTextContent("<script>window.hacked=2</script>");
    expect(container).toHaveTextContent('onerror="window.hacked=2"');
    expect((window as Window & { hacked?: unknown }).hacked).toBeUndefined();
  });

  it("allows only http, https, and mailto links", () => {
    render(
      <MarkdownView
        source={[
          "[x](javascript:alert(1)) [y](https://example.com)",
          "",
          "[Ada](mailto:ada@example.com)",
          "",
          "[blob](data:text/html,hi)",
          "",
          "[chat](irc://example.com/room)",
        ].join("\n")}
      />,
    );

    expect(screen.queryByRole("link", { name: "x" })).not.toBeInTheDocument();
    expect(screen.getByText("x").tagName).not.toBe("A");
    const y = screen.getByRole("link", { name: "y" });
    expect(y).toHaveAttribute("href", "https://example.com");
    expect(y).toHaveAttribute("target", "_blank");
    expect(y).toHaveAttribute("rel", "noopener noreferrer");
    const mail = screen.getByRole("link", { name: "Ada" });
    expect(mail).toHaveAttribute("href", "mailto:ada@example.com");
    expect(mail).toHaveAttribute("target", "_blank");
    expect(mail).toHaveAttribute("rel", "noopener noreferrer");
    expect(
      screen.queryByRole("link", { name: "blob" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "chat" }),
    ).not.toBeInTheDocument();
  });

  it("renders images as links and does not load them", () => {
    const { container } = render(
      <MarkdownView
        source={[
          "![logo](https://example.com/a.png)",
          "",
          "![logo](javascript:alert(1))",
        ].join("\n")}
      />,
    );
    expect(container.querySelector("img")).toBeNull();
    const link = screen.getByRole("link", { name: "logo" });
    expect(link).toHaveAttribute("href", "https://example.com/a.png");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(screen.getAllByText("logo")).toHaveLength(2);
  });

  it("keeps line breaks in plain text", () => {
    const { container } = render(
      <MarkdownView source={"line one\nline two"} />,
    );
    const paragraph = container.querySelector("p");
    expect(paragraph?.innerHTML).toMatch(/line one<br\s*\/?>\s*line two/);
  });

  it("renders task lists, quotes, and fenced code", () => {
    const { container } = render(
      <MarkdownView
        source={"- [x] done\n\n> quoted\n\n```\nconst n = 1\n```"}
      />,
    );
    const box = screen.getByRole("checkbox");
    expect(box).toBeChecked();
    expect(box).toBeDisabled();
    expect(screen.getByRole("listitem")).toHaveTextContent("done");
    expect(container.querySelector("blockquote")).toHaveTextContent("quoted");
    const code = container.querySelector("pre");
    expect(code).toHaveTextContent("const n = 1");
    expect(code).toHaveClass("overflow-x-auto");
  });

  it("scrolls a wide table inside the artifact pane", async () => {
    const columns = Array.from({ length: 12 }, (_, index) => `C${index + 1}`);
    const wide = [
      `| ${columns.join(" | ")} |`,
      `| ${columns.map(() => "---").join(" | ")} |`,
      `| ${columns.map(() => "wide-cell-value").join(" | ")} |`,
    ].join("\n");
    seedItem("plain", wide, "line one\nline two");
    renderApp(`/items/${itemId}`);

    const region = await screen.findByRole("region", { name: "Artifact" });
    const table = await within(region).findByRole("table");
    expect(within(table).getAllByRole("columnheader")).toHaveLength(12);
    const scroller = table.parentElement;
    expect(scroller).toHaveClass("overflow-x-auto", "min-w-0");
    expect(scroller).not.toBe(document.body);
    expect(scroller).not.toBe(document.documentElement);
    expect(region).toHaveClass("min-w-0");
    const message = screen.getByText(/line one/).closest("p");
    expect(message?.querySelector("br")).not.toBeNull();
  });
});

describe("markdown preview", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("previews the submit dialog and keeps the typed text", async () => {
    seedItem("plain", null, "Hello");
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Submit artifact" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit artifact",
    });
    const preview = within(dialog).getByRole("tab", { name: "Preview" });
    preview.focus();
    expect(preview).toHaveFocus();
    await user.type(within(dialog).getByLabelText("Content"), "**bold**");
    await user.click(preview);
    expect(within(dialog).getByText("bold").tagName).toBe("STRONG");
    await user.click(within(dialog).getByRole("tab", { name: "Write" }));
    expect(within(dialog).getByLabelText("Content")).toHaveValue("**bold**");
  });

  it("previews an empty description as nothing to preview", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    expect(
      within(dialog).getByRole("tab", { name: "Write" }),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole("tab", { name: "Preview" }));
    expect(within(dialog).getByText("Nothing to preview")).toBeInTheDocument();
  });

  it("sends the typed description unchanged", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    const seen: unknown[] = [];
    const listener = ({ request }: { request: Request }) => {
      const url = new URL(request.url);
      if (request.method !== "POST" || url.pathname !== "/api/items") return;
      void request
        .clone()
        .json()
        .then((body) => {
          seen.push(body);
        });
    };
    server.events.on("request:start", listener);
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.type(within(dialog).getByLabelText("Description"), "## A");
    await user.click(within(dialog).getByRole("tab", { name: "Preview" }));
    expect(
      within(dialog).getByRole("heading", { level: 2, name: "A" }),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole("tab", { name: "Write" }));
    expect(within(dialog).getByLabelText("Description")).toHaveValue("## A");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));
    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0]).toMatchObject({
      title: "Rate-limit login",
      description: "## A",
    });
    server.events.removeListener("request:start", listener);
  });

  it("previews the conversation composer and keeps the typed text", async () => {
    seedItem("plain", "Current draft", "Hello");
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await screen.findByRole("complementary", {
      name: "Conversation",
    });
    await user.type(within(aside).getByLabelText("Message"), "**bold**");
    await user.click(within(aside).getByRole("button", { name: "Preview" }));
    expect(within(aside).getByText("bold").tagName).toBe("STRONG");
    await user.click(within(aside).getByRole("button", { name: "Write" }));
    expect(within(aside).getByLabelText("Message")).toHaveValue("**bold**");
  });
});

const headingSource = [
  "# Title",
  "",
  "## Section",
  "",
  "### Detail",
  "",
  "#### Fine",
  "",
  "##### Finer",
  "",
  "###### Finest",
].join("\n");

const fieldTable = [
  "| Field | Content |",
  "| --- | --- |",
  "| Component | web |",
  "| Status | Draft |",
].join("\n");

const emptyHeaderTable = [
  "|  |  |",
  "| --- | --- |",
  "| Component | web |",
].join("\n");

const namedTable = [
  "| Name | Value |",
  "| --- | --- |",
  "| Component | web |",
].join("\n");

const threeColTable = [
  "| A | B | C |",
  "| --- | --- | --- |",
  "| 1 | 2 | 3 |",
].join("\n");

function eightColTable() {
  const columns = Array.from({ length: 8 }, (_, index) => `C${index + 1}`);
  return [
    `| ${columns.join(" | ")} |`,
    `| ${columns.map(() => "---").join(" | ")} |`,
    `| ${columns.map((name) => `${name}-wide-cell-value`).join(" | ")} |`,
  ].join("\n");
}

function fontSizeToken(element: HTMLElement): string {
  return (
    [...element.classList].find((name) =>
      /^text-(xs|sm|base|lg|xl|[2-9]xl)$/.test(name),
    ) ?? ""
  );
}

function spacingToken(element: HTMLElement, prefix: "mt" | "mb"): number {
  const token = [...element.classList].find((name) =>
    name.startsWith(`${prefix}-`),
  );
  return token ? Number(token.slice(prefix.length + 1)) : 0;
}

function sizeRank(token: string): number {
  return [
    "text-xs",
    "text-sm",
    "text-base",
    "text-lg",
    "text-xl",
    "text-2xl",
    "text-3xl",
  ].indexOf(token);
}

function labelPairs(root: HTMLElement): [string, string][] {
  const list = root.querySelector("[data-label-table]");
  if (!list) return [];
  return [...list.querySelectorAll(":scope > div")].map((row) => [
    row.querySelector("dt")?.textContent ?? "",
    row.querySelector("dd")?.textContent ?? "",
  ]);
}

async function openDocument() {
  await waitFor(() => {
    const pane = screen.getByRole("region", { name: "Document" });
    expect(pane.querySelector("[data-markdown='document']")).not.toBeNull();
  });
  return screen.getByRole("region", { name: "Document" });
}

function expectWrappedTable(table: HTMLElement) {
  const header = within(table).getAllByRole("columnheader")[0];
  const cell = within(table).getAllByRole("cell")[0];
  expect(header).toBeDefined();
  expect(cell).toBeDefined();
  expect(header).not.toHaveClass("whitespace-nowrap");
  expect(cell).not.toHaveClass("whitespace-nowrap");
  expect(header).toHaveClass("min-w-[12ch]", "break-words");
  expect(cell).toHaveClass("min-w-[12ch]", "break-words");
  expect(header).not.toHaveClass("border");
  expect(cell).not.toHaveClass("border");
  const row = header?.closest("tr");
  expect(row).toHaveClass("border-b", "border-border");
  expect(table).not.toHaveClass("border");
  const scroller = table.parentElement;
  expect(scroller).toHaveClass("overflow-x-auto", "min-w-0");
}

describe("document markdown", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("DOC-01 DOC-02 gives document headings distinct sizes and keeps the title", async () => {
    seedItem("plain", headingSource, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    const h1 = within(pane).getByRole("heading", { level: 1, name: "Title" });
    const h2 = within(pane).getByRole("heading", { level: 2, name: "Section" });
    const h3 = within(pane).getByRole("heading", { level: 3, name: "Detail" });
    const h4 = within(pane).getByRole("heading", { level: 4, name: "Fine" });
    expect(h1).toBeVisible();
    expect(sizeRank(fontSizeToken(h1))).toBeGreaterThan(
      sizeRank(fontSizeToken(h2)),
    );
    expect(sizeRank(fontSizeToken(h2))).toBeGreaterThan(
      sizeRank(fontSizeToken(h3)),
    );
    expect(sizeRank(fontSizeToken(h3))).toBeGreaterThan(
      sizeRank(fontSizeToken(h4)),
    );
    for (const heading of [h1, h2, h3, h4]) {
      expect(spacingToken(heading, "mt")).toBeGreaterThan(
        spacingToken(heading, "mb"),
      );
    }
  });

  it("DOC-01 keeps a document without headings readable", async () => {
    seedItem("plain", "Just a paragraph of stored text.", "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(
      within(pane).getByText("Just a paragraph of stored text."),
    ).toBeVisible();
    expect(within(pane).queryByRole("heading")).not.toBeInTheDocument();
  });

  it("DOC-05 shows a leading Field Content table as labels without the header", async () => {
    seedItem("plain", fieldTable, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(within(pane).queryByRole("table")).not.toBeInTheDocument();
    expect(labelPairs(pane)).toEqual([
      ["Component", "web"],
      ["Status", "Draft"],
    ]);
  });

  it("DOC-05 shows a leading table with an empty header as labels without the header", async () => {
    seedItem("plain", emptyHeaderTable, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(within(pane).queryByRole("table")).not.toBeInTheDocument();
    expect(labelPairs(pane)).toEqual([["Component", "web"]]);
  });

  it("DOC-05 keeps Name and Value as the first label row", async () => {
    seedItem("plain", namedTable, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(labelPairs(pane)).toEqual([
      ["Name", "Value"],
      ["Component", "web"],
    ]);
  });

  it("DOC-05 treats a Field Content table after the document title as labels", async () => {
    seedItem("plain", `# Title\n\n${fieldTable}`, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(
      within(pane).getByRole("heading", { level: 1, name: "Title" }),
    ).toBeVisible();
    expect(within(pane).queryByRole("table")).not.toBeInTheDocument();
    expect(labelPairs(pane)).toEqual([
      ["Component", "web"],
      ["Status", "Draft"],
    ]);
  });

  it("DOC-05 keeps a two-column table after a paragraph as a table", async () => {
    seedItem("plain", `Intro paragraph.\n\n${fieldTable}`, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(pane.querySelector("[data-label-table]")).toBeNull();
    const table = within(pane).getByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((cell) => cell.textContent),
    ).toEqual(["Field", "Content"]);
  });

  it("DOC-05 keeps a three-column table first as a table", async () => {
    seedItem("plain", threeColTable, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(pane.querySelector("[data-label-table]")).toBeNull();
    expect(within(pane).getByRole("table")).toBeInTheDocument();
    expect(within(pane).getAllByRole("columnheader")).toHaveLength(3);
  });

  it("DOC-03 DOC-04 wraps document tables and keeps columns at least 12ch", async () => {
    seedItem("plain", eightColTable(), "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    const table = within(pane).getByRole("table");
    expect(within(table).getAllByRole("columnheader")).toHaveLength(8);
    expectWrappedTable(table);
  });

  it("DOC-06 limits document text to 90ch", async () => {
    seedItem(
      "plain",
      "A paragraph that should stay within a readable line length.",
      "Hello",
    );
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    const markdown = pane.querySelector("[data-markdown='document']");
    expect(markdown).toHaveClass("max-w-[90ch]", "w-full");
  });

  it("DOC-07 keeps description headings and tables in the baseline layout", async () => {
    seedItem(`${headingSource}\n\n${fieldTable}`, "plain", "Hello");
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: "Title",
    });
    expect(heading).toHaveClass("font-medium", "tracking-tight");
    expect(heading).not.toHaveClass("text-3xl");
    const table = screen.getByRole("table");
    expect(table.closest("[data-markdown='prose']")).not.toBeNull();
    expect(document.querySelector("[data-label-table]")).toBeNull();
    expectWrappedTable(table);
  });

  it("DOC-03 DOC-07 wraps a table in a message and keeps it a table", async () => {
    seedItem("plain", "plain", fieldTable);
    renderApp(`/items/${itemId}`);
    const table = await screen.findByRole("table");
    expect(table.closest("[data-markdown='prose']")).not.toBeNull();
    expect(document.querySelector("[data-label-table]")).toBeNull();
    expectWrappedTable(table);
  });

  it("DOC-07 keeps form preview headings and tables in the baseline layout", async () => {
    seedItem("plain", "Current draft", "Hello");
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(
      await screen.findByRole("button", { name: "Document actions" }),
    );
    await user.click(
      await screen.findByRole("menuitem", { name: "Submit new version" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Submit new version",
    });
    await user.click(within(dialog).getByLabelText("Content"));
    await user.paste(`${headingSource}\n\n${fieldTable}`);
    await user.click(within(dialog).getByRole("tab", { name: "Preview" }));
    const heading = within(dialog).getByRole("heading", {
      level: 1,
      name: "Title",
    });
    expect(heading).not.toHaveClass("text-3xl");
    const table = within(dialog).getByRole("table");
    expect(dialog.querySelector("[data-label-table]")).toBeNull();
    expectWrappedTable(table);
  });

  it("DOC-08 keeps stored text, code, links, and raw HTML unchanged", async () => {
    const source = [
      "# Title",
      "",
      "See [docs](https://example.com) and `code`.",
      "",
      "```",
      "wide code block that should scroll sideways when it is long",
      "```",
      "",
      "<script>window.hacked=3</script>",
    ].join("\n");
    seedItem("plain", source, "Hello");
    renderApp(`/items/${itemId}`);
    const pane = await openDocument();
    expect(
      within(pane).getByRole("heading", { level: 1, name: "Title" }),
    ).toBeVisible();
    const link = within(pane).getByRole("link", { name: "docs" });
    expect(link).toHaveAttribute("href", "https://example.com");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    const code = pane.querySelector("pre");
    expect(code).toHaveClass("overflow-x-auto");
    expect(code).toHaveTextContent(
      "wide code block that should scroll sideways when it is long",
    );
    expect(pane.querySelector("script")).toBeNull();
    expect(pane).toHaveTextContent("<script>window.hacked=3</script>");
    expect(db.artifacts[itemId]?.[0]?.content).toBe(source);
  });
});
