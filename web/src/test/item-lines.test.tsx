import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import type { Line, Project, Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { openDetailsTab } from "./details";
import { chooseItemAction } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const itemId = "item-120";

const mainLine: Line = { id: "line-main", name: "Main line", createdAt };
const groundLine: Line = {
  id: "line-ground",
  name: "Groundwork line",
  createdAt,
};

function station(
  id: string,
  name: string,
  position: number,
  lineId: string,
): Station {
  return { id, name, artifact: name, position, lineId, createdAt };
}

function project(id: string, name: string, lineId: string | null): Project {
  return { id, name, description: null, lineId, createdAt };
}

function item(
  id: string,
  title: string,
  extra: Partial<MockItem> = {},
): MockItem {
  return {
    id,
    title,
    description: null,
    source: null,
    createdAt,
    status: extra.status ?? "in_progress",
    statusChangedAt: createdAt,
    number: extra.number ?? 120,
    ...extra,
  };
}

function seedTwoLines(items: MockItem[]) {
  db.authenticated = true;
  db.lines = [mainLine, groundLine];
  db.stations = [
    station("spec", "Spec", 1, mainLine.id),
    station("build", "Build", 1, groundLine.id),
    station("release", "Release", 2, groundLine.id),
  ];
  db.projects = [
    project("groundwork", "Groundwork", groundLine.id),
    project("assemble", "Assemble", mainLine.id),
  ];
  db.items = items;
}

function seedOneLine(items: MockItem[]) {
  db.authenticated = true;
  db.lines = [mainLine];
  db.stations = [
    station("build", "Build", 1, mainLine.id),
    station("release", "Release", 2, mainLine.id),
  ];
  db.projects = [project("assemble", "Assemble", null)];
  db.items = items;
}

function lineageNames() {
  const nav = screen.getByRole("navigation", { name: "Lineage" });
  return within(nav)
    .getAllByRole("button")
    .map((button) => button.getAttribute("aria-label"));
}

beforeEach(() => {
  setViewportWidth(1280);
});

describe("items on their own line", () => {
  it("WEB-ITM-01 shows the item's line and uses the project line in the Inbox", async () => {
    seedTwoLines([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        project: { id: "groundwork", name: "Groundwork" },
      }),
    ]);
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: "build",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    const stationed = renderApp(`/items/${itemId}`);
    await screen.findByRole("navigation", { name: "Lineage" });
    expect(lineageNames()).toEqual(["Build, In progress", "Release"]);
    expect(screen.queryByRole("button", { name: "Spec" })).toBeNull();
    stationed.unmount();

    seedTwoLines([
      item(itemId, "Inbox work", {
        stationId: null,
        project: { id: "groundwork", name: "Groundwork" },
      }),
    ]);
    renderApp(`/items/${itemId}`);
    await screen.findByRole("navigation", { name: "Lineage" });
    expect(lineageNames()).toEqual(["Build", "Release"]);
    expect(
      await screen.findByRole("button", { name: "Write the Build artifact" }),
    ).toBeInTheDocument();
  });

  it("WEB-ITM-02 keeps the old line after the project switches", async () => {
    seedTwoLines([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        status: "awaiting_review",
        project: { id: "assemble", name: "Assemble" },
      }),
    ]);
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: "build",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("navigation", { name: "Lineage" });
    expect(lineageNames()).toEqual(["Build, Awaiting review", "Release"]);
    expect(
      await screen.findByRole("button", {
        name: "Approve and move to Release",
      }),
    ).toBeEnabled();
  });

  it("WEB-ITM-03 offers only earlier stations of the item's own line", async () => {
    const user = userEvent.setup();
    seedTwoLines([
      item(itemId, "Rate-limit login", {
        stationId: "release",
        status: "awaiting_review",
        project: { id: "groundwork", name: "Groundwork" },
      }),
    ]);
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: "release",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("button", { name: "Approve and finish" });
    await chooseItemAction(user, "Send back...", "Rate-limit login");
    const dialog = await screen.findByRole("dialog", {
      name: "Send back to an earlier station",
    });
    const options = within(dialog)
      .getByLabelText("Return to")
      .querySelectorAll("option");
    expect([...options].map((option) => option.textContent)).toEqual(["Build"]);
    expect(within(dialog).queryByRole("option", { name: "Spec" })).toBeNull();
  });

  it("WEB-ITM-04 names stations from every line in history, versions, conversation, and links", async () => {
    seedTwoLines([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        project: { id: "groundwork", name: "Groundwork" },
      }),
      item("item-spec", "Main spec", {
        number: 8,
        stationId: "spec",
        status: "done",
      }),
      item("item-build", "Ground build", {
        number: 9,
        stationId: "build",
      }),
    ]);
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: "build",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
      "item-spec": [
        {
          version: 1,
          stationId: "spec",
          type: "text",
          status: "current",
          content: "Spec draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    db.decisions = [
      {
        itemId,
        decision: "approve",
        stationId: "build",
        targetStationId: null,
        artifactVersion: 1,
        comment: null,
        decidedBy: "Ada Lovelace",
        at: "2026-12-02T00:00:00.000Z",
      },
    ];
    db.messages = {
      [itemId]: [
        {
          id: "msg-1",
          stationId: "build",
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Looks good.",
          replyTo: null,
          resolved: false,
          createdAt,
        },
      ],
    };
    db.links = [
      {
        itemId,
        type: "depends_on",
        targetId: "item-spec",
        createdAt,
      },
      {
        itemId,
        type: "depends_on",
        targetId: "item-build",
        createdAt,
      },
    ];
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", { name: "Conversation - Build" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Looks good.")).toBeInTheDocument();
    const artifact = await screen.findByRole("region", { name: "Artifact" });
    expect(within(artifact).getByText("Build")).toBeInTheDocument();
    expect(
      within(artifact).getByRole("combobox", { name: "Version" }),
    ).toBeInTheDocument();

    await openDetailsTab();
    const history = await screen.findByRole("region", { name: "History" });
    expect(
      await within(history).findByText(/Ada Lovelace submitted v1 at Build/),
    ).toBeInTheDocument();
    expect(
      within(history).getByText(/Ada Lovelace approved v1 at Build/),
    ).toBeInTheDocument();
    expect(within(history).queryByText(/unknown station/)).toBeNull();

    const links = await screen.findByRole("region", { name: "Links" });
    expect(await within(links).findByText("Main spec")).toBeInTheDocument();
    expect(within(links).getByText("Spec · Done")).toBeInTheDocument();
    expect(within(links).getByText("Ground build")).toBeInTheDocument();
    expect(within(links).getByText("Build · In progress")).toBeInTheDocument();
    expect(within(links).queryByText(/Unknown station/)).toBeNull();

    const user = userEvent.setup();
    await user.click(within(links).getByRole("link", { name: /Main spec/ }));
    const specArtifact = await screen.findByRole("region", {
      name: "Artifact",
    });
    expect(await within(specArtifact).findByText("Spec")).toBeInTheDocument();
    expect(
      within(specArtifact).getByRole("combobox", { name: "Version" }),
    ).toBeInTheDocument();
  });

  it("WEB-ITM-05 qualifies station names on the Items list when several lines exist", async () => {
    seedTwoLines([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        project: { id: "groundwork", name: "Groundwork" },
      }),
    ]);
    const many = renderApp("/items");
    const table = await screen.findByRole("table");
    expect(
      await within(table).findByText("Groundwork line, Build"),
    ).toBeInTheDocument();
    const filter = screen.getByRole("combobox", { name: "Station" });
    expect(
      within(filter)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual([
      "All",
      "Inbox",
      "Main line, Spec",
      "Groundwork line, Build",
      "Groundwork line, Release",
    ]);
    many.unmount();

    seedOneLine([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        project: { id: "assemble", name: "Assemble" },
      }),
    ]);
    renderApp("/items");
    const one = await screen.findByRole("table");
    expect(await within(one).findByText("Build")).toBeInTheDocument();
    expect(within(one).queryByText("Main line, Build")).toBeNull();
    expect(
      within(screen.getByRole("combobox", { name: "Station" }))
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["All", "Inbox", "Build", "Release"]);
  });

  it("WEB-ITM-06 lists the chosen project's stations and resets Start at to Inbox", async () => {
    const user = userEvent.setup();
    seedTwoLines([]);
    renderApp("/board");
    await user.click(await screen.findByRole("button", { name: "Add item" }));
    const dialog = await screen.findByRole("dialog", { name: "Add item" });
    await user.selectOptions(
      within(dialog).getByLabelText("Project"),
      "groundwork",
    );
    const startAt = within(dialog).getByLabelText("Start at");
    await waitFor(() =>
      expect(
        within(startAt)
          .getAllByRole("option")
          .map((option) => option.textContent),
      ).toEqual(["Inbox", "Build", "Release"]),
    );
    await user.selectOptions(startAt, "build");
    expect(startAt).toHaveValue("build");

    await user.selectOptions(
      within(dialog).getByLabelText("Project"),
      "assemble",
    );
    expect(startAt).toHaveValue("inbox");
    await waitFor(() =>
      expect(
        within(startAt)
          .getAllByRole("option")
          .map((option) => option.textContent),
      ).toEqual(["Inbox", "Spec"]),
    );
  });

  it("WEB-ITM-07 keeps single-line labels and decision actions unchanged", async () => {
    const user = userEvent.setup();
    seedOneLine([
      item(itemId, "Rate-limit login", {
        stationId: "build",
        status: "awaiting_review",
        project: { id: "assemble", name: "Assemble" },
      }),
    ]);
    db.artifacts = {
      [itemId]: [
        {
          version: 1,
          stationId: "build",
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("navigation", { name: "Lineage" });
    expect(lineageNames()).toEqual(["Build, Awaiting review", "Release"]);
    expect(screen.queryByText(/Main line/)).toBeNull();
    expect(
      await screen.findByRole("button", {
        name: "Approve and move to Release",
      }),
    ).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Request changes" }));
    expect(
      await screen.findByRole("dialog", { name: "Request changes" }),
    ).toBeInTheDocument();
  });
});
