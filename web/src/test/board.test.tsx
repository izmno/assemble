import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

describe("board", () => {
  it("shows an empty inbox and the add button", async () => {
    db.authenticated = true;
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add item" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("No items yet. Add the first one."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Nothing to review/)).not.toBeInTheDocument();
  });

  it("lists item cards newest first", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "new",
        title: "Rate-limit login",
        description: "Too many tries on the login form.",
        source: "https://example.com/x",
        createdAt: minutesAgo(2),
      },
      {
        id: "old",
        title: "Dark mode for the board",
        description: null,
        source: null,
        createdAt: minutesAgo(60 * 26),
      },
    ];
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    const cards = screen.getAllByRole("button", { name: /Ada Lovelace -/ });
    expect(cards[0]).toHaveTextContent("Rate-limit login");
    expect(cards[0]).toHaveTextContent("Ada Lovelace - 2 min ago");
    expect(cards[1]).toHaveTextContent("Dark mode for the board");
    expect(screen.queryByText(/Nothing to review/)).not.toBeInTheDocument();
  });

  it("keeps add disabled until the title has text, and escape does not create", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));

    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    const submit = within(dialog).getByRole("button", { name: "Add item" });
    expect(submit).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Title"), "   ");
    expect(submit).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    expect(submit).toBeEnabled();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("cancel closes the dialog without creating an item", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("adds a card at the top of inbox without leaving the page", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "old",
        title: "Dark mode for the board",
        description: null,
        source: null,
        createdAt: minutesAgo(60),
      },
    ];
    const user = userEvent.setup();
    renderApp("/board");
    expect(
      await screen.findByRole("heading", { name: "Inbox - 1" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.type(
      within(dialog).getByLabelText("Description"),
      "Too many tries on the login form.",
    );
    await user.type(
      within(dialog).getByLabelText("Source link"),
      "https://example.com/x",
    );
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "Inbox - 2" }),
    ).toBeInTheDocument();
    const cards = screen.getAllByRole("button", { name: /Ada Lovelace -/ });
    expect(cards[0]).toHaveTextContent("Rate-limit login");
    expect(cards[1]).toHaveTextContent("Dark mode for the board");
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
  });

  it("keeps the dialog and the entered values when save fails", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Bad link");
    await user.type(
      within(dialog).getByLabelText("Source link"),
      "javascript:alert(1)",
    );
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(await within(dialog).findByRole("alert")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Title")).toHaveValue("Bad link");
    expect(within(dialog).getByLabelText("Source link")).toHaveValue(
      "javascript:alert(1)",
    );
    expect(
      screen.getByRole("dialog", { name: "Add item" }),
    ).toBeInTheDocument();
    expect(db.items).toHaveLength(0);
  });

  it("keeps the dialog open when the network fails", async () => {
    db.authenticated = true;
    server.use(http.post("/api/items", () => HttpResponse.error()));
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.type(within(dialog).getByLabelText("Title"), "Rate-limit login");
    await user.click(within(dialog).getByRole("button", { name: "Add item" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      /could not add the item/i,
    );
    expect(within(dialog).getByLabelText("Title")).toHaveValue(
      "Rate-limit login",
    );
  });

  it("opens a read-only detail panel", async () => {
    db.authenticated = true;
    db.items = [
      {
        id: "new",
        title: "Rate-limit login",
        description: "Too many tries on the login form.",
        source: "https://example.com/x",
        createdAt: minutesAgo(2),
      },
    ];
    const user = userEvent.setup();
    renderApp("/board");
    await user.click(
      await screen.findByRole("button", { name: /Rate-limit login/ }),
    );

    const panel = await screen.findByRole("dialog", {
      name: "Rate-limit login",
    });
    expect(
      within(panel).getByText("Too many tries on the login form."),
    ).toBeInTheDocument();
    const link = within(panel).getByRole("link", {
      name: "https://example.com/x",
    });
    expect(link).toHaveAttribute("href", "https://example.com/x");
    expect(link).toHaveAttribute("target", "_blank");
    expect(
      within(panel).getByText(/Ada Lovelace - 2 min ago/),
    ).toBeInTheDocument();
    expect(
      within(panel).queryByRole("button", { name: /edit|move|delete/i }),
    ).not.toBeInTheDocument();
  });
});

describe("preserved pages", () => {
  it("still renders the line page", async () => {
    db.authenticated = true;
    renderApp("/line");
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
  });
});
