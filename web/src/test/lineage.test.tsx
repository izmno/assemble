import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { ItemFlag, Station } from "@/lib/api/types";
import { formatDayMonth } from "@/lib/format";
import { db, type MockArtifact, resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import { itemHeader } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const sourceId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const created = "2026-12-01T00:00:00.000Z";
const day = new Date(2026, 11, 25, 12, 0, 0).toISOString();
const earlier = "2026-12-08T12:00:00.000Z";
const laterSubmit = "2026-12-26T12:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

// biome-ignore format: the fixture stays on one line
function version(n: number, stationId: string, status: string, content: string, at: string, extra: Partial<MockArtifact> = {}): MockArtifact {
  return { version: n, stationId, type: "text", status, content, note: null, createdBy: "Ada Lovelace", createdAt: at, inspections: [], ...extra };
}

// biome-ignore format: the fixture stays on one line
function back(fromStationId: string, toStationId: string, at: string) {
  return { itemId, title: "Rate-limit login", status: "changes_requested" as const, fromStationId, toStationId, at };
}

function flag(id: string, message: string, at: string): ItemFlag {
  return {
    id,
    kind: "upstream_changed",
    message,
    sourceItemId: sourceId,
    reason: "new_version",
    at,
  };
}

function seed(
  extra: {
    stationId?: string | null;
    status?: string;
    flags?: ItemFlag[];
  } = {},
) {
  db.authenticated = true;
  db.stations = [
    station(buildId, "Build", 3),
    station(inputId, "Input", 1),
    station(specId, "Spec", 2),
  ];
  const stationId = extra.stationId === undefined ? specId : extra.stationId;
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId,
      status: extra.status ?? "in_progress",
      statusChangedAt: created,
      flags: extra.flags,
    },
    {
      id: sourceId,
      title: "Board stations",
      description: null,
      source: null,
      createdAt: created,
      stationId: specId,
      status: "done",
      statusChangedAt: created,
    },
  ];
}

function history() {
  db.artifacts = {
    [itemId]: [
      version(2, inputId, "outdated", "Input old", "2026-12-02T00:00:00.000Z"),
      version(1, inputId, "current", "Input draft", created),
      version(1, specId, "superseded", "Old spec", created),
      version(
        3,
        specId,
        "archived",
        "Mystery spec",
        "2026-12-03T00:00:00.000Z",
      ),
      version(2, specId, "current", "Spec draft", "2026-12-02T00:00:00.000Z"),
    ],
  };
}

function lineage() {
  return screen.findByRole("navigation", { name: "Lineage" });
}

function step(name: string | RegExp) {
  return screen.getByRole("button", { name });
}

describe("lineage", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("LIN-01 shows stations as one row of steps without versions", async () => {
    seed({ status: "awaiting_review" });
    history();
    renderApp(`/items/${itemId}`);
    const nav = await lineage();
    const steps = within(nav).getAllByRole("button");
    expect(steps.map((button) => button.getAttribute("aria-label"))).toEqual([
      "Input",
      "Spec, Awaiting review",
      "Build",
    ]);
    expect(within(nav).queryByText(/v\d/)).not.toBeInTheDocument();
    expect(within(nav).queryByText(/not reached/)).not.toBeInTheDocument();
    expect(within(nav).queryByText(/superseded|outdated|current/i)).toBeNull();
    expect(steps[0]?.querySelector("svg")).toBeTruthy();
    expect(steps[1]).toHaveTextContent("Spec");
    expect(steps[1]).toHaveTextContent("Awaiting review");
    expect(steps[2]?.querySelector("span.rounded-full.border")).toBeTruthy();
    expect(
      steps[1]?.querySelector("span.rounded-full.bg-foreground"),
    ).toBeTruthy();
  });

  it("LIN-02 opens a station that has a document, including the current step", async () => {
    seed({ status: "awaiting_review" });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(2, specId, "current", "Spec draft", created),
      ],
    };
    db.messages = {
      [itemId]: [
        {
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
          stationId: inputId,
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Earlier note",
          replyTo: null,
          resolved: false,
          createdAt: created,
        },
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("combobox", { name: "Version" }),
    ).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Input" }));
    expect(step("Input")).toHaveAttribute("aria-current", "true");
    expect(
      await screen.findByRole("combobox", { name: "Version" }),
    ).toHaveDisplayValue("v1 approved");
    expect(screen.getByText("Input draft")).toBeInTheDocument();
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    expect(within(aside).getByText("Earlier note")).toBeInTheDocument();
    await user.click(step(/Spec, Awaiting review/));
    expect(
      await screen.findByRole("combobox", { name: "Version" }),
    ).toHaveDisplayValue("v2 current");
    expect(step(/Spec, Awaiting review/)).toHaveAttribute(
      "aria-current",
      "true",
    );
  });

  it("LIN-02 keeps every step choosable when artifacts cannot be loaded", async () => {
    seed();
    const nope = () =>
      HttpResponse.json(
        { error: { code: "internal", message: "nope" } },
        { status: 500 },
      );
    server.use(http.get("/api/items/:itemId/artifacts", nope));
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const nav = await lineage();
    expect(
      within(nav)
        .getAllByRole("button")
        .map((button) => button.getAttribute("aria-label")),
    ).toEqual(["Input", "Spec, In progress", "Build"]);
    expect(step("Build")).toBeEnabled();
    await user.click(step("Build"));
    expect(step("Build")).toHaveAttribute("aria-current", "true");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the artifact.",
    );
  });

  it("LIN-03 does not choose a later step that has no document", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "current", "Spec draft", created),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("combobox", { name: "Version" }),
    ).toHaveDisplayValue("v1 current");
    const build = await screen.findByRole("button", { name: "Build" });
    expect(build).toBeDisabled();
    await user.click(build);
    expect(
      screen.getByRole("combobox", { name: "Version" }),
    ).toHaveDisplayValue("v1 current");
    expect(screen.getByText("Spec draft")).toBeInTheDocument();
    expect(step(/Spec, In progress/)).toHaveAttribute("aria-current", "true");
  });

  it("LIN-04 underlines the step being read and marks it aria-current", async () => {
    seed();
    history();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const spec = await screen.findByRole("button", {
      name: "Spec, In progress",
    });
    expect(spec).toHaveAttribute("aria-current", "true");
    expect(spec).toHaveClass("underline");
    await user.click(step("Input"));
    expect(step("Input")).toHaveAttribute("aria-current", "true");
    expect(step("Input")).toHaveClass("underline");
    expect(spec).not.toHaveAttribute("aria-current");
    expect(spec).not.toHaveClass("underline");
  });

  it("LIN-05 leaves versions and send-back arrows out of the stations row", async () => {
    seed();
    history();
    db.sendBacks = [back(specId, inputId, day)];
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const nav = await lineage();
    expect(within(nav).queryByText(/v\d/)).not.toBeInTheDocument();
    expect(within(nav).queryByText(/sent back \d/)).not.toBeInTheDocument();
    expect(
      within(nav).queryByRole("button", { name: /sent back/ }),
    ).not.toBeInTheDocument();
    await user.selectOptions(
      await screen.findByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(await screen.findByText("Old spec")).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Version" }),
    ).toHaveDisplayValue("v1 superseded");
  });

  it("LIN-06 shows the send-back line only while that send back is the last move", async () => {
    seed({ stationId: inputId, status: "changes_requested" });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "outdated", "Spec draft", created),
      ],
    };
    db.sendBacks = [back(specId, inputId, day)];
    const shown = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText(`Sent back from Spec on ${formatDayMonth(day)}`),
    ).toBeInTheDocument();
    expect(formatDayMonth(day)).toBe("25 Dec");
    shown.unmount();

    resetMockDb();
    seed({ stationId: inputId, status: "changes_requested" });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(2, inputId, "current", "Newer draft", laterSubmit),
      ],
    };
    db.sendBacks = [back(specId, inputId, day)];
    const submitted = renderApp(`/items/${itemId}`);
    await lineage();
    expect(
      screen.queryByText(/Sent back from Spec on/),
    ).not.toBeInTheDocument();
    submitted.unmount();

    resetMockDb();
    seed({ stationId: inputId });
    db.sendBacks = [back(specId, inputId, day)];
    server.use(
      http.get("/api/items/:itemId/send-backs", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    renderApp(`/items/${itemId}`);
    await lineage();
    expect(
      screen.queryByText(/Sent back from Spec on/),
    ).not.toBeInTheDocument();
  });

  it("LIN-07 shows Inbox, done, and rejected items", async () => {
    seed({ stationId: null });
    const inbox = renderApp(`/items/${itemId}`);
    const inboxNav = await lineage();
    expect(within(inboxNav).getByText("Inbox")).toBeInTheDocument();
    expect(
      within(inboxNav)
        .getAllByRole("button")
        .map((button) => button.getAttribute("aria-label")),
    ).toEqual(["Input", "Spec", "Build"]);
    for (const button of within(inboxNav).getAllByRole("button")) {
      expect(button.querySelector("span.rounded-full.border")).toBeTruthy();
      expect(button.querySelector("svg")).toBeNull();
    }
    inbox.unmount();

    resetMockDb();
    seed({ status: "done" });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "current", "Spec draft", created),
        version(1, buildId, "current", "Build draft", created),
      ],
    };
    const finished = renderApp(`/items/${itemId}`);
    const doneNav = await lineage();
    for (const button of within(doneNav).getAllByRole("button")) {
      expect(button.querySelector("svg")).toBeTruthy();
    }
    finished.unmount();

    resetMockDb();
    seed({ status: "rejected" });
    db.artifacts = {
      [itemId]: [version(1, specId, "current", "Spec draft", created)],
    };
    const rejected = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: "Spec, Rejected" }),
    ).toHaveTextContent("Rejected");
    rejected.unmount();

    resetMockDb();
    seed({ stationId: null, status: "rejected" });
    renderApp(`/items/${itemId}`);
    const rejectedInbox = await lineage();
    expect(within(rejectedInbox).getByText("Inbox")).toBeInTheDocument();
    expect(within(rejectedInbox).getByText("Rejected")).toBeInTheDocument();
    expect(within(rejectedInbox).getAllByRole("button")).toHaveLength(3);
  });

  it("LIN-08 scrolls the stations row sideways", async () => {
    setViewportWidth(390);
    seed();
    db.stations = Array.from({ length: 8 }, (_, index) =>
      station(
        `00000000-0000-4000-8000-00000000000${index}`,
        `Station ${index + 1}`,
        index + 1,
      ),
    );
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.stationId = "00000000-0000-4000-8000-000000000000";
    renderApp(`/items/${itemId}`);
    const nav = await lineage();
    expect(nav.className).toContain("overflow-x-auto");
    const user = userEvent.setup();
    await user.click(
      within(nav).getByRole("button", { name: /Station 1, 1 of 8/ }),
    );
    expect(within(nav).getAllByRole("button")).toHaveLength(9);
  });

  it("LIN-09 and LIN-10 show upstream changes in one row", async () => {
    seed();
    const none = renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { name: "Rate-limit login" });
    expect(
      screen.queryByRole("region", { name: "Flags" }),
    ).not.toBeInTheDocument();
    none.unmount();

    resetMockDb();
    seed({
      flags: [flag("f1", '"Board stations" changed', earlier)],
    });
    const one = renderApp(`/items/${itemId}`);
    const single = await screen.findByRole("region", { name: "Flags" });
    expect(within(single).queryByRole("button", { name: "Show" })).toBeNull();
    expect(within(single).getByRole("link")).toHaveAttribute(
      "href",
      `/items/${sourceId}`,
    );
    expect(within(single).getByRole("button", { name: /Clear/ })).toBeEnabled();
    expect(within(single).getByRole("status")).toHaveTextContent(
      '"Board stations" changed',
    );
    one.unmount();

    resetMockDb();
    seed({
      flags: [
        flag("f1", '"Board stations" changed', earlier),
        flag("f2", '"Board stations" sent back', day),
      ],
    });
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    const flags = await screen.findByRole("region", { name: "Flags" });
    expect(flags).toHaveTextContent("! 2 upstream changes");
    const show = within(flags).getByRole("button", { name: "Show" });
    expect(show).toHaveAttribute("aria-expanded", "false");
    expect(within(flags).queryByRole("button", { name: /Clear/ })).toBeNull();
    await user.click(show);
    expect(within(flags).getAllByRole("status")).toHaveLength(2);
    expect(within(flags).getAllByRole("link")).toHaveLength(2);
    expect(
      within(flags).getAllByRole("button", { name: /Clear/ }),
    ).toHaveLength(2);
    const hide = within(flags).getByRole("button", { name: "Hide" });
    expect(hide).toHaveAttribute("aria-expanded", "true");
    await user.click(hide);
    expect(flags).toHaveTextContent("! 2 upstream changes");

    await user.click(within(flags).getByRole("button", { name: "Show" }));
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.flags = [
      flag("f1", '"Board stations" changed', earlier),
      flag("f2", '"Board stations" sent back', day),
      flag("f3", '"Board stations" moved', laterSubmit),
    ];
    await view.queryClient.invalidateQueries({ queryKey: ["items", itemId] });
    await waitFor(() =>
      expect(within(flags).getAllByRole("status")).toHaveLength(3),
    );
    expect(within(flags).getByRole("button", { name: "Hide" })).toHaveAttribute(
      "aria-expanded",
      "true",
    );

    item.flags = [flag("f1", '"Board stations" changed', earlier)];
    await view.queryClient.invalidateQueries({ queryKey: ["items", itemId] });
    await waitFor(() =>
      expect(within(flags).queryByRole("button", { name: "Hide" })).toBeNull(),
    );
    expect(within(flags).queryByRole("button", { name: "Show" })).toBeNull();
    expect(within(flags).getByRole("status")).toHaveTextContent(
      '"Board stations" changed',
    );
  });

  it("LIN-11 keeps status words and the claim badge", async () => {
    seed({ status: "changes_requested" });
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.claim = {
      by: "Ada Lovelace",
      role: "builder",
      expiresAt: new Date(Date.now() + 12 * 60_000).toISOString(),
    };
    history();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: "Spec, Changes requested" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Builder at work - Ada Lovelace/),
    ).toBeInTheDocument();
  });

  it("LIN-12 hides the station and status chip while the stations row is shown", async () => {
    seed({ status: "awaiting_review" });
    history();
    const shown = renderApp(`/items/${itemId}`);
    await lineage();
    const header = itemHeader();
    expect(within(header).queryByText("Spec")).not.toBeInTheDocument();
    expect(
      within(header).queryByText("Awaiting review"),
    ).not.toBeInTheDocument();
    shown.unmount();

    resetMockDb();
    seed();
    server.use(
      http.get("/api/stations", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    const failed = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Lineage" }),
    ).not.toBeInTheDocument();
    expect(within(itemHeader()).getByText("In progress")).toBeInTheDocument();
    failed.unmount();

    resetMockDb();
    seed({ stationId: null });
    db.stations = [];
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("No artifact yet. This item is in the Inbox."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Lineage" }),
    ).not.toBeInTheDocument();
    expect(within(itemHeader()).getByText("Inbox")).toBeInTheDocument();
  });

  it("selects the current station again when the item moves", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "current", "Spec draft", created),
        version(1, buildId, "current", "Build draft", created),
      ],
    };
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("button", { name: "Input" }));
    expect(step("Input")).toHaveAttribute("aria-current", "true");
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.stationId = buildId;
    await view.queryClient.invalidateQueries({ queryKey: ["items", itemId] });
    const build = await screen.findByRole("button", {
      name: "Build, In progress",
    });
    await waitFor(() => expect(build).toHaveAttribute("aria-current", "true"));
    expect(step("Input")).not.toHaveAttribute("aria-current");
    expect(screen.getByText("Build draft")).toBeInTheDocument();
  });

  it("keeps the stations when send-backs fail", async () => {
    seed();
    history();
    db.sendBacks = [back(specId, inputId, day)];
    server.use(
      http.get("/api/items/:itemId/send-backs", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    renderApp(`/items/${itemId}`);
    const nav = await lineage();
    expect(
      within(nav)
        .getAllByRole("button")
        .map((button) => button.getAttribute("aria-label")),
    ).toEqual(["Input", "Spec, In progress", "Build"]);
    expect(within(nav).queryByText(/Sent back from/)).not.toBeInTheDocument();
  });
});
