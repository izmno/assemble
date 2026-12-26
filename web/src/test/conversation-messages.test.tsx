import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Artifact, Station } from "@/lib/api/types";
import {
  cutAfterLines,
  estimatedDisplayLines,
  matchInspection,
  parseDecision,
  parseInspectionHeader,
} from "@/lib/conversation-messages";
import { db, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const created = "2026-12-01T00:00:00.000Z";
const waitingCopy = "Waiting for the inspector. Review opens after it.";
const changes = "Request changes";
const noteLabel = "What should the builder change?";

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
    by: extra.kind === "agent" ? "Inspect bot" : "Grace Hopper",
    userId: "55555555-5555-4555-8555-555555555555",
    findings: [],
    summary: null,
    at: created,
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
    role: "human",
    author: "Ada Lovelace",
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
    enabled?: boolean;
    blocksApproval?: boolean;
    stationId?: string;
  } = {},
) {
  const stationId = extra.stationId ?? inputId;
  db.authenticated = true;
  db.stations = [
    station(inputId, "Input", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
  ];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId,
      status: extra.status ?? "awaiting_review",
      statusChangedAt: created,
    },
  ];
  db.artifacts = {
    [itemId]: [
      {
        version: 1,
        stationId,
        type: "text",
        status: "current",
        content: "Draft",
        note: null,
        createdBy: "Ada Lovelace",
        createdAt: created,
        inspections: extra.inspections ?? [],
      },
    ],
  };
  if (extra.enabled !== undefined) {
    db.configs = {
      [stationId]: config(extra.enabled, extra.blocksApproval ?? false),
    };
  }
}

async function conversation() {
  return screen.findByRole("complementary", { name: "Conversation" });
}

describe("conversation message parsers", () => {
  it("reads inspection and decision headers", () => {
    expect(
      parseInspectionHeader(
        stored({
          id: "1",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v2 (agent): pass.",
          createdAt: created,
        }),
      ),
    ).toEqual({ version: 2, kind: "agent", verdict: "pass" });
    expect(
      parseDecision(
        stored({
          id: "2",
          kind: "comment",
          body: "Approved v2.",
          createdAt: created,
        }),
      ),
    ).toEqual({ kind: "approved", version: 2, reason: null });
    expect(
      parseDecision(
        stored({
          id: "3",
          kind: "comment",
          body: `Sent back from station ${buildId} after v2.\n\ntoo vague`,
          createdAt: created,
        }),
      ),
    ).toEqual({ kind: "sent_back", version: 2, reason: "too vague" });
    expect(cutAfterLines("a\nb\nc", 3)).toEqual({
      text: "a\nb\nc",
      cut: false,
    });
    expect(cutAfterLines("1\n2\n3\n4\n5\n6\n7\n8\n9", 8).cut).toBe(true);
    expect(estimatedDisplayLines("short finding")).toBe(1);
    expect(
      estimatedDisplayLines(
        Array.from({ length: 120 }, (_, index) => `word${index}`).join(" "),
      ),
    ).toBeGreaterThan(3);
  });

  it("matches inspection details from the body, including a truncated body", () => {
    const details = inspection({
      kind: "human",
      verdict: "findings",
      summary: "ship it",
      findings: [finding("major", "leak")],
    });
    const full = stored({
      id: "4",
      kind: "comment",
      role: "inspector",
      body: inspectionBody(1, "human", "findings", "ship it", details.findings),
      createdAt: created,
    });
    expect(matchInspection(full, [details])).toEqual(details);
    const truncated = stored({
      id: "5",
      kind: "comment",
      role: "inspector",
      body: "Inspection of v1 (human): findings.\n\nship…(truncated)",
      createdAt: created,
    });
    expect(matchInspection(truncated, [details])).toEqual(details);
  });
});

describe("conversation messages", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("MSG-01 shows author marks and names for people, builders, and inspectors", async () => {
    seed({
      inspections: [
        inspection({ kind: "agent", verdict: "pass" }),
        inspection({
          kind: "human",
          verdict: "pass",
          by: "Grace Hopper",
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          author: "Sam Doe",
          body: "Looks fine",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          author: "",
          body: "Anonymous note",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3",
          kind: "comment",
          role: "builder",
          author: "Grace Hopper",
          body: "Ready for review",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          author: "Inspect bot",
          body: inspectionBody(1, "agent", "pass", null, []),
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5",
          kind: "comment",
          role: "inspector",
          author: "Grace Hopper",
          body: inspectionBody(1, "human", "pass", null, []),
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const person = (await within(aside).findByText("Looks fine")).closest(
      "article",
    );
    expect(person).toHaveTextContent("SD");
    expect(person).toHaveTextContent("Sam Doe");
    expect(person?.querySelector(".rounded-full")).not.toBeNull();
    const empty = within(aside).getByText("Anonymous note").closest("article");
    expect(empty).toHaveTextContent("?");
    expect(empty).not.toHaveTextContent("Ada Lovelace");
    const builder = within(aside)
      .getByText("Ready for review")
      .closest("article");
    expect(builder).toHaveTextContent("B");
    expect(builder).toHaveTextContent("Builder");
    expect(builder?.querySelector(".rounded-sm")).not.toBeNull();
    expect(builder).not.toHaveTextContent("Grace Hopper");
    const agent = within(aside)
      .getAllByText("Inspector")[0]
      ?.closest("article");
    expect(agent).toHaveTextContent("I");
    expect(agent).toHaveTextContent("agent");
    const human = within(aside)
      .getAllByText("Inspector")[1]
      ?.closest("article");
    expect(human).toHaveTextContent("Grace Hopper");
  });

  it("MSG-02 shows the builder name on hover and keyboard focus", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3",
          kind: "comment",
          role: "builder",
          author: "Grace Hopper",
          body: "Ready for review",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const builder = await within(aside).findByRole("button", {
      name: "Builder",
    });
    expect(within(aside).queryByText("Grace Hopper")).not.toBeInTheDocument();
    fireEvent.mouseEnter(builder);
    expect(within(aside).getByText("Grace Hopper")).toBeInTheDocument();
    fireEvent.mouseLeave(builder);
    expect(within(aside).queryByText("Grace Hopper")).not.toBeInTheDocument();
    const focused = within(aside).getByRole("button", { name: "Builder" });
    fireEvent.focus(focused);
    expect(within(aside).getByText("Grace Hopper")).toBeInTheDocument();
    fireEvent.blur(focused);
    expect(within(aside).queryByText("Grace Hopper")).not.toBeInTheDocument();
  });

  it("MSG-03 starts an inspection with its result, version, summary, and findings", async () => {
    const findings = [
      finding("minor", "rename the helper"),
      finding("major", "broken lock"),
    ];
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          summary: "Needs a lock",
          findings,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          author: "Inspect bot",
          body: inspectionBody(
            1,
            "agent",
            "findings",
            "Needs a lock",
            findings,
          ),
          createdAt: created,
        }),
      ],
    };
    const mixed = renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("(1 major)")).toBeInTheDocument();
    expect(within(aside).getByText("(1 minor)")).toBeInTheDocument();
    expect(within(aside).getByText("v1")).toBeInTheDocument();
    expect(within(aside).getByText("Needs a lock")).toBeInTheDocument();
    const cards = within(aside).getAllByRole("article").slice(1);
    expect(cards.map((card) => card.textContent)).toEqual([
      expect.stringContaining("MAJOR"),
      expect.stringContaining("MINOR"),
    ]);
    expect(cards[0]).toHaveTextContent("broken lock");
    expect(cards[1]).toHaveTextContent("rename the helper");
    mixed.unmount();

    seed({
      inspections: [inspection({ kind: "agent", verdict: "pass" })],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "pass", null, []),
          createdAt: created,
        }),
      ],
    };
    const passed = renderApp(`/items/${itemId}`);
    const passLine = await screen.findByText("Passed");
    expect(passLine).toHaveClass("text-emerald-600");
    expect(screen.queryByText(/major|minor/)).not.toBeInTheDocument();
    passed.unmount();

    const minor = [finding("minor", "nit one"), finding("minor", "nit two")];
    seed({
      inspections: [
        inspection({ kind: "agent", verdict: "pass", findings: minor }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "pass", null, minor),
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    expect(await screen.findByText("Passed")).toHaveClass("text-emerald-600");
    expect(screen.getByText("(2 minor)")).toBeInTheDocument();
  });

  it("MSG-03 renders cards from loaded details when the body was truncated", async () => {
    const findings = [finding("major", "broken lock")];
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          summary: "Needs a lock",
          findings,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v1 (agent): findings.\n\nNeed…(truncated)",
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    expect(await screen.findByText("(1 major)")).toBeInTheDocument();
    expect(screen.getByText("broken lock")).toBeInTheDocument();
    expect(screen.queryByText(/truncated/)).not.toBeInTheDocument();
  });

  it("MSG-04 says For information when findings do not block approval", async () => {
    const findings = [finding("major", "broken lock")];
    seed({
      enabled: true,
      blocksApproval: false,
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings,
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "findings", null, findings),
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    expect(await screen.findByText("For information")).toBeInTheDocument();
    expect(screen.getByText("(1 major)")).toBeInTheDocument();
  });

  it("MSG-05 shows decisions as a short line with the reason and no station id", async () => {
    seed({ stationId: inputId });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa6",
          kind: "comment",
          body: "Approved v2.",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa7",
          kind: "comment",
          body: "Requested changes on v2.\n\nnarrow the limit",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa8",
          kind: "comment",
          body: `Sent back from station ${buildId} after v2.\n\ntoo vague`,
          createdAt: created,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Approved v2")).toBeInTheDocument();
    expect(within(aside).queryByText("Approved v2.")).not.toBeInTheDocument();
    expect(within(aside).getByText("Changes requested v2")).toBeInTheDocument();
    expect(within(aside).getByText("narrow the limit")).toBeInTheDocument();
    expect(within(aside).getByText("Sent back to Input")).toBeInTheDocument();
    expect(within(aside).getByText("too vague")).toBeInTheDocument();
    expect(aside).not.toHaveTextContent(buildId);
    expect(aside).not.toHaveTextContent("Sent back from station");
  });

  it("MSG-06 cuts long findings and comments, and leaves open questions whole", async () => {
    const three = "one\ntwo\nthree";
    const nine = "1\n2\n3\n4\n5\n6\n7\n8\n9";
    const twelve = "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl";
    const longFinding = "alpha\nbravo\ncharlie\ndelta";
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings: [finding("minor", three), finding("major", longFinding)],
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "findings", null, [
            finding("minor", three),
            finding("major", longFinding),
          ]),
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa9",
          kind: "comment",
          body: nine,
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaa10",
          kind: "question",
          body: twelve,
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("MAJOR")).toBeInTheDocument();
    const exact = within(aside).getByText("MINOR").closest("article");
    expect(exact).toHaveTextContent("one");
    expect(exact).toHaveTextContent("three");
    expect(
      within(exact as HTMLElement).queryByRole("button", { name: "Show all" }),
    ).not.toBeInTheDocument();
    const cutFinding = within(aside).getByText("MAJOR").closest("article");
    expect(cutFinding).toHaveTextContent("alpha");
    expect(cutFinding).not.toHaveTextContent("delta");
    const findingToggle = within(cutFinding as HTMLElement).getByRole(
      "button",
      { name: "Show all" },
    );
    expect(findingToggle).toHaveAttribute("aria-expanded", "false");
    await user.click(findingToggle);
    expect(cutFinding).toHaveTextContent("delta");
    expect(
      within(cutFinding as HTMLElement).getByRole("button", {
        name: "Show less",
      }),
    ).toHaveAttribute("aria-expanded", "true");

    const comment = within(aside)
      .getAllByText("Ada Lovelace")
      .map((node) => node.closest("article"))
      .find((article) => article?.textContent?.includes("asks") !== true);
    expect(comment?.textContent).toContain("8");
    expect(comment?.textContent).not.toContain("9");
    await user.click(
      within(comment as HTMLElement).getByRole("button", { name: "Show all" }),
    );
    expect(comment?.textContent).toContain("9");

    const question = within(aside)
      .getByPlaceholderText("Write an answer...")
      .closest("article");
    expect(question?.textContent).toContain("l");
    expect(
      within(question as HTMLElement).queryByRole("button", {
        name: "Show all",
      }),
    ).not.toBeInTheDocument();
  });

  it("MSG-06 cuts long single-paragraph findings and comments", async () => {
    const findingText = Array.from(
      { length: 120 },
      (_, index) => `findingword${index}`,
    ).join(" ");
    const commentText = Array.from(
      { length: 200 },
      (_, index) => `commentword${index}`,
    ).join(" ");
    const questionText = Array.from(
      { length: 200 },
      (_, index) => `questionword${index}`,
    ).join(" ");
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings: [finding("major", findingText)],
        }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "findings", null, [
            finding("major", findingText),
          ]),
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa9",
          kind: "comment",
          body: commentText,
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaa10",
          kind: "question",
          body: questionText,
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const cutFinding = (await within(aside).findByText("MAJOR")).closest(
      "article",
    );
    const findingToggle = await within(cutFinding as HTMLElement).findByRole(
      "button",
      { name: "Show all" },
    );
    expect(findingToggle).toHaveAttribute("aria-expanded", "false");
    expect(cutFinding?.querySelector("[data-clipped='true']")).not.toBeNull();
    await user.click(findingToggle);
    expect(
      within(cutFinding as HTMLElement).getByRole("button", {
        name: "Show less",
      }),
    ).toHaveAttribute("aria-expanded", "true");
    expect(cutFinding?.querySelector("[data-clipped='true']")).toBeNull();
    expect(cutFinding).toHaveTextContent("findingword119");

    const comment = within(aside)
      .getAllByText("Ada Lovelace")
      .map((node) => node.closest("article"))
      .find((article) => article?.textContent?.includes("asks") !== true);
    const commentToggle = within(comment as HTMLElement).getByRole("button", {
      name: "Show all",
    });
    expect(comment?.querySelector("[data-clipped='true']")).not.toBeNull();
    await user.click(commentToggle);
    expect(
      within(comment as HTMLElement).getByRole("button", { name: "Show less" }),
    ).toHaveAttribute("aria-expanded", "true");
    expect(comment).toHaveTextContent("commentword199");

    const question = within(aside)
      .getByPlaceholderText("Write an answer...")
      .closest("article");
    expect(question).toHaveTextContent("questionword199");
    expect(
      within(question as HTMLElement).queryByRole("button", {
        name: "Show all",
      }),
    ).not.toBeInTheDocument();
  });

  it("MSG-06 keeps Show all open when a live update adds a message", async () => {
    seed();
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa9",
          kind: "comment",
          body: "1\n2\n3\n4\n5\n6\n7\n8\n9",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    const aside = await conversation();
    await user.click(
      await within(aside).findByRole("button", { name: "Show all" }),
    );
    expect(aside.textContent).toContain("9");
    await user.type(within(aside).getByLabelText("Message"), "Another note");
    await user.click(within(aside).getByRole("button", { name: "Send" }));
    expect(await within(aside).findByText("Another note")).toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: "Show less" }),
    ).toHaveAttribute("aria-expanded", "true");
    expect(aside.textContent).toContain("9");
    view.unmount();
  });

  it("MSG-07 shows an inspection as plain text when the version cannot be loaded", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings: [finding("major", "broken lock")],
        }),
      ],
    });
    const body = `${inspectionBody(1, "agent", "findings", null, [
      finding("major", "broken lock"),
    ])}\n${"more\n".repeat(8)}end`;
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body,
          createdAt: created,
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
      await within(aside).findByText(/Inspection of v1 \(agent\): findings\./),
    ).toBeInTheDocument();
    expect(within(aside).queryByText("(1 major)")).not.toBeInTheDocument();
    expect(
      await within(aside).findByRole("button", { name: "Show all" }),
    ).toBeInTheDocument();
  });

  it("MSG-08 hides the findings box on a wide screen", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings: [finding("major", "broken lock")],
        }),
      ],
    });
    setViewportWidth(1280);
    renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Inspector: 1 finding")).not.toBeInTheDocument();
  });

  it("MSG-09 hides the findings box on a narrow screen", async () => {
    seed({
      inspections: [
        inspection({
          kind: "agent",
          verdict: "findings",
          findings: [finding("major", "broken lock")],
        }),
      ],
    });
    setViewportWidth(800);
    renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Inspector: 1 finding")).not.toBeInTheDocument();
  });

  it("MSG-10 keeps waiting, writing, order, and request-changes prefill", async () => {
    seed({ status: "inspecting" });
    const waiting = renderApp(`/items/${itemId}`);
    expect(await screen.findByText(waitingCopy)).toBeInTheDocument();
    waiting.unmount();

    const findings = [
      finding("minor", "rename the helper"),
      finding("major", "broken lock"),
    ];
    seed({
      inspections: [
        inspection({ kind: "agent", verdict: "findings", findings }),
      ],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
          kind: "comment",
          body: "First",
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
          kind: "comment",
          body: "Second",
          createdAt: created,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("First")).toBeInTheDocument();
    expect(aside.textContent).toMatch(/First[\s\S]*Second/);
    await user.type(within(aside).getByLabelText("Message"), "Hello team");
    await user.click(within(aside).getByRole("button", { name: "Send" }));
    expect(await within(aside).findByText("Hello team")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: changes }));
    const dialog = await screen.findByRole("dialog", { name: changes });
    expect(within(dialog).getByLabelText(noteLabel)).toHaveValue(
      "MAJOR: broken lock\nMINOR: rename the helper",
    );
  });

  it("reads each inspected version at most once and reuses the document version", async () => {
    seed({
      inspections: [inspection({ kind: "agent", verdict: "pass" })],
    });
    db.messages = {
      [itemId]: [
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "pass", null, []),
          createdAt: created,
        }),
        stored({
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5",
          kind: "comment",
          role: "inspector",
          body: inspectionBody(1, "agent", "pass", null, []),
          createdAt: created,
        }),
      ],
    };
    const urls: string[] = [];
    const listener = ({ request }: { request: Request }) => {
      const url = new URL(request.url);
      if (
        request.method === "GET" &&
        url.pathname === `/api/items/${itemId}/artifacts/1`
      ) {
        urls.push(request.url);
      }
    };
    server.events.on("request:start", listener);
    renderApp(`/items/${itemId}`);
    expect(await screen.findAllByText("Passed")).toHaveLength(2);
    await waitFor(() => {
      expect(urls.length).toBe(1);
    });
    server.events.removeListener("request:start", listener);
  });
});
