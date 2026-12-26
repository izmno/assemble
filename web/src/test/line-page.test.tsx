import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-11T21:00:00.000Z";

function station(position: number, name: string, artifact: string): Station {
  return {
    id: `station-${position}`,
    name,
    artifact,
    position,
    createdAt,
  };
}

function partLabels(card: HTMLElement) {
  return within(card)
    .getAllByRole("heading", { level: 3 })
    .map((node) => node.textContent);
}

function stationNames() {
  return screen
    .getAllByRole("article")
    .map((card) => within(card).getByRole("heading", { level: 2 }).textContent);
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

  it("WEB-ROW-01 shows vertical station rows and insert buttons without arrows", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal"),
      station(2, "Spec", "Spec document"),
    ];
    renderApp("/line");

    const proposal = await screen.findByRole("article", { name: "Proposal" });
    const spec = screen.getByRole("article", { name: "Spec" });
    expect(stationNames()).toEqual(["Proposal", "Spec"]);
    expect(
      proposal.compareDocumentPosition(spec) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(screen.queryByText("→")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /^Add station$/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add station at position 1" }),
    ).not.toBeInTheDocument();
    const insertBetween = screen.getByRole("button", {
      name: "Add station at position 2",
    });
    const insertAfter = screen.getByRole("button", {
      name: "Add station at position 3",
    });
    expect(
      proposal.compareDocumentPosition(insertBetween) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      insertBetween.compareDocumentPosition(spec) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      spec.compareDocumentPosition(insertAfter) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const list = screen.getByRole("region", { name: "Assembly line" });
    expect(within(list).getByRole("list").className).toContain("flex-col");
  });

  it("WEB-ROW-02 shows position, name, WIP marker, Configure, and the actions menu", async () => {
    db.authenticated = true;
    db.stations = [
      {
        ...station(1, "Proposal", "Change proposal"),
        wipLimit: 2,
      },
    ];
    db.items = [
      {
        id: "one",
        title: "one",
        description: null,
        source: null,
        createdAt,
        stationId: "station-1",
        statusChangedAt: createdAt,
        status: "in_progress",
      },
      {
        id: "two",
        title: "two",
        description: null,
        source: null,
        createdAt,
        stationId: "station-1",
        statusChangedAt: createdAt,
        status: "in_progress",
      },
    ];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const header = card.firstElementChild;
    expect(header).toBeInstanceOf(HTMLElement);
    const rowHeader = header as HTMLElement;
    expect(await within(rowHeader).findByText("(!)")).toBeInTheDocument();
    expect(within(rowHeader).getByText("1")).toBeInTheDocument();
    expect(
      within(rowHeader).getByRole("heading", { level: 2, name: "Proposal" }),
    ).toBeInTheDocument();
    expect(
      within(rowHeader).getByRole("button", { name: "Configure" }),
    ).toBeInTheDocument();
    expect(
      within(rowHeader).getByRole("button", { name: "Actions for Proposal" }),
    ).toBeInTheDocument();
  });

  it("WEB-ROW-03 renders TAKES, WORKER, MAKES, and REVIEWED BY in order", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "Change proposal")];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(partLabels(card)).toEqual([
      "TAKES",
      "WORKER",
      "MAKES",
      "REVIEWED BY",
    ]);
  });

  it("WEB-ROW-04 shows Inbox item then the previous station artifact in TAKES", async () => {
    db.authenticated = true;
    db.stations = [
      station(1, "Proposal", "Change proposal"),
      station(2, "Spec", "Spec document"),
    ];
    renderApp("/line");

    const proposal = await screen.findByRole("article", { name: "Proposal" });
    const spec = screen.getByRole("article", { name: "Spec" });
    const proposalTakes = within(proposal).getByRole("heading", {
      name: "TAKES",
    }).parentElement;
    const specTakes = within(spec).getByRole("heading", {
      name: "TAKES",
    }).parentElement;
    expect(proposalTakes).toHaveTextContent("Inbox item");
    expect(specTakes).toHaveTextContent("Change proposal");
  });

  it("WEB-ROW-05 shows the station artifact in MAKES", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "Change proposal")];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const makes = within(card).getByRole("heading", {
      name: "MAKES",
    }).parentElement;
    expect(makes).toHaveTextContent("Change proposal");
  });

  it("WEB-ROW-01 WEB-ROW-04 WEB-ROW-10 covers a single station on the line", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "Change proposal")];
    const user = userEvent.setup();
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    expect(
      within(card).getByRole("heading", { name: "TAKES" }).parentElement,
    ).toHaveTextContent("Inbox item");
    expect(
      screen.queryByRole("button", { name: "Add station at position 1" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add station at position 2" }),
    ).toBeInTheDocument();
    expect(
      screen.getAllByRole("button", { name: /Add station at position/ }),
    ).toHaveLength(1);

    await user.click(
      screen.getByRole("button", { name: "Actions for Proposal" }),
    );
    const menu = await screen.findByRole("menu");
    expect(
      within(menu).getByRole("menuitem", { name: "Move up" }),
    ).toHaveAttribute("aria-disabled", "true");
    expect(
      within(menu).getByRole("menuitem", { name: "Move down" }),
    ).toHaveAttribute("aria-disabled", "true");
  });

  it("WEB-ROW-11 stacks the four parts in one column below the md breakpoint", async () => {
    db.authenticated = true;
    db.stations = [station(1, "Proposal", "Change proposal")];
    renderApp("/line");

    const card = await screen.findByRole("article", { name: "Proposal" });
    const body = within(card).getByRole("heading", { name: "TAKES" })
      .parentElement?.parentElement;
    expect(body?.className).toContain("grid-cols-1");
    expect(body?.className).toContain("md:grid-cols-4");
  });

  it("keeps every station in a vertical list", async () => {
    db.authenticated = true;
    db.stations = Array.from({ length: 20 }, (_, index) =>
      station(index + 1, `Station ${index + 1}`, `Artifact ${index + 1}`),
    );
    renderApp("/line");

    const region = await screen.findByRole("region", { name: "Assembly line" });
    const list = within(region).getByRole("list");
    expect(list.className).toContain("flex-col");
    expect(list.className).not.toMatch(/\bflex-nowrap\b/);
    const cards = within(region).getAllByRole("article");
    expect(cards).toHaveLength(20);
    expect(cards[19]).toHaveTextContent("20");
    expect(cards[19]).toHaveTextContent("Station 20");
    expect(cards[19]).toHaveTextContent("Artifact 20");
  });

  it("prefills position from Add station and from a plus between rows", async () => {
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
    expect(stationNames()).toEqual([
      "Input",
      "Implementation",
      "Proposed change",
      "Spec",
    ]);
    expect(
      within(screen.getByRole("article", { name: "Implementation" })).getByText(
        "2",
      ),
    ).toBeInTheDocument();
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
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Settings" }));
    expect(
      await screen.findByRole("heading", { name: "Settings" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Display name")).toHaveValue("Ada Lovelace");
  });

  it("sends Assemble home to the Line and keeps Back on the previous page", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    const { router } = renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Assemble home" }));
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line");

    act(() => {
      router.history.back();
    });
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
  });
});
