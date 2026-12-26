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
