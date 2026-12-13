import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Markdown } from "@/lib/markdown";

function renderMarkdown(source: string) {
  return render(<Markdown source={source} />);
}

describe("markdown", () => {
  it("renders headings as h2 through h6", () => {
    renderMarkdown(
      "# One\n## Two\n### Three\n#### Four\n##### Five\n###### Six",
    );

    expect(
      screen.getByRole("heading", { level: 2, name: "One" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 3, name: "Two" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 4, name: "Three" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 5, name: "Four" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 6, name: "Five" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 6, name: "Six" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("heading", { level: 1 })).not.toBeInTheDocument();
  });

  it("renders paragraphs, line breaks, lists, quotes, and code", () => {
    const { container } = renderMarkdown(
      [
        "alpha",
        "beta",
        "",
        "- **bold item**",
        "- `code item`",
        "",
        "1. first",
        "2. second",
        "",
        "> quoted line",
        "",
        "```",
        "**not bold**",
        "<em>not html</em>",
        "```",
        "",
        "A `literal **star**` word",
      ].join("\n"),
    );

    const paragraph = container.querySelector("p");
    expect(paragraph?.querySelector("br")).toBeInTheDocument();
    expect(paragraph).toHaveTextContent("alphabeta");
    const lists = container.querySelectorAll("ul, ol");
    expect(lists[0]?.tagName).toBe("UL");
    expect(lists[0]?.querySelector("strong")).toHaveTextContent("bold item");
    expect(lists[0]?.querySelector("code")).toHaveTextContent("code item");
    expect(lists[1]?.tagName).toBe("OL");
    expect(lists[1]).toHaveTextContent("first");
    expect(lists[1]).toHaveTextContent("second");
    expect(container.querySelector("blockquote")).toHaveTextContent(
      "quoted line",
    );
    const fence = container.querySelector("pre code");
    expect(fence).toHaveTextContent("**not bold**");
    expect(fence).toHaveTextContent("<em>not html</em>");
    expect(fence?.querySelector("strong, em")).toBeNull();
    expect(screen.getByText("literal **star**").tagName).toBe("CODE");
    expect(container.querySelector("p strong")).toBeNull();
  });

  it("renders bold, italic, links, and autolinks", () => {
    renderMarkdown(
      [
        "This is **bold** and *italic* and __strong__ and _em_.",
        "",
        "[Docs](https://example.com/docs)",
        "",
        "See https://example.com/auto and mailto:ada@example.com.",
        "",
        "<https://example.com/angle>",
      ].join("\n"),
    );

    expect(screen.getByText("bold").tagName).toBe("STRONG");
    expect(screen.getByText("strong").tagName).toBe("STRONG");
    expect(screen.getByText("italic").tagName).toBe("EM");
    expect(screen.getByText("em").tagName).toBe("EM");

    for (const name of [
      "Docs",
      "https://example.com/auto",
      "mailto:ada@example.com",
      "https://example.com/angle",
    ]) {
      const link = screen.getByRole("link", { name });
      expect(link).toHaveAttribute("target", "_blank");
      expect(link).toHaveAttribute("rel", "noopener noreferrer");
    }
    expect(screen.getByRole("link", { name: "Docs" })).toHaveAttribute(
      "href",
      "https://example.com/docs",
    );
    expect(
      screen.getByRole("link", { name: "https://example.com/auto" }),
    ).toHaveAttribute("href", "https://example.com/auto");
    expect(
      screen.getByRole("link", { name: "mailto:ada@example.com" }),
    ).toHaveAttribute("href", "mailto:ada@example.com");
  });

  it("shows raw HTML as text and refuses unsafe links", () => {
    const { container } = renderMarkdown(
      [
        '<script>alert(1)</script><img src="x" onerror="alert(1)">',
        "",
        "[click](javascript:alert(1))",
        "",
        "[click](JavaScript:alert(1))",
        "",
        "[data](data:text/html,hi)",
        "",
        "javascript:alert(1)",
      ].join("\n"),
    );

    expect(container.querySelector("script, img")).toBeNull();
    expect(container).toHaveTextContent("<script>alert(1)</script>");
    expect(container).toHaveTextContent('onerror="alert(1)"');
    expect(screen.getAllByText("click")).toHaveLength(2);
    expect(screen.getByText("data")).toBeInTheDocument();
    expect(screen.getByText("javascript:alert(1)")).toBeInTheDocument();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(container.querySelector("[href^='javascript:']")).toBeNull();
    expect(container.innerHTML).not.toContain('href="javascript:');
  });
});
