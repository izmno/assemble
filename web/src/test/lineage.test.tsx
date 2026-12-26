import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { formatDayMonth, formatExactTime } from "@/lib/format";
import {
  db,
  type MockArtifact,
  type MockMessage,
  resetMockDb,
} from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const created = "2026-12-01T00:00:00.000Z";
const day = new Date(2026, 11, 11, 12, 0, 0).toISOString();
const earlier = "2026-12-08T12:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

// biome-ignore format: the fixture stays on one line
function version(n: number, stationId: string, status: string, content: string, at: string, extra: Partial<MockArtifact> = {}): MockArtifact {
  return { version: n, stationId, type: "text", status, content, note: null, createdBy: "Ada Lovelace", createdAt: at, inspections: [], ...extra };
}

// biome-ignore format: the fixture stays on one line
function note(id: string, stationId: string, body: string, at: string): MockMessage {
  return { id, stationId, kind: "comment", role: "human", author: "Ada Lovelace", body, replyTo: null, resolved: false, createdAt: at };
}

// biome-ignore format: the fixture stays on one line
function back(fromStationId: string, toStationId: string, at: string) {
  return { itemId, title: "Rate-limit login", status: "changes_requested" as const, fromStationId, toStationId, at };
}

function seed(extra: { stationId?: string | null; status?: string } = {}) {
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
    },
  ];
}

// biome-ignore format: the fixture stays on one line
const finding = { by: "Grace Hopper", userId: "55555555-5555-4555-8555-555555555555", kind: "human" as const, verdict: "findings" as const, findings: [{ severity: "minor" as const, text: "nit" }], summary: null, at: created };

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

function labels(nav: HTMLElement) {
  return within(nav)
    .getAllByRole("listitem")
    .map((item) => within(item).getByRole("button").getAttribute("aria-label"));
}

describe("lineage", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("lists each station in line order with version states", async () => {
    seed();
    history();
    const view = renderApp(`/items/${itemId}`);
    const nav = await screen.findByRole("navigation", { name: "Lineage" });
    const steps = within(nav).getAllByRole("listitem");
    expect(labels(nav)).toEqual([
      "Input, version 1, approved",
      "Spec, version 2, current",
      "Build, not reached",
    ]);
    expect(steps[0]).toHaveTextContent(/v1[\s\S]*v2/);
    expect(steps[1]).toHaveTextContent(
      /v1[\s\S]*superseded[\s\S]*v2[\s\S]*current[\s\S]*v3[\s\S]*superseded/,
    );
    expect(
      within(steps[0] as HTMLElement).getByText("outdated").parentElement,
    ).toHaveClass("line-through");
    expect(within(steps[0] as HTMLElement).getByText("approved")).toHaveClass(
      "sr-only",
    );
    expect(steps[0]?.querySelector("svg")).toBeTruthy();
    expect(steps[2]).toHaveTextContent("not reached");
    expect(
      screen.getByRole("heading", { name: "Artifact v2 (current)" }),
    ).toBeInTheDocument();

    view.unmount();
    seed({ stationId: null });
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByText("No artifact yet. This item is in the Inbox."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Lineage" }),
    ).not.toBeInTheDocument();
  });

  it("names the shown version, marks the selection, and tabs through steps", async () => {
    setViewportWidth(360);
    seed();
    history();
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    const nav = await screen.findByRole("navigation", { name: "Lineage" });
    expect(nav.className).toContain("overflow-x-auto");
    const steps = within(nav)
      .getAllByRole("listitem")
      .map((item) => within(item).getByRole("button"));
    expect(steps[1]).toHaveAttribute("aria-current", "true");
    expect(steps[1]).toHaveClass("bg-muted");
    expect(steps[0]).not.toHaveAttribute("aria-current");
    steps[0]?.focus();
    expect(steps[0]).toHaveFocus();
    await user.tab();
    expect(steps[1]).toHaveFocus();
    await user.tab();
    expect(steps[2]).toHaveFocus();

    view.unmount();
    seed({ status: "done" });
    db.artifacts = {
      [itemId]: [version(2, specId, "current", "Spec draft", created)],
    };
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: "Spec, version 2, approved" }),
    ).toBeInTheDocument();
  });

  it("shows an earlier station read-only and returns to the current one", async () => {
    seed({ status: "awaiting_review" });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(2, specId, "current", "Spec draft", created, {
          inspections: [finding],
        }),
      ],
    };
    db.messages = {
      [itemId]: [
        note(
          "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
          inputId,
          "Earlier note",
          created,
        ),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: "Request changes" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("region", { name: "Inspector" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Submit new version" }),
    ).toBeInTheDocument();

    const input = screen.getByRole("button", {
      name: "Input, version 1, approved",
    });
    await user.click(within(input).getByText("Input"));
    expect(input).toHaveAttribute("aria-current", "true");
    expect(
      await screen.findByRole("heading", {
        name: "Artifact - Input v1 (approved)",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Input draft")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Submit new version" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Submit artifact" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(/Waiting for the inspector/),
    ).not.toBeInTheDocument();
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    expect(within(aside).getByText("Earlier note")).toBeInTheDocument();
    expect(within(aside).queryByLabelText("Message")).not.toBeInTheDocument();
    expect(
      within(aside).getByText(/This is an earlier station/),
    ).toHaveTextContent("This is an earlier station. Switch to Spec to write.");

    await user.click(
      screen.getByRole("button", { name: "Back to current station" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Artifact v2 (current)" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Spec, version 2, current" }),
    ).toHaveAttribute("aria-current", "true");
    expect(
      screen.getByRole("button", { name: "Request changes" }),
    ).toBeInTheDocument();
    expect(within(aside).getByLabelText("Message")).toBeInTheDocument();
  });

  it("shows a later station's outdated version as read-only", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "current", "Spec draft", created),
        version(1, buildId, "outdated", "Later draft", created),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const build = await screen.findByRole("button", {
      name: "Build, version 1, outdated",
    });
    await user.click(within(build).getByText("Build"));
    expect(
      await screen.findByRole("heading", {
        name: "Artifact - Build v1 (outdated)",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Later draft")).toBeInTheDocument();
    expect(screen.getByText("Outdated")).toBeInTheDocument();
    const aside = screen.getByRole("complementary", { name: "Conversation" });
    expect(
      within(aside).getByText(/This is a later station/),
    ).toHaveTextContent("This is a later station. Switch to Spec to write.");
    expect(within(aside).queryByLabelText("Message")).not.toBeInTheDocument();
    const select = within(aside).getByRole("combobox", { name: "Station" });
    expect(select).toHaveValue(buildId);
    expect(
      within(select).getByRole("option", { name: "Build" }),
    ).toBeInTheDocument();
    await user.selectOptions(select, inputId);
    expect(
      screen.getByRole("button", { name: "Input, version 1, approved" }),
    ).toHaveAttribute("aria-current", "true");
  });

  it("shows the version clicked inside a step", async () => {
    seed();
    history();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const spec = await screen.findByRole("button", {
      name: "Spec, version 2, current",
    });
    await user.click(within(spec).getByText("v1"));
    expect(
      await screen.findByRole("heading", { name: "Artifact v1" }),
    ).toBeInTheDocument();
    expect(await screen.findByText("Old spec")).toBeInTheDocument();
    expect(screen.getByText("Superseded")).toBeInTheDocument();
    expect(spec).toHaveAttribute("aria-current", "true");
  });

  it("draws a send-back arrow and shows the reason from the target conversation", async () => {
    seed({ stationId: buildId });
    db.artifacts = {
      [itemId]: [
        version(1, inputId, "current", "Input draft", created),
        version(1, specId, "outdated", "Spec draft", created),
        version(1, buildId, "current", "Build draft", created),
      ],
    };
    const elsewhere = "99999999-9999-4999-8999-999999999999";
    db.sendBacks = [
      back(buildId, specId, day),
      back(specId, inputId, earlier),
      back(elsewhere, inputId, day),
    ];
    db.messages = {
      [itemId]: [
        note(
          "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
          specId,
          `Sent back from station ${buildId} after v1.\n\nwrong reason`,
          "2026-01-01T00:00:00.000Z",
        ),
        note(
          "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
          specId,
          `Sent back from station ${buildId} after v1.\n\nneeds a diagram`,
          day,
        ),
        note(
          "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
          inputId,
          `Sent back from station ${specId} after v2.`,
          earlier,
        ),
      ],
    };
    const withReason = `sent back ${formatDayMonth(day)}`;
    const withoutReason = `sent back ${formatDayMonth(earlier)}`;
    expect(withReason).toBe("sent back 11 Dec");
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const nav = await screen.findByRole("navigation", { name: "Lineage" });
    const reasoned = await within(nav).findByRole("button", {
      name: withReason,
    });
    const plain = within(nav).getByRole("button", { name: withoutReason });
    expect(
      within(nav).getAllByRole("button", { name: /sent back / }),
    ).toHaveLength(2);
    const reasonTip = () =>
      screen.queryByRole("tooltip", { name: "needs a diagram" });
    expect(reasonTip()).not.toBeInTheDocument();
    await user.hover(reasoned);
    expect(reasonTip()).toHaveTextContent("needs a diagram");
    expect(reasonTip()).not.toHaveTextContent("wrong reason");
    await user.unhover(reasoned);
    expect(reasonTip()).not.toBeInTheDocument();
    fireEvent.focusIn(reasoned);
    expect(reasonTip()).toHaveTextContent("needs a diagram");
    fireEvent.focusOut(reasoned);
    expect(reasonTip()).not.toBeInTheDocument();
    await user.hover(plain);
    expect(reasonTip()).not.toBeInTheDocument();
    expect(plain).not.toHaveAttribute("aria-describedby");
    const time = reasoned.parentElement?.querySelector("time");
    if (!(time instanceof HTMLElement)) throw new Error("missing date");
    expect(time).toHaveTextContent("11 Dec");
    expect(time.parentElement?.previousSibling?.textContent).toBe(" ");
    expect(time.parentElement?.parentElement).toHaveClass(
      "bg-background",
      "text-xs",
      "text-muted-foreground",
    );
    expect(
      nav.querySelector("svg.pointer-events-none")?.parentElement,
    ).toHaveStyle({
      height: "104px",
    });
    reasoned.focus();
    await user.tab();
    expect(time).toHaveFocus();
    const tip = document.getElementById(
      time.getAttribute("aria-describedby") ?? "",
    );
    expect(tip).toHaveAttribute("role", "tooltip");
    expect(tip).toHaveTextContent(formatExactTime(day) ?? "");
    expect(tip).toBeVisible();
    expect(tip?.className).toContain("peer-hover:visible");
    expect(tip?.className).toContain("peer-focus-visible:visible");
    await user.keyboard("{Escape}");
    expect(tip).not.toBeVisible();
    expect(time).toHaveFocus();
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
    const input = await screen.findByRole("button", {
      name: "Input, version 1, approved",
    });
    await user.click(within(input).getByText("Input"));
    expect(input).toHaveAttribute("aria-current", "true");
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.stationId = buildId;
    await view.queryClient.invalidateQueries({ queryKey: ["items", itemId] });
    const build = await screen.findByRole("button", {
      name: "Build, version 1, current",
    });
    await waitFor(() => expect(build).toHaveAttribute("aria-current", "true"));
    expect(input).not.toHaveAttribute("aria-current");
    expect(
      screen.getByRole("heading", { name: "Artifact v1 (current)" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Build draft")).toBeInTheDocument();
  });

  it("keeps the stations when versions or send-backs fail", async () => {
    seed();
    db.sendBacks = [back(specId, inputId, day)];
    const nope = () =>
      HttpResponse.json(
        { error: { code: "internal", message: "nope" } },
        { status: 500 },
      );
    server.use(
      http.get("/api/items/:itemId/artifacts", nope),
      http.get("/api/items/:itemId/send-backs", nope),
    );
    const failed = renderApp(`/items/${itemId}`);
    const nav = await screen.findByRole("navigation", { name: "Lineage" });
    expect(labels(nav)).toEqual(["Input", "Spec", "Build"]);
    expect(within(nav).queryByText(/sent back/)).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the artifact.",
    );
    failed.unmount();
    resetMockDb();
    server.resetHandlers();
    seed();
    server.use(http.get("/api/stations", nope));
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", { name: "Rate-limit login" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: "Lineage" }),
    ).not.toBeInTheDocument();
  });
});
