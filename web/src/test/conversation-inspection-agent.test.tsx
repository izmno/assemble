import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Artifact, Station } from "@/lib/api/types";
import {
  inspectingAccountHint,
  inspectingAgentName,
  matchActiveInspectionByTime,
  matchInspection,
  sameRecordedTimestamp,
} from "@/lib/conversation-messages";
import { db, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const v1At = "2026-12-02T09:00:00.000Z";
const v2At = "2026-12-02T09:30:00.000Z";
const firstAt = "2026-12-02T10:00:00.000Z";
const secondAt = "2026-12-02T10:04:00.000Z";
const replacedAt = "2026-12-02T10:05:00.000Z";
const account = "ada";
const sizeChecker = { id: "size-1", name: "Size checker" };
const factChecker = { id: "fact-1", name: "Fact checker" };
const longName = "A".repeat(60);

type Finding = Artifact["inspections"][number]["findings"][number];
type Inspection = Artifact["inspections"][number];

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function finding(severity: Finding["severity"], text: string): Finding {
  return { severity, text };
}

function inspection(
  extra: Partial<Inspection> & Pick<Inspection, "kind" | "verdict">,
): Inspection {
  return {
    by: extra.kind === "agent" ? account : "Grace Hopper",
    userId: "55555555-5555-4555-8555-555555555555",
    findings: [],
    summary: null,
    at: firstAt,
    ...extra,
  };
}

function inspectionBody(
  version: number,
  kind: "agent" | "human",
  verdict: "pass" | "findings",
  summary: string | null,
  findings: Finding[],
) {
  let body = `Inspection of v${version} (${kind}): ${verdict}.`;
  if (summary) body += `\n\n${summary}`;
  if (findings.length > 0) {
    body += `\n\n${findings
      .map((row) => `- ${row.severity}: ${row.text}`)
      .join("\n")}`;
  }
  return body;
}

function stored(
  partial: Partial<MockMessage> &
    Pick<MockMessage, "id" | "body" | "kind" | "createdAt">,
): MockMessage {
  return {
    stationId: inputId,
    role: "inspector",
    author: "Inspect bot",
    replyTo: null,
    resolved: false,
    ...partial,
  };
}

function config(enabled: boolean, blocksApproval: boolean) {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled, instructions: "", blocksApproval },
    sendBack: "any_earlier" as const,
    revision: 1,
    updatedAt: created,
  };
}

function seed(
  extra: {
    status?: string;
    inspections?: Inspection[];
    older?: Inspection[];
    enabled?: boolean;
    blocksApproval?: boolean;
    version?: number;
  } = {},
) {
  const version = extra.version ?? 2;
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId: inputId,
      status: extra.status ?? "awaiting_review",
      statusChangedAt: created,
    },
  ];
  db.artifacts = {
    [itemId]: [
      ...(version > 1
        ? [
            {
              version: 1,
              stationId: inputId,
              type: "text",
              status: "superseded",
              content: "Old draft",
              note: null,
              createdBy: "Ada Lovelace",
              createdAt: v1At,
              inspections: extra.older ?? [],
            },
          ]
        : []),
      {
        version,
        stationId: inputId,
        type: "text",
        status: "current",
        content: "Draft",
        note: null,
        createdBy: "Ada Lovelace",
        createdAt: version === 1 ? v1At : v2At,
        inspections: extra.inspections ?? [],
      },
    ],
  };
  if (extra.enabled !== undefined) {
    db.configs = {
      [inputId]: config(extra.enabled, extra.blocksApproval ?? false),
    };
  }
}

async function conversation() {
  return screen.findByRole("complementary", { name: "Conversation" });
}

function articleFor(aside: HTMLElement, text: string) {
  return within(aside).getByText(text).closest("article");
}

describe("inspection agent matching", () => {
  it("matches an active inspection only by recorded timestamp", () => {
    const size = inspection({
      kind: "agent",
      verdict: "pass",
      summary: "Looks good",
      at: firstAt,
      agent: sizeChecker,
    });
    const fact = inspection({
      kind: "agent",
      verdict: "pass",
      summary: "Looks good",
      at: secondAt,
      agent: factChecker,
    });
    const first = stored({
      id: "1",
      kind: "comment",
      body: inspectionBody(2, "agent", "pass", "Looks good", []),
      createdAt: firstAt,
    });
    expect(matchActiveInspectionByTime(first, [size, fact])).toEqual(size);
    expect(matchInspection(first, [size, fact])).toEqual(fact);
    expect(
      matchActiveInspectionByTime(
        stored({
          id: "2",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", "Looks good", []),
          createdAt: "2026-12-02T10:00:00Z",
        }),
        [size],
      ),
    ).toEqual(size);
    expect(sameRecordedTimestamp(firstAt, "2026-12-02T10:00:00Z")).toBe(true);
    expect(inspectingAgentName(size)).toBe("Size checker");
    expect(
      inspectingAgentName(inspection({ kind: "agent", verdict: "pass" })),
    ).toBe(null);
    expect(inspectingAccountHint(account)).toBe("for ada");
    expect(inspectingAccountHint("")).toBe(null);
    expect(inspectingAccountHint("  ")).toBe(null);
  });
});

describe("conversation inspection agents", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("WEB-INS-01 shows each inspecting agent and the account on hover and focus", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          at: firstAt,
          agent: sizeChecker,
        }),
        inspection({
          kind: "agent",
          verdict: "pass",
          at: secondAt,
          agent: factChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: secondAt,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const size = await within(aside).findByRole("button", {
      name: "Size checker",
    });
    const fact = within(aside).getByRole("button", { name: "Fact checker" });
    expect(size.closest("article")).toHaveTextContent("Inspector");
    expect(size.closest("article")).toHaveTextContent("Size checker");
    expect(size.closest("article")).not.toHaveTextContent("Fact checker");
    expect(fact.closest("article")).toHaveTextContent("Inspector");
    expect(fact.closest("article")).toHaveTextContent("Fact checker");
    expect(within(aside).queryByText("agent")).not.toBeInTheDocument();

    await user.hover(size);
    expect(await screen.findByRole("tooltip")).toHaveTextContent("for ada");
    await user.unhover(size);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();

    fireEvent.focus(size);
    expect(await screen.findByRole("tooltip")).toHaveTextContent("for ada");
    fireEvent.blur(size);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();

    await user.hover(fact);
    expect(await screen.findByRole("tooltip")).toHaveTextContent("for ada");
  });

  it("WEB-INS-01 omits the account hint when the account is missing", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          by: "",
          agent: sizeChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const name = await within(aside).findByText("Size checker");
    expect(
      within(aside).queryByRole("button", { name: "Size checker" }),
    ).not.toBeInTheDocument();
    await user.hover(name);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    expect(screen.queryByText(/^for /)).not.toBeInTheDocument();
  });

  it("WEB-INS-02 keeps agent on a replaced inspection and never guesses from text", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          summary: "Looks good",
          at: replacedAt,
          agent: sizeChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", "Looks good", []),
          createdAt: firstAt,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", "Looks good", []),
          createdAt: replacedAt,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByRole("button", { name: "Size checker" }),
    ).toBeInTheDocument();
    const earlier = within(aside)
      .getAllByText("Looks good")[0]
      ?.closest("article");
    const later = within(aside)
      .getByRole("button", { name: "Size checker" })
      .closest("article");
    expect(earlier).toHaveTextContent("Inspector");
    expect(earlier).toHaveTextContent("agent");
    expect(earlier).not.toHaveTextContent("Size checker");
    expect(later).toHaveTextContent("Size checker");
    expect(later).not.toHaveTextContent("agent");
  });

  it("WEB-INS-02 falls back to agent when active inspections fail to load", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          agent: sizeChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
      ],
    };
    server.use(
      http.get("/api/items/:itemId/artifacts/:version", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByText(/Inspection of v2 \(agent\): pass\./),
    ).toBeInTheDocument();
    const entry = articleFor(aside, "Inspector");
    expect(entry).toHaveTextContent("agent");
    expect(within(aside).queryByText("Size checker")).not.toBeInTheDocument();
  });

  it("WEB-INS-02 falls back to agent when no active inspection shares the timestamp", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          summary: "Looks good",
          at: secondAt,
          agent: sizeChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", "Looks good", []),
          createdAt: firstAt,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Looks good")).toBeInTheDocument();
    const entry = articleFor(aside, "Inspector");
    expect(entry).toHaveTextContent("agent");
    expect(within(aside).queryByText("Size checker")).not.toBeInTheDocument();
  });

  it("WEB-INS-03 leaves agent-less and human inspections unchanged", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          at: firstAt,
          agent: null,
        }),
        inspection({
          kind: "human",
          verdict: "pass",
          by: "Simon",
          at: secondAt,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          author: "Simon",
          body: inspectionBody(2, "human", "pass", null, []),
          createdAt: secondAt,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const labels = await within(aside).findAllByText("Inspector");
    expect(labels[0]?.closest("article")).toHaveTextContent("agent");
    expect(labels[1]?.closest("article")).toHaveTextContent("Simon");
    expect(within(aside).queryByText("Size checker")).not.toBeInTheDocument();
  });

  it("WEB-INS-03 treats a missing agent the same as a null agent", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const entry = (await within(aside).findByText("Inspector")).closest(
      "article",
    );
    expect(entry).toHaveTextContent("agent");
  });

  it("WEB-INS-04 wraps a long agent name below Inspector", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "pass",
          agent: { id: "long-1", name: longName },
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(2, "agent", "pass", null, []),
          createdAt: firstAt,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const name = await within(aside).findByRole("button", { name: longName });
    const header = name.closest("article")?.querySelector(".flex-wrap");
    expect(header).toHaveClass("flex-wrap", "min-w-0");
    expect(name).toHaveClass("break-words", "min-w-0", "max-w-full");
    expect(name.className).not.toMatch(/\bwhitespace-nowrap\b/);
    expect(aside).toHaveClass("min-w-0");
    expect(name.closest("article")).toHaveClass("min-w-0");
  });

  it("WEB-INS-05 keeps findings, folding, the blocking message, and agent comments", async () => {
    const findings = [
      finding("minor", "rename the helper"),
      finding("major", "broken lock"),
    ];
    seed({
      enabled: true,
      blocksApproval: true,
      older: [],
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          summary: "Needs a lock",
          findings,
          agent: sizeChecker,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa0",
          kind: "comment",
          role: "human",
          author: "Ada Lovelace",
          body: "Earlier note",
          createdAt: "2026-12-02T09:10:00.000Z",
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: inspectionBody(
            2,
            "agent",
            "findings",
            "Needs a lock",
            findings,
          ),
          createdAt: firstAt,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          author: "Inspect bot",
          body: "Please re-read the limit.",
          createdAt: "2026-12-02T10:06:00.000Z",
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByRole("button", { name: "Size checker" }),
    ).toBeInTheDocument();
    expect(within(aside).getByText("(1 major)")).toBeInTheDocument();
    expect(within(aside).getByText("(1 minor)")).toBeInTheDocument();
    expect(within(aside).getByText("Needs a lock")).toBeInTheDocument();
    const entry = within(aside)
      .getByRole("button", { name: "Size checker" })
      .closest("article");
    const cards = within(entry as HTMLElement).getAllByRole("article");
    expect(cards.map((card) => card.textContent)).toEqual([
      expect.stringContaining("MAJOR"),
      expect.stringContaining("MINOR"),
    ]);
    expect(cards[0]).toHaveTextContent("broken lock");
    expect(cards[1]).toHaveTextContent("rename the helper");
    expect(
      await screen.findByText("Major findings block approval"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Approve and move to Spec" }),
    ).toBeDisabled();
    expect(
      within(aside).getByRole("button", { name: /Version 1/ }),
    ).toHaveTextContent("1 message");
    const comment = within(aside)
      .getByText("Please re-read the limit.")
      .closest("article");
    expect(comment).toHaveTextContent("Inspect bot");
    expect(comment).not.toHaveTextContent("Size checker");
  });
});
