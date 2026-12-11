import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";

function cardLines(cards: HTMLElement[]) {
  return cards.map((card) =>
    [...card.querySelectorAll("p, h2")]
      .map((node) => node.textContent)
      .join(" "),
  );
}

function station(position: number, name: string, artifact: string): Station {
  return {
    id: `station-${position}`,
    name,
    artifact,
    position,
    createdAt,
  };
}

describe("line page", () => {
  it("shows the empty line and an add button", async () => {
    db.authenticated = true;
    renderApp("/line");

    expect(
      await screen.findByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Line" })).toBeInTheDocument();
    expect(screen.getByText("Stations")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add your first station" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("shows station cards, arrows, and add controls in position order", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Input", "Input entry"),
      station(2, "Proposed change", "change"),
      station(3, "Spec", "Spec page"),
    ];
    renderApp("/line");

    const cards = await screen.findAllByRole("article");
    expect(cardLines(cards)).toEqual([
      "1 Input Input entry",
      "2 Proposed change change",
      "3 Spec Spec page",
    ]);
    expect(screen.getAllByText("→")).toHaveLength(2);
    expect(
      screen.getByRole("button", { name: /^Add station$/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add station at position 1" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 3" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 4" }),
    ).toBeInTheDocument();

    const spec = screen.getByRole("article", { name: "Spec" });
    expect(spec).toHaveTextContent("3");
    expect(spec).toHaveTextContent("Spec page");
    expect(spec.textContent).not.toMatch(/builder|inspector|review/i);
  });

  it("keeps every card on one sideways-scrolling row", async () => {
    db.authenticated = true;
    Object.defineProperty(window, "innerWidth", {
      configurable: true,
      value: 600,
    });
    db.stations = Array.from({ length: 20 }, (_, index) =>
      station(index + 1, `Station ${index + 1}`, `Artifact ${index + 1}`),
    );
    renderApp("/line");

    const region = await screen.findByRole("region", { name: "Assembly line" });
    expect(region).toHaveClass("overflow-x-auto");
    const list = within(region).getByRole("list");
    expect(list).toHaveClass("flex-nowrap");
    expect(list.className).not.toMatch(/\bflex-wrap\b/);
    const cards = within(region).getAllByRole("article");
    expect(cards).toHaveLength(20);
    expect(cards[19]).toHaveTextContent("20");
    expect(cards[19]).toHaveTextContent("Station 20");
    expect(cards[19]).toHaveTextContent("Artifact 20");
  });

  it("prefills position from Add station and from a plus between cards", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Input", "Input entry"),
      station(2, "Proposed change", "change"),
      station(3, "Spec", "Spec page"),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: /^Add station$/ }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Add station" });
    expect(within(dialog).getByLabelText("Name")).toHaveValue("");
    expect(within(dialog).getByLabelText("Artifact")).toHaveValue("");
    expect(within(dialog).getByLabelText("Position")).toHaveValue("4");
    expect(
      within(dialog).getByRole("option", { name: "4 (end)" }),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    await user.click(
      screen.getByRole("button", { name: "Add station at position 3" }),
    );
    expect(await screen.findByLabelText("Position")).toHaveValue("3");
    expect(screen.getByLabelText("Name")).toHaveValue("");
    expect(screen.getByLabelText("Artifact")).toHaveValue("");
  });

  it("closes the dialog on cancel without creating a station", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Input", "Input entry")];
    let posts = 0;
    server.use(
      http.post("/api/stations", () => {
        posts += 1;
        return HttpResponse.json(station(2, "Review", "notes"), {
          status: 201,
        });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: /^Add station$/ }),
    );
    await user.type(await screen.findByLabelText("Name"), "Review");
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(posts).toBe(0);
    expect(screen.getAllByRole("article")).toHaveLength(1);
  });

  it("adds a station, renumbers the line, and focuses the new card", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Input", "Input entry"),
      station(2, "Proposed change", "change"),
      station(3, "Spec", "Spec page"),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: /^Add station$/ }),
    );
    await user.type(await screen.findByLabelText("Name"), "Implementation");
    await user.type(screen.getByLabelText("Artifact"), "Pull request");
    await user.selectOptions(screen.getByLabelText("Position"), "2");
    await user.click(screen.getByRole("button", { name: /^Add$/ }));

    const card = await screen.findByRole("article", { name: "Implementation" });
    await waitFor(() => expect(card).toHaveFocus());
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    const cards = screen.getAllByRole("article");
    expect(cardLines(cards)).toEqual([
      "1 Input Input entry",
      "2 Implementation Pull request",
      "3 Proposed change change",
      "4 Spec Spec page",
    ]);
  });

  it("keeps the dialog open and shows a duplicate-name error", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Input", "Input entry"),
      station(2, "Proposed change", "change"),
      station(3, "Spec", "Spec page"),
    ];
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(
      await screen.findByRole("button", { name: /^Add station$/ }),
    );
    await user.type(await screen.findByLabelText("Name"), "spec");
    await user.type(screen.getByLabelText("Artifact"), "Spec page");
    expect(screen.getByLabelText("Position")).toHaveValue("4");
    await user.click(screen.getByRole("button", { name: /^Add$/ }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "A station with this name already exists.",
    );
    expect(
      screen.getByRole("dialog", { name: "Add station" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveValue("spec");
    expect(screen.getByLabelText("Artifact")).toHaveValue("Spec page");
    expect(screen.getByLabelText("Position")).toHaveValue("4");
    expect(db.stations).toHaveLength(3);
    expect(db.stations.map((item) => item.name)).toEqual([
      "Input",
      "Proposed change",
      "Spec",
    ]);
  });

  it("leaves the board, home, and settings pages as they are", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Inbox - 0" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("No items yet. Add the first one."),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Board" })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add item" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Assemble home" }));
    expect(
      await screen.findByRole("heading", { name: "The line is quiet" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Settings" }));
    expect(
      await screen.findByRole("heading", { name: "Settings" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Display name")).toHaveValue("Ada Lovelace");
  });
});
