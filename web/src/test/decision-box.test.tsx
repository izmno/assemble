import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { decisionBoxLine } from "@/components/decision-box";
import type { Artifact, Station, StationConfig } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { chooseConversationStation, openItemMenu } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const proposalId = "11111111-1111-4111-8111-111111111111";
const specId = "33333333-3333-4333-8333-333333333333";
const buildId = "44444444-4444-4444-8444-444444444444";
const boxName = "Write a comment, or what should change...";
const reasonLimit = "A reason can have at most 2,000 characters.";

type Finding = Artifact["inspections"][number]["findings"][number];

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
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
    stationId: extra.stationId === undefined ? specId : extra.stationId,
    status: extra.status ?? "awaiting_review",
    statusChangedAt: extra.statusChangedAt ?? createdAt,
    number: extra.number ?? 1,
    ...extra,
  };
}

function config(
  extra: Partial<StationConfig> & {
    enabled?: boolean;
    blocksApproval?: boolean;
  } = {},
): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: {
      enabled: extra.enabled ?? false,
      instructions: "",
      blocksApproval: extra.blocksApproval ?? false,
    },
    sendBack: extra.sendBack ?? "any_earlier",
    revision: 1,
    updatedAt: createdAt,
  };
}

function inspection(
  verdict: "pass" | "findings",
  findings: Finding[] = [],
): Artifact["inspections"][number] {
  return {
    by: "Grace Hopper",
    userId: "55555555-5555-4555-8555-555555555555",
    kind: "agent",
    verdict,
    findings,
    summary: null,
    at: createdAt,
  };
}

function seedLine(
  items: MockItem[],
  extra: {
    inspections?: Artifact["inspections"];
    older?: boolean;
    proposalArtifact?: boolean;
    configs?: Record<string, StationConfig>;
  } = {},
) {
  db.authenticated = true;
  db.stations = [
    station(proposalId, "Proposal", 1),
    station(specId, "Spec", 2),
    station(buildId, "Build", 3),
  ];
  db.items = items;
  db.messages = {};
  db.configs = extra.configs ?? {
    [specId]: config(),
    [proposalId]: config(),
  };
  db.artifacts = Object.fromEntries(
    items
      .filter((row) => row.stationId)
      .map((row) => {
        const stationId = row.stationId as string;
        const versions = [];
        if (extra.proposalArtifact) {
          versions.push({
            version: 1,
            stationId: proposalId,
            type: "text",
            status: "current",
            content: "Proposal draft",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt,
            inspections: [],
          });
        }
        if (extra.older) {
          versions.push({
            version: extra.proposalArtifact ? 2 : 1,
            stationId,
            type: "text",
            status: "superseded",
            content: "Old draft",
            note: null,
            createdBy: "Ada Lovelace",
            createdAt: "2026-11-01T00:00:00.000Z",
            inspections: [],
          });
        }
        versions.push({
          version: extra.older
            ? extra.proposalArtifact
              ? 3
              : 2
            : extra.proposalArtifact
              ? 2
              : 1,
          stationId,
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
          inspections: extra.inspections ?? [],
        });
        return [row.id, versions];
      }),
  );
}

async function startAll(user: ReturnType<typeof userEvent.setup>) {
  await user.click(
    await screen.findByRole("button", { name: /Review all \d+/ }),
  );
  expect(
    await screen.findByRole("navigation", { name: "Review" }),
  ).toBeInTheDocument();
}

function box() {
  const node = document.querySelector("[data-slot='decision-box']");
  if (!(node instanceof HTMLElement)) throw new Error("missing decision box");
  return node;
}

function titlePlace() {
  const node = document.querySelector("[data-slot='decision-place']");
  if (!(node instanceof HTMLElement)) throw new Error("missing decision place");
  return node;
}

async function openBoxMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: "Decision actions" }));
  await screen.findByRole("menu");
}

function watchReview() {
  const calls: unknown[] = [];
  const listener = ({ request }: { request: Request }) => {
    if (request.method !== "POST" || !request.url.endsWith("/review")) return;
    void request
      .clone()
      .json()
      .then((body) => {
        calls.push(body);
      });
  };
  server.events.on("request:start", listener);
  return {
    calls,
    stop() {
      server.events.removeListener("request:start", listener);
    },
  };
}

function watchMessages() {
  const calls: unknown[] = [];
  const listener = ({ request }: { request: Request }) => {
    if (request.method !== "POST" || !request.url.endsWith("/messages")) return;
    void request
      .clone()
      .json()
      .then((body) => {
        calls.push(body);
      });
  };
  server.events.on("request:start", listener);
  return {
    calls,
    stop() {
      server.events.removeListener("request:start", listener);
    },
  };
}

beforeEach(() => {
  setViewportWidth(1280);
});

afterEach(() => {
  cleanup();
  toast.dismiss();
});

describe("decision box line", () => {
  it("follows the DBOX-02 precedence", () => {
    expect(
      decisionBoxLine({
        openQuestions: 1,
        major: 2,
        minor: 1,
        hasFindings: true,
        passed: false,
        version: 3,
      }),
    ).toBe("Answer 1 question before you approve.");
    expect(
      decisionBoxLine({
        openQuestions: 2,
        major: 0,
        minor: 0,
        hasFindings: false,
        passed: true,
        version: 3,
      }),
    ).toBe("Answer 2 questions before you approve.");
    expect(
      decisionBoxLine({
        openQuestions: 0,
        major: 1,
        minor: 2,
        hasFindings: true,
        passed: false,
        version: 3,
      }),
    ).toBe("Inspector found 1 major, 2 minor.");
    expect(
      decisionBoxLine({
        openQuestions: 0,
        major: 0,
        minor: 0,
        hasFindings: false,
        passed: true,
        version: 4,
      }),
    ).toBe("Inspector passed version 4. No open questions.");
    expect(
      decisionBoxLine({
        openQuestions: 0,
        major: 0,
        minor: 0,
        hasFindings: false,
        passed: false,
        version: 1,
      }),
    ).toBe("Not inspected.");
  });
});

describe("decision box", () => {
  it("DBOX-01 puts the decision box under the conversation on a wide review", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const decision = await screen.findByRole("button", { name: "Approve" });
    expect(box()).toContainElement(decision);
    expect(
      within(titlePlace()).queryByRole("button", { name: "Approve" }),
    ).not.toBeInTheDocument();
    expect(
      within(titlePlace()).queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("textbox", { name: "Message" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: boxName })).toHaveAttribute(
      "placeholder",
      boxName,
    );
    const conversation = screen.getByRole("complementary", {
      name: "Conversation",
    });
    expect(
      conversation.compareDocumentPosition(box()) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(box()).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeInTheDocument();
  });

  it("DBOX-02 shows the first line for questions, findings, a pass, and none", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    db.messages = {
      s1: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: specId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt,
        },
      ],
    };
    const user = userEvent.setup();
    const questions = renderApp("/review");
    await startAll(user);
    expect(
      await screen.findByText("Answer 1 question before you approve."),
    ).toBeInTheDocument();
    questions.unmount();
    cleanup();

    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [
        inspection("findings", [
          { severity: "major", text: "broken lock" },
          { severity: "minor", text: "rename helper" },
        ]),
      ],
    });
    const findings = renderApp("/review");
    await startAll(userEvent.setup());
    expect(
      await screen.findByText("Inspector found 1 major, 1 minor."),
    ).toBeInTheDocument();
    findings.unmount();
    cleanup();

    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [inspection("pass")],
    });
    const passed = renderApp("/review");
    await startAll(userEvent.setup());
    expect(
      await screen.findByText("Inspector passed version 1. No open questions."),
    ).toBeInTheDocument();
    passed.unmount();
    cleanup();

    seedLine([item("s1", "Spec wait", { number: 1 })]);
    renderApp("/review");
    await startAll(userEvent.setup());
    expect(await screen.findByText("Not inspected.")).toBeInTheDocument();
  });

  it("DBOX-03 approves with the trimmed box text as the reason", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const watched = watchReview();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.type(
      await screen.findByRole("textbox", { name: boxName }),
      "  Looks good.  ",
    );
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(
      await screen.findByText("#1 approved. Moved to Build."),
    ).toBeInTheDocument();
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toEqual({
      decision: "approve",
      comment: "Looks good.",
    });
    watched.stop();
  });

  it("DBOX-03 approves with no comment when the box is empty", async () => {
    seedLine([item("s1", "First spec", { number: 1 })]);
    const watched = watchReview();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(await screen.findByRole("button", { name: "Approve" }));
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toEqual({ decision: "approve" });
    watched.stop();
  });

  it("DBOX-04 comments from the box and stays on the item", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const watched = watchMessages();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const field = await screen.findByRole("textbox", { name: boxName });
    expect(screen.getByRole("button", { name: "Comment" })).toBeDisabled();
    await user.type(field, "Please check the timeout.");
    await user.click(screen.getByRole("button", { name: "Comment" }));
    expect(
      await screen.findByText("Please check the timeout."),
    ).toBeInTheDocument();
    expect(field).toHaveValue("");
    expect(
      screen.getByRole("heading", { name: /Spec wait/ }),
    ).toBeInTheDocument();
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toEqual({
      kind: "comment",
      body: "Please check the timeout.",
    });
    watched.stop();
  });

  it("DBOX-04 keeps the box text when a comment fails", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    server.use(
      http.post("/api/items/:itemId/messages", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "Could not send." } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const field = await screen.findByRole("textbox", { name: boxName });
    await user.type(field, "Keep me");
    await user.click(screen.getByRole("button", { name: "Comment" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not send.",
    );
    expect(field).toHaveValue("Keep me");
    expect(
      screen.getByRole("heading", { name: /Spec wait/ }),
    ).toBeInTheDocument();
  });

  it("DBOX-05 opens request changes with findings and the box text", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [
        inspection("findings", [{ severity: "major", text: "broken lock" }]),
      ],
    });
    const watched = watchReview();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.type(
      await screen.findByRole("textbox", { name: boxName }),
      "Also fix the copy.",
    );
    await user.click(screen.getByRole("button", { name: "Request changes" }));
    const dialog = await screen.findByRole("dialog", {
      name: "Request changes",
    });
    expect(
      within(dialog).getByLabelText("What should the builder change?"),
    ).toHaveValue("MAJOR: broken lock\nAlso fix the copy.");
    expect(watched.calls).toHaveLength(0);
    await user.click(
      within(dialog).getByRole("button", { name: "Request changes" }),
    );
    expect(
      await screen.findByText("#1 changes requested."),
    ).toBeInTheDocument();
    watched.stop();
  });

  it("DBOX-06 moves Send back into the decision box menu", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await screen.findByRole("button", { name: "Approve" });
    await openItemMenu(user, "Spec wait");
    expect(
      screen.queryByRole("menuitem", { name: "Send back..." }),
    ).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.type(
      screen.getByRole("textbox", { name: boxName }),
      "Needs a rewrite.",
    );
    await openBoxMenu(user);
    await user.click(screen.getByRole("menuitem", { name: "Send back..." }));
    const dialog = await screen.findByRole("dialog", {
      name: "Send back to an earlier station",
    });
    expect(within(dialog).getByLabelText("Why?")).toHaveValue(
      "Needs a rewrite.",
    );
  });

  it("DBOX-07 blocks a reason longer than 2,000 code points", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const watched = watchReview();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const field = await screen.findByRole("textbox", { name: boxName });
    await user.click(field);
    await user.paste("a".repeat(2001));
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(reasonLimit);
    expect(watched.calls).toHaveLength(0);

    await user.clear(field);
    await user.paste("b".repeat(2000));
    await user.click(screen.getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toMatchObject({
      decision: "approve",
      comment: "b".repeat(2000),
    });
    watched.stop();
  });

  it("DBOX-07 blocks a long request-changes or send-back reason", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [
        inspection("findings", [{ severity: "minor", text: "n".repeat(1990) }]),
      ],
    });
    const watched = watchReview();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.type(
      await screen.findByRole("textbox", { name: boxName }),
      "too much extra text here",
    );
    await user.click(screen.getByRole("button", { name: "Request changes" }));
    const changes = await screen.findByRole("dialog", {
      name: "Request changes",
    });
    expect(await within(changes).findByRole("alert")).toHaveTextContent(
      reasonLimit,
    );
    await user.click(
      within(changes).getByRole("button", { name: "Request changes" }),
    );
    expect(within(changes).getByRole("alert")).toHaveTextContent(reasonLimit);
    expect(watched.calls).toHaveLength(0);
    await user.click(within(changes).getByRole("button", { name: "Cancel" }));

    await user.clear(screen.getByRole("textbox", { name: boxName }));
    await user.click(screen.getByRole("textbox", { name: boxName }));
    await user.paste("c".repeat(2001));
    await openBoxMenu(user);
    await user.click(screen.getByRole("menuitem", { name: "Send back..." }));
    const send = await screen.findByRole("dialog", {
      name: "Send back to an earlier station",
    });
    expect(await within(send).findByRole("alert")).toHaveTextContent(
      reasonLimit,
    );
    const sendButton = within(send).getByRole("button", { name: "Send back" });
    await waitFor(() => expect(sendButton).toBeEnabled());
    await user.click(sendButton);
    expect(within(send).getByRole("alert")).toHaveTextContent(reasonLimit);
    expect(watched.calls).toHaveLength(0);
    watched.stop();
  });

  it("DBOX-07 still allows a long comment from the box", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const watched = watchMessages();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    const field = await screen.findByRole("textbox", { name: boxName });
    await user.click(field);
    await user.paste("d".repeat(2001));
    await user.click(screen.getByRole("button", { name: "Comment" }));
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toEqual({
      kind: "comment",
      body: "d".repeat(2001),
    });
    watched.stop();
  });

  it("DBOX-08 turns Comment into a question and hides decisions", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const watched = watchMessages();
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await screen.findByRole("button", { name: "Approve" });
    await openBoxMenu(user);
    const toggle = screen.getByRole("menuitemcheckbox", {
      name: "Needs an answer",
    });
    expect(toggle).toHaveAttribute("aria-checked", "false");
    await user.click(toggle);
    expect(screen.getByRole("button", { name: "Approve" })).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "Request changes" }),
    ).toBeDisabled();
    await openBoxMenu(user);
    expect(
      screen.getByRole("menuitemcheckbox", { name: "Needs an answer" }),
    ).toHaveAttribute("aria-checked", "true");
    expect(
      screen.getByRole("menuitem", { name: "Send back..." }),
    ).toHaveAttribute("aria-disabled", "true");
    await user.keyboard("{Escape}");
    await user.type(
      screen.getByRole("textbox", { name: boxName }),
      "Which timeout?",
    );
    await user.click(screen.getByRole("button", { name: "Comment" }));
    await waitFor(() => expect(watched.calls).toHaveLength(1));
    expect(watched.calls[0]).toEqual({
      kind: "question",
      body: "Which timeout?",
    });
    watched.stop();
  });

  it("DBOX-09 disables Approve for an open question or a blocking finding", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    db.messages = {
      s1: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          stationId: specId,
          kind: "question",
          role: "human",
          author: "Ada Lovelace",
          body: "Which limit?",
          replyTo: null,
          resolved: false,
          createdAt,
        },
      ],
    };
    const user = userEvent.setup();
    const questions = renderApp("/review");
    await startAll(user);
    const line = await screen.findByText(
      "Answer 1 question before you approve.",
    );
    const approve = screen.getByRole("button", { name: "Approve" });
    expect(approve).toBeDisabled();
    expect(approve).toHaveAttribute("aria-describedby", line.id);
    questions.unmount();
    cleanup();

    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [
        inspection("findings", [{ severity: "major", text: "broken lock" }]),
      ],
      configs: {
        [specId]: config({ enabled: true, blocksApproval: true }),
      },
    });
    const blocking = renderApp("/review");
    await startAll(userEvent.setup());
    const findingsLine = await screen.findByText(
      "Inspector found 1 major, 0 minor.",
    );
    const blocked = screen.getByRole("button", { name: "Approve" });
    await waitFor(() => expect(blocked).toBeDisabled());
    expect(blocked).toHaveAttribute("aria-describedby", findingsLine.id);
    blocking.unmount();
    cleanup();

    seedLine([item("s1", "Spec wait", { number: 1 })], {
      inspections: [
        inspection("findings", [{ severity: "major", text: "broken lock" }]),
      ],
      configs: {
        [specId]: config({ enabled: true, blocksApproval: false }),
      },
    });
    renderApp("/review");
    await startAll(userEvent.setup());
    expect(
      await screen.findByText("Inspector found 1 major, 0 minor."),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled(),
    );
  });

  it("DBOX-10 shows only Comment after the entry is handled", async () => {
    seedLine([
      item("s1", "First spec", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    await screen.findByRole("heading", { name: /Second spec/ });
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByText("Skipped")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: boxName })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Comment" })).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Approve" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
  });

  it("DBOX-11 shows the reading line for an older version or another station", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })], {
      older: true,
      proposalArtifact: true,
    });
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await screen.findByRole("button", { name: "Approve" });
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "2",
    );
    expect(
      await screen.findByText(/You are reading version 2\./),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Go to version 3." }),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: boxName })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Comment" })).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Approve" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Go to version 3." }));
    await screen.findByRole("button", { name: "Approve" });
    await chooseConversationStation(user, "Proposal");
    expect(
      await within(box()).findByText(/You are reading Proposal\./),
    ).toBeInTheDocument();
    expect(
      within(box()).getByRole("button", { name: "Go to Spec." }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("textbox", { name: boxName }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Comment" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText("This is an earlier station. Switch to Spec to write."),
    ).toBeInTheDocument();
  });

  it("DBOX-12 keeps the item-page buttons on narrow screens and outside a review", async () => {
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    const user = userEvent.setup();
    for (const width of [1023, 800]) {
      setViewportWidth(width);
      const view = renderApp("/review");
      await startAll(user);
      expect(
        await screen.findByRole("button", {
          name: "Approve and move to Build",
        }),
      ).toBeInTheDocument();
      expect(document.querySelector("[data-slot='decision-box']")).toBeNull();
      await user.click(screen.getByRole("tab", { name: "Conversation" }));
      expect(
        screen.getByRole("textbox", { name: "Message" }),
      ).toBeInTheDocument();
      view.unmount();
      cleanup();
    }

    setViewportWidth(1280);
    seedLine([item("s1", "Spec wait", { number: 1 })]);
    renderApp("/items/s1");
    expect(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    ).toBeInTheDocument();
    expect(document.querySelector("[data-slot='decision-box']")).toBeNull();
    expect(
      screen.getByRole("textbox", { name: "Message" }),
    ).toBeInTheDocument();
  });

  it("keeps the narrow comment draft after a decision", async () => {
    setViewportWidth(800);
    seedLine([
      item("s1", "Spec wait", { number: 1 }),
      item("s2", "Second spec", {
        number: 2,
        statusChangedAt: "2026-12-02T00:00:00.000Z",
      }),
    ]);
    const user = userEvent.setup();
    renderApp("/review");
    await startAll(user);
    await user.click(await screen.findByRole("tab", { name: "Conversation" }));
    await user.type(
      await screen.findByRole("textbox", { name: "Message" }),
      "Keep this note",
    );
    await user.click(screen.getByRole("tab", { name: "Document" }));
    await user.click(
      await screen.findByRole("button", { name: "Approve and move to Build" }),
    );
    expect(
      await screen.findByRole("heading", { name: /Second spec/ }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(
      await screen.findByRole("heading", { name: /Spec wait/ }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(screen.getByRole("textbox", { name: "Message" })).toHaveValue(
      "Keep this note",
    );
  });

  it.each([1280, 1024, 1023, 800])(
    "covers the width matrix at %ipx",
    async (width) => {
      setViewportWidth(width);
      seedLine([item("s1", "Spec wait", { number: 1 })]);
      const user = userEvent.setup();
      renderApp("/review");
      await startAll(user);
      if (width >= 1024) {
        expect(
          await screen.findByRole("button", { name: "Approve" }),
        ).toBeInTheDocument();
        expect(box()).toBeInTheDocument();
        expect(
          screen.queryByRole("button", { name: "Approve and move to Build" }),
        ).not.toBeInTheDocument();
      } else {
        expect(
          await screen.findByRole("button", {
            name: "Approve and move to Build",
          }),
        ).toBeInTheDocument();
        expect(document.querySelector("[data-slot='decision-box']")).toBeNull();
      }
    },
  );
});
