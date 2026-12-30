import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { ItemDecision, Station } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db, type MockArtifact, type MockDecision } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { findVersionMenu } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const proposalId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-14T10:00:00.000Z";
const writer = { id: "7a10", name: "Proposal writer" };
const laterWriter = { id: "8b21", name: "Spec writer" };
const longName = "A".repeat(60);
const account = "Ada Lovelace";

function minutesAfter(minutes: number) {
  return new Date(Date.parse(created) + minutes * 60_000).toISOString();
}

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(
  version: number,
  stationId: string,
  status: string,
  extra: Partial<MockArtifact> = {},
): MockArtifact {
  return {
    version,
    stationId,
    type: "text",
    status,
    content: `Draft ${version}`,
    note: null,
    createdBy: account,
    createdAt: minutesAfter(10 * version),
    inspections: [],
    ...extra,
  };
}

function decision(minutes: number, extra: Partial<ItemDecision> = {}) {
  return {
    itemId,
    decision: "request_changes",
    stationId: proposalId,
    targetStationId: null,
    artifactVersion: 1,
    comment: null,
    decidedBy: account,
    at: minutesAfter(minutes),
    ...extra,
  } satisfies MockDecision;
}

function seed(
  extra: {
    artifacts?: MockArtifact[];
    decisions?: MockDecision[];
    stationId?: string;
  } = {},
) {
  db.authenticated = true;
  db.stations = [
    station(proposalId, "Change proposal", 1),
    station(specId, "Spec", 2),
  ];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId: extra.stationId ?? proposalId,
      status: "in_progress",
      statusChangedAt: created,
    },
  ];
  db.artifacts = {
    [itemId]: extra.artifacts ?? [
      artifact(1, proposalId, "superseded", { agent: null }),
      artifact(2, proposalId, "current", { agent: writer }),
    ],
  };
  db.decisions = extra.decisions ?? [];
  db.agents = [
    {
      id: writer.id,
      name: "Renamed writer",
      instructions: "",
      revision: 2,
      updatedAt: created,
    },
  ];
}

async function versionRow() {
  await findVersionMenu();
  const row = document.querySelector("[data-slot='version-row']");
  if (!(row instanceof HTMLElement)) throw new Error("missing version row");
  return row;
}

async function historyEntries() {
  await screen.findByRole("heading", { level: 1 });
  await openDetailsTab();
  const section = await screen.findByRole("region", { name: "History" });
  const list = await within(section).findByRole("list", { name: "History" });
  return within(list)
    .getAllByRole("listitem")
    .map((row) => row.textContent ?? "");
}

describe("version agent attribution", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("WEB-VER-01 shows the snapshotted agent and account on the document header", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    const row = await versionRow();
    expect(
      await within(row).findByText(
        "Submitted by Proposal writer, for Ada Lovelace",
      ),
    ).toBeInTheDocument();
    expect(within(row).queryByText("Renamed writer")).not.toBeInTheDocument();
  });

  it("WEB-VER-01 omits the account on the header when createdBy is empty", async () => {
    seed({
      artifacts: [
        artifact(1, proposalId, "current", { createdBy: "", agent: writer }),
      ],
    });
    renderApp(`/items/${itemId}`);
    const row = await versionRow();
    expect(
      await within(row).findByText("Submitted by Proposal writer"),
    ).toBeInTheDocument();
    expect(within(row).queryByText(/, for /)).not.toBeInTheDocument();
  });

  it("WEB-VER-01 updates the header when another version is selected", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const row = await versionRow();
    expect(
      await within(row).findByText(
        "Submitted by Proposal writer, for Ada Lovelace",
      ),
    ).toBeInTheDocument();

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    const switched = await versionRow();
    expect(
      within(switched).queryByText(
        "Submitted by Proposal writer, for Ada Lovelace",
      ),
    ).not.toBeInTheDocument();
    expect(within(switched).getByText(account)).toHaveClass("sr-only");
    expect(
      screen.getByRole("button", { name: /Submitted / }),
    ).toBeInTheDocument();
  });

  it("WEB-VER-01 shows each station version's snapshotted agent", async () => {
    seed({
      stationId: specId,
      artifacts: [
        artifact(1, proposalId, "current", { agent: writer }),
        artifact(1, specId, "current", { agent: laterWriter }),
      ],
    });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const row = await versionRow();
    expect(
      await within(row).findByText(
        "Submitted by Spec writer, for Ada Lovelace",
      ),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Change proposal" }));
    const earlier = await versionRow();
    expect(
      await within(earlier).findByText(
        "Submitted by Proposal writer, for Ada Lovelace",
      ),
    ).toBeInTheDocument();
  });

  it("WEB-VER-02 shows the agent and account on history submission rows", async () => {
    seed();
    renderApp(`/items/${itemId}`);
    const rows = await historyEntries();
    expect(rows.join("\n")).toContain(
      "Proposal writer submitted v2 at Change proposal, for Ada Lovelace",
    );
  });

  it("WEB-VER-02 omits the account on history when createdBy is empty", async () => {
    seed({
      artifacts: [
        artifact(1, proposalId, "current", { createdBy: "", agent: writer }),
      ],
    });
    renderApp(`/items/${itemId}`);
    const rows = await historyEntries();
    expect(rows.join("\n")).toContain(
      "Proposal writer submitted v1 at Change proposal",
    );
    expect(rows.join("\n")).not.toContain(", for ");
  });

  it("WEB-VER-03 falls back to the account when agent is null or omitted", async () => {
    seed({
      artifacts: [
        artifact(1, proposalId, "superseded", { agent: null }),
        artifact(2, proposalId, "current"),
      ],
    });
    server.use(
      http.get("/api/items/:itemId/artifacts", () => {
        return HttpResponse.json({
          artifacts: [
            {
              version: 2,
              stationId: proposalId,
              type: "text",
              status: "current",
              note: null,
              createdBy: account,
              createdAt: minutesAfter(20),
            },
            {
              version: 1,
              stationId: proposalId,
              type: "text",
              status: "superseded",
              note: null,
              createdBy: account,
              createdAt: minutesAfter(10),
              agent: null,
            },
          ],
        });
      }),
      http.get("/api/items/:itemId/artifacts/:version", ({ params }) => {
        const version = Number(params.version);
        return HttpResponse.json({
          version,
          stationId: proposalId,
          type: "text",
          status: version === 2 ? "current" : "superseded",
          content: `Draft ${version}`,
          note: null,
          createdBy: account,
          createdAt: minutesAfter(10 * version),
          inspections: [],
          ...(version === 1 ? { agent: null } : {}),
        });
      }),
    );
    renderApp(`/items/${itemId}`);
    const row = await versionRow();
    expect(await within(row).findByText(account)).toHaveClass("sr-only");
    expect(within(row).queryByText(/Submitted by /)).not.toBeInTheDocument();
    const rows = await historyEntries();
    expect(rows.join("\n")).toContain(
      "Ada Lovelace submitted v2 at Change proposal",
    );
    expect(rows.join("\n")).toContain(
      "Ada Lovelace submitted v1 at Change proposal",
    );
    expect(rows.join("\n")).not.toContain("Proposal writer");
  });

  it("WEB-VER-04 wraps a long agent name on desktop and phone", async () => {
    seed({
      artifacts: [
        artifact(1, proposalId, "current", {
          agent: { id: "long-1", name: longName },
        }),
      ],
    });
    renderApp(`/items/${itemId}`);
    const header = await versionRow();
    const attribution = await within(header).findByText(
      `Submitted by ${longName}, for Ada Lovelace`,
    );
    expect(header).toHaveClass("flex-wrap", "min-w-0");
    expect(attribution).toHaveClass("break-words", "min-w-0", "max-w-full");
    expect(attribution.className).not.toMatch(/\bwhitespace-nowrap\b/);

    const history = (await historyEntries()).length;
    expect(history).toBeGreaterThan(0);
    const section = await screen.findByRole("region", { name: "History" });
    const entry = within(section).getByText(
      `${longName} submitted v1 at Change proposal, for Ada Lovelace`,
    );
    expect(entry).toHaveClass("break-words", "min-w-0", "max-w-full");
    expect(entry.closest("li")).toHaveClass("min-w-0");

    cleanup();
    setViewportWidth(375);
    renderApp(`/items/${itemId}`);
    const phoneHeader = await versionRow();
    const phoneAttribution = await within(phoneHeader).findByText(
      `Submitted by ${longName}, for Ada Lovelace`,
    );
    expect(phoneHeader).toHaveClass("flex-wrap", "min-w-0");
    expect(phoneAttribution).toHaveClass(
      "break-words",
      "min-w-0",
      "max-w-full",
    );

    cleanup();
    renderApp(`/items/${itemId}?tab=details`);
    const phoneHistory = await screen.findByRole("region", { name: "History" });
    const phoneEntry = await within(phoneHistory).findByText(
      `${longName} submitted v1 at Change proposal, for Ada Lovelace`,
    );
    expect(phoneEntry).toHaveClass("break-words", "min-w-0", "max-w-full");

    cleanup();
    setViewportWidth(320);
    renderApp(`/items/${itemId}`);
    const narrowHeader = await versionRow();
    expect(
      await within(narrowHeader).findByText(
        `Submitted by ${longName}, for Ada Lovelace`,
      ),
    ).toHaveClass("break-words", "min-w-0", "max-w-full");
  });

  it("WEB-VER-05 keeps review decisions, order, and timestamps", async () => {
    seed({
      artifacts: [
        artifact(1, proposalId, "superseded", { agent: null }),
        artifact(2, proposalId, "current", { agent: writer }),
      ],
      decisions: [decision(15)],
    });
    renderApp(`/items/${itemId}`);
    const rows = await historyEntries();
    expect(rows).toHaveLength(4);
    expect(rows[0]).toContain(
      "Proposal writer submitted v2 at Change proposal, for Ada Lovelace",
    );
    expect(rows[1]).toContain(
      "Ada Lovelace requested changes on v1 at Change proposal",
    );
    expect(rows[2]).toContain("Ada Lovelace submitted v1 at Change proposal");
    expect(rows[3]).toContain("Ada Lovelace created the item");

    const section = await screen.findByRole("region", { name: "History" });
    const times = within(section)
      .getByRole("list", { name: "History" })
      .querySelectorAll("time");
    expect(times[0]?.getAttribute("dateTime")).toBe(minutesAfter(20));
    expect(times[0]?.textContent).toBe(formatLastSaved(minutesAfter(20)));
    expect(times[1]?.getAttribute("dateTime")).toBe(minutesAfter(15));
    expect(times[1]?.textContent).toBe(formatLastSaved(minutesAfter(15)));
    expect(times[1]?.textContent).toMatch(/^\d{1,2} Dec \d{2}:\d{2}$/);
  });
});
