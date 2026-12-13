import { act, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Item } from "@/lib/api/types";
import { db } from "@/mocks/db";
import { renderApp } from "./render-app";

const NOW = "2026-12-13T15:00:00.000Z";
const in12m = "2026-12-13T15:12:00.000Z";
const in11m20s = "2026-12-13T15:11:20.000Z";
const in3m = "2026-12-13T15:03:00.000Z";
const in20s = "2026-12-13T15:00:20.000Z";
const in90s = "2026-12-13T15:01:30.000Z";

const builderId = "11111111-1111-4111-8111-111111111111";
const inspectorId = "22222222-2222-4222-8222-222222222222";
const plainId = "33333333-3333-4333-8333-333333333333";
const nullId = "44444444-4444-4444-8444-444444444444";

type Claim = NonNullable<Item["claim"]>;

function seed(
  rows: Array<{ id: string; title: string; claim?: Claim | null }>,
) {
  db.authenticated = true;
  db.items = rows.map((row) => ({
    id: row.id,
    title: row.title,
    description: null,
    source: null,
    createdAt: NOW,
    statusChangedAt: NOW,
    stationId: null,
    status: "in_progress",
    ...(row.claim === undefined ? {} : { claim: row.claim }),
  }));
}

describe("claim badge", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date(NOW));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows a claim on a board card and skips cards that are not claimed", async () => {
    seed([
      {
        id: builderId,
        title: "Rate-limit login",
        claim: { by: "Ada Lovelace", role: "builder", expiresAt: in12m },
      },
      {
        id: inspectorId,
        title: "Check the spec",
        claim: { by: "Grace Hopper", role: "inspector", expiresAt: in12m },
      },
      { id: plainId, title: "Open work" },
      { id: nullId, title: "Unclaimed work", claim: null },
    ]);
    renderApp("/board");

    const builder = await screen.findByRole("link", {
      name: /Rate-limit login/,
    });
    const badge = within(builder).getByText(
      "Builder at work - Ada Lovelace - 12m",
    );
    expect(badge).toHaveClass(
      "text-xs",
      "break-words",
      "text-muted-foreground",
    );
    expect(within(builder).queryByRole("button")).not.toBeInTheDocument();
    expect(builder.textContent).toMatch(
      /In progress.*Builder at work - Ada Lovelace - 12m.*just now/,
    );
    expect(
      screen.getByRole("link", { name: /Check the spec/ }),
    ).toHaveTextContent("Inspector at work - Grace Hopper - 12m");
    for (const title of [/Open work/, /Unclaimed work/]) {
      expect(
        within(screen.getByRole("link", { name: title })).queryByText(
          /at work/,
        ),
      ).not.toBeInTheDocument();
    }
  });

  it("shows the badge in the item header only while the item is claimed", async () => {
    seed([
      {
        id: builderId,
        title: "Rate-limit login",
        claim: { by: "Ada Lovelace", role: "builder", expiresAt: in12m },
      },
    ]);
    const claimed = renderApp(`/items/${builderId}`);
    const badge = await screen.findByText(
      "Builder at work - Ada Lovelace - 12m",
    );
    expect(badge.parentElement).toHaveTextContent(
      /Inbox.*In progress.*Builder at work/,
    );
    claimed.unmount();

    seed([{ id: plainId, title: "Open work" }]);
    renderApp(`/items/${plainId}`);
    expect(
      await screen.findByRole("heading", { name: "Open work" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Inbox")).toBeInTheDocument();
    expect(screen.queryByText(/at work/)).not.toBeInTheDocument();
  });

  it("leaves the name out when the claimer is blank", async () => {
    seed([
      {
        id: builderId,
        title: "Unknown builder",
        claim: { by: "", role: "builder", expiresAt: in12m },
      },
      {
        id: inspectorId,
        title: "Unknown inspector",
        claim: { by: "   ", role: "inspector", expiresAt: in3m },
      },
    ]);
    renderApp("/board");

    expect(
      await screen.findByText("Builder at work - 12m"),
    ).toBeInTheDocument();
    expect(screen.getByText("Inspector at work - 3m")).toBeInTheDocument();
    expect(screen.queryByText(/at work -\s+-/)).not.toBeInTheDocument();
  });

  it("rounds the minutes up and shows 1m under a minute", async () => {
    seed([
      {
        id: builderId,
        title: "Rounding",
        claim: { by: "Ada Lovelace", role: "builder", expiresAt: in11m20s },
      },
      {
        id: inspectorId,
        title: "Exact",
        claim: { by: "Grace Hopper", role: "builder", expiresAt: in12m },
      },
      {
        id: plainId,
        title: "Short lease",
        claim: { by: "Ada Lovelace", role: "inspector", expiresAt: in20s },
      },
    ]);
    renderApp("/board");

    expect(
      await screen.findByText("Builder at work - Ada Lovelace - 12m"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Builder at work - Grace Hopper - 12m"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Inspector at work - Ada Lovelace - 1m"),
    ).toBeInTheDocument();
  });

  it("counts down as time passes and disappears when the lease ends", async () => {
    seed([
      {
        id: builderId,
        title: "Timed work",
        claim: { by: "Ada Lovelace", role: "builder", expiresAt: in90s },
      },
    ]);
    renderApp("/board");
    expect(
      await screen.findByText("Builder at work - Ada Lovelace - 2m"),
    ).toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });
    expect(
      screen.getByText("Builder at work - Ada Lovelace - 1m"),
    ).toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });
    expect(screen.queryByText(/at work/)).not.toBeInTheDocument();
    expect(screen.getByText("Timed work")).toBeInTheDocument();
  });

  it("shows the claimer's name as given and adds no agent or human wording", async () => {
    seed([
      {
        id: builderId,
        title: "Named claim",
        claim: { by: "Ada's agent", role: "builder", expiresAt: in12m },
      },
      {
        id: inspectorId,
        title: "Plain claim",
        claim: { by: "Grace Hopper", role: "inspector", expiresAt: in12m },
      },
    ]);
    renderApp("/board");

    expect(
      await screen.findByText("Builder at work - Ada's agent - 12m"),
    ).toBeInTheDocument();
    const plain = screen.getByText("Inspector at work - Grace Hopper - 12m");
    expect(plain.textContent?.toLowerCase()).not.toContain("agent");
    expect(plain.textContent?.toLowerCase()).not.toContain("human");
  });
});
