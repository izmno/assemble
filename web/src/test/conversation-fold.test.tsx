import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import {
  clearedLineLabel,
  foldedSummary,
  groupAutomaticNotes,
  groupConversation,
  isBareApproval,
  isClearedNote,
  versionOfTime,
} from "@/lib/conversation-fold";
import { conversationEntries } from "@/lib/conversation-messages";
import { db, type MockArtifact, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { chooseConversationStation } from "./item-page-helpers";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const v1At = "2026-12-02T00:00:00.000Z";
const afterV1 = "2026-12-02T01:00:00.000Z";
const v2At = "2026-12-03T00:00:00.000Z";
const afterV2 = "2026-12-03T01:00:00.000Z";
const beforeV1 = "2026-12-01T12:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(
  version: number,
  createdAt: string,
  status = "current",
): MockArtifact {
  return {
    version,
    stationId: specId,
    type: "text",
    status,
    content: `Draft v${version}`,
    note: null,
    createdBy: "Ada Lovelace",
    createdAt,
  };
}

function stored(
  partial: Partial<MockMessage> &
    Pick<MockMessage, "id" | "body" | "kind" | "createdAt">,
): MockMessage {
  return {
    stationId: specId,
    role: "human",
    author: "Ada Lovelace",
    replyTo: null,
    resolved: false,
    ...partial,
  };
}

function seed(extra: { stationId?: string | null } = {}) {
  const stationId = extra.stationId === undefined ? specId : extra.stationId;
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId,
      status: "in_progress",
      statusChangedAt: created,
    },
  ];
}

async function conversation() {
  return screen.findByRole("complementary", { name: "Conversation" });
}

describe("conversation fold helpers", () => {
  it("assigns a message to the newest version that existed when it was written", () => {
    const versions = [
      artifact(1, v1At, "superseded"),
      artifact(2, v2At, "current"),
    ];
    expect(versionOfTime(beforeV1, versions)).toBe("before");
    expect(versionOfTime(afterV1, versions)).toBe(1);
    expect(versionOfTime(afterV2, versions)).toBe(2);
  });

  it("keeps an answer with its question", () => {
    const versions = [
      artifact(1, v1At, "superseded"),
      artifact(2, v2At, "current"),
    ];
    const parts = groupConversation(
      [
        stored({
          id: "q1",
          kind: "question",
          body: "Which limit?",
          createdAt: afterV1,
        }),
        stored({
          id: "a1",
          kind: "answer",
          body: "Ten tries",
          replyTo: "q1",
          createdAt: afterV2,
        }),
      ],
      versions,
    );
    expect(parts.map((part) => part.key)).toEqual([1, 2]);
    expect(parts[0]?.messages.map((message) => message.body)).toEqual([
      "Which limit?",
      "Ten tries",
    ]);
  });

  it("summarizes findings, decisions, and message counts", () => {
    const findings = groupConversation(
      [
        stored({
          id: "i1",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v1 (agent): findings.\n\n- major: one\n- minor: two",
          createdAt: afterV1,
        }),
        stored({
          id: "d1",
          kind: "comment",
          body: "Requested changes on v1.\n\nnarrow it",
          createdAt: afterV1,
        }),
      ],
      [artifact(1, v1At)],
    )[0];
    expect(findings && foldedSummary(findings)).toBe(
      "2 findings, changes requested",
    );
    const one = groupConversation(
      [
        stored({
          id: "i2",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v1 (human): findings.\n\n- major: only",
          createdAt: afterV1,
        }),
      ],
      [artifact(1, v1At)],
    )[0];
    expect(one && foldedSummary(one)).toBe("1 finding");
    const plain = groupConversation(
      [
        stored({
          id: "m1",
          kind: "comment",
          body: "one",
          createdAt: afterV1,
        }),
        stored({
          id: "m2",
          kind: "comment",
          body: "two",
          createdAt: afterV1,
        }),
        stored({
          id: "m3",
          kind: "comment",
          body: "three",
          createdAt: afterV1,
        }),
        stored({
          id: "m4",
          kind: "comment",
          body: "four",
          createdAt: afterV1,
        }),
      ],
      [artifact(1, v1At)],
    )[0];
    expect(plain && foldedSummary(plain)).toBe("4 messages");
  });

  it("groups cleared notes and bare approvals", () => {
    expect(
      isClearedNote(
        stored({
          id: "c1",
          kind: "comment",
          body: "Cleared: first",
          createdAt: afterV1,
        }),
      ),
    ).toBe(true);
    expect(
      isBareApproval(
        stored({
          id: "p1",
          kind: "comment",
          body: "Approved v2.",
          createdAt: afterV1,
        }),
      ),
    ).toBe(true);
    expect(
      isBareApproval(
        stored({
          id: "p2",
          kind: "comment",
          body: "Approved v2.\n\nship it",
          createdAt: afterV1,
        }),
      ),
    ).toBe(false);
    const groups = groupAutomaticNotes(
      conversationEntries([
        stored({
          id: "c1",
          kind: "comment",
          body: "Cleared: one",
          createdAt: afterV1,
        }),
        stored({
          id: "c2",
          kind: "comment",
          author: "Ada Lovelace",
          body: "Cleared: two",
          createdAt: afterV1,
        }),
        stored({
          id: "c3",
          kind: "comment",
          body: "Cleared: three",
          createdAt: afterV1,
        }),
      ]),
    );
    expect(groups).toHaveLength(1);
    expect(groups[0]?.type).toBe("cleared");
    if (groups[0]?.type === "cleared") {
      expect(clearedLineLabel(groups[0].messages)).toBe(
        "Ada Lovelace cleared 3 upstream changes",
      );
    }
    expect(
      clearedLineLabel([
        stored({
          id: "c1",
          kind: "comment",
          author: "Ada Lovelace",
          body: "Cleared: one",
          createdAt: afterV1,
        }),
        stored({
          id: "c2",
          kind: "comment",
          author: "Grace Hopper",
          body: "Cleared: two",
          createdAt: afterV1,
        }),
      ]),
    ).toBe("2 upstream changes cleared");
  });
});

describe("conversation folding", () => {
  beforeEach(() => {
    setViewportWidth(1280);
  });

  it("FLD-01 and FLD-02 keep a late answer with its question and open only the newest part", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "q1",
          kind: "question",
          body: "Which limit?",
          createdAt: afterV1,
        }),
        stored({
          id: "a1",
          kind: "answer",
          body: "Ten tries",
          replyTo: "q1",
          resolved: false,
          createdAt: afterV2,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    db.messages[itemId] = (db.messages[itemId] ?? []).map((message) =>
      message.id === "q1" ? { ...message, resolved: true } : message,
    );
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Newest note")).toBeInTheDocument();
    expect(within(aside).getByText("Version 2")).toBeInTheDocument();
    expect(within(aside).queryByText("Which limit?")).not.toBeInTheDocument();
    expect(within(aside).queryByText("Ten tries")).not.toBeInTheDocument();
    const folded = within(aside).getByRole("button", { name: /Version 1/ });
    expect(folded).toHaveAttribute("aria-expanded", "false");
    await user.click(folded);
    expect(within(aside).getByText("Which limit?")).toBeInTheDocument();
    expect(within(aside).getByText("Ten tries")).toBeInTheDocument();
  });

  it("FLD-01 and FLD-08 fold messages written before version 1", async () => {
    seed();
    db.artifacts = { [itemId]: [artifact(1, v1At)] };
    db.messages = {
      [itemId]: [
        stored({
          id: "b1",
          kind: "comment",
          body: "Before the draft",
          createdAt: beforeV1,
        }),
        stored({
          id: "n1",
          kind: "comment",
          body: "After the draft",
          createdAt: afterV1,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByText("After the draft"),
    ).toBeInTheDocument();
    const before = within(aside).getByRole("button", {
      name: /Before version 1/,
    });
    expect(before).toHaveAttribute("aria-expanded", "false");
    expect(before).toHaveTextContent("1 message");
    expect(
      within(aside).queryByText("Before the draft"),
    ).not.toBeInTheDocument();
  });

  it("FLD-03 shows findings, decisions, and message counts on folded rows", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        artifact(1, v1At, "superseded"),
        artifact(2, v2At, "superseded"),
        artifact(3, "2026-12-04T00:00:00.000Z"),
      ],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "p1",
          kind: "comment",
          body: "plain one",
          createdAt: afterV1,
        }),
        stored({
          id: "p2",
          kind: "comment",
          body: "plain two",
          createdAt: afterV1,
        }),
        stored({
          id: "p3",
          kind: "comment",
          body: "plain three",
          createdAt: afterV1,
        }),
        stored({
          id: "p4",
          kind: "comment",
          body: "plain four",
          createdAt: afterV1,
        }),
        stored({
          id: "i2",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v2 (agent): findings.\n\n- major: broken lock",
          createdAt: afterV2,
        }),
        stored({
          id: "i3",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v2 (human): findings.\n\n- major: one\n- minor: two",
          createdAt: "2026-12-03T02:00:00.000Z",
        }),
        stored({
          id: "d3",
          kind: "comment",
          body: "Requested changes on v2.\n\nnarrow it",
          createdAt: "2026-12-03T03:00:00.000Z",
        }),
        stored({
          id: "n3",
          kind: "comment",
          body: "Version three note",
          createdAt: "2026-12-04T01:00:00.000Z",
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByText("Version three note"),
    ).toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: /Version 1/ }),
    ).toHaveTextContent("4 messages");
    expect(
      within(aside).getByRole("button", { name: /Version 2/ }),
    ).toHaveTextContent("3 findings, changes requested");
  });

  it("FLD-03 shows one finding on a folded row", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "i1",
          kind: "comment",
          role: "inspector",
          body: "Inspection of v1 (agent): findings.\n\n- major: broken lock",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Newest note")).toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: /Version 1/ }),
    ).toHaveTextContent("1 finding");
  });

  it("FLD-04 keeps an open question visible below a folded row", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "q1",
          kind: "question",
          body: "Still open?",
          createdAt: afterV1,
        }),
        stored({
          id: "c1",
          kind: "comment",
          body: "Hidden v1 note",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Still open?")).toBeInTheDocument();
    expect(within(aside).getByText("Newest note")).toBeInTheDocument();
    expect(within(aside).queryByText("Hidden v1 note")).not.toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: /Version 1/ }),
    ).toBeInTheDocument();
  });

  it("FLD-05 opens a part when an older document version is chosen", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "c1",
          kind: "comment",
          body: "Version one note",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Newest note")).toBeInTheDocument();
    expect(
      within(aside).queryByText("Version one note"),
    ).not.toBeInTheDocument();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(
      await within(aside).findByText("Version one note"),
    ).toBeInTheDocument();
  });

  it("FLD-06 shows cleared notes and bare approvals as grey lines", async () => {
    seed();
    db.artifacts = { [itemId]: [artifact(1, v1At)] };
    db.messages = {
      [itemId]: [
        stored({
          id: "c1",
          kind: "comment",
          body: "Cleared: first upstream",
          createdAt: afterV1,
        }),
        stored({
          id: "note",
          kind: "comment",
          body: "A normal comment",
          createdAt: afterV1,
        }),
        stored({
          id: "c2",
          kind: "comment",
          body: "Cleared: second",
          createdAt: afterV1,
        }),
        stored({
          id: "c3",
          kind: "comment",
          body: "Cleared: third",
          createdAt: afterV1,
        }),
        stored({
          id: "c4",
          kind: "comment",
          body: "Cleared: fourth",
          createdAt: afterV1,
        }),
        stored({
          id: "ok",
          kind: "comment",
          body: "Approved v1.",
          createdAt: afterV1,
        }),
        stored({
          id: "why",
          kind: "comment",
          body: "Approved v1.\n\nlooks good",
          createdAt: afterV1,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByRole("button", {
        name: "Cleared: first upstream",
      }),
    ).toHaveAttribute("aria-expanded", "false");
    const grouped = within(aside).getByRole("button", {
      name: "Ada Lovelace cleared 3 upstream changes",
    });
    expect(grouped).toHaveAttribute("aria-expanded", "false");
    expect(
      within(aside).queryByText("Cleared: second"),
    ).not.toBeInTheDocument();
    await user.click(grouped);
    expect(grouped).toHaveAttribute("aria-expanded", "true");
    expect(within(aside).getByText("Cleared: second")).toBeInTheDocument();
    expect(within(aside).getByText("Cleared: third")).toBeInTheDocument();
    expect(within(aside).getByText("Cleared: fourth")).toBeInTheDocument();
    expect(within(aside).getAllByText("Approved v1").length).toBeGreaterThan(0);
    expect(within(aside).queryByText("Approved v1.")).not.toBeInTheDocument();
    expect(within(aside).getByText("looks good")).toBeInTheDocument();
    expect(
      within(aside)
        .getAllByText("Approved v1")
        .some((node) => node.className.includes("text-muted-foreground")),
    ).toBe(true);
  });

  it("FLD-07 lists Inbox under Earlier stations at the first station and returns from another station", async () => {
    seed({ stationId: inputId });
    db.artifacts = {
      [itemId]: [
        {
          ...artifact(1, v1At),
          stationId: inputId,
        },
      ],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "in1",
          stationId: inputId,
          kind: "comment",
          body: "Input note",
          createdAt: afterV1,
        }),
        stored({
          id: "ix1",
          stationId: null,
          kind: "comment",
          body: "Inbox note",
          createdAt: afterV1,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    const earlier = await within(aside).findByRole("button", {
      name: /Earlier stations/,
    });
    expect(earlier).toHaveTextContent("Earlier stations: Inbox");
    await chooseConversationStation(user, "Inbox");
    expect(await within(aside).findByText("Inbox note")).toBeInTheDocument();
    expect(
      within(aside).getByText(/You are reading Inbox\./),
    ).toBeInTheDocument();
    await user.click(
      within(aside).getByRole("button", { name: "Back to Input." }),
    );
    expect(await within(aside).findByText("Input note")).toBeInTheDocument();
    expect(
      await screen.findByRole("heading", { name: "Artifact v1 (current)" }),
    ).toBeInTheDocument();
  });

  it("FLD-08 shows one open list for the Inbox and when versions cannot be loaded", async () => {
    seed({ stationId: null });
    db.messages = {
      [itemId]: [
        stored({
          id: "ix1",
          stationId: null,
          kind: "comment",
          body: "Inbox one",
          createdAt: beforeV1,
        }),
        stored({
          id: "ix2",
          stationId: null,
          kind: "comment",
          body: "Inbox two",
          createdAt: afterV1,
        }),
      ],
    };
    const inbox = renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Inbox one")).toBeInTheDocument();
    expect(within(aside).getByText("Inbox two")).toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: /Version / }),
    ).not.toBeInTheDocument();
    expect(
      within(aside).queryByRole("button", { name: /Before version 1/ }),
    ).not.toBeInTheDocument();
    inbox.unmount();

    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "c1",
          kind: "comment",
          body: "Version one note",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    server.use(
      http.get("/api/items/:itemId/artifacts", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "nope" } },
          { status: 500 },
        ),
      ),
    );
    renderApp(`/items/${itemId}`);
    const failed = await conversation();
    expect(
      await within(failed).findByText("Version one note"),
    ).toBeInTheDocument();
    expect(within(failed).getByText("Newest note")).toBeInTheDocument();
    expect(
      within(failed).queryByRole("button", { name: /Version 1/ }),
    ).not.toBeInTheDocument();
  });

  it("FLD-09 keeps every message and puts a new comment in the newest open part", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "c1",
          kind: "comment",
          body: "Version one note",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Newest note",
          createdAt: afterV2,
        }),
      ],
    };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(await within(aside).findByText("Newest note")).toBeInTheDocument();
    await user.click(within(aside).getByRole("button", { name: /Version 1/ }));
    expect(within(aside).getByText("Version one note")).toBeInTheDocument();
    await user.type(within(aside).getByLabelText("Message"), "Fresh comment");
    await user.click(within(aside).getByRole("button", { name: "Send" }));
    expect(await within(aside).findByText("Fresh comment")).toBeInTheDocument();
    expect(within(aside).getByText("Version one note")).toBeInTheDocument();
    expect(within(aside).getByText("Newest note")).toBeInTheDocument();
  });

  it("folds the previous newest part when a new version arrives and keeps a user-opened part open", async () => {
    seed();
    db.artifacts = {
      [itemId]: [artifact(1, v1At, "superseded"), artifact(2, v2At)],
    };
    db.messages = {
      [itemId]: [
        stored({
          id: "c1",
          kind: "comment",
          body: "Version one note",
          createdAt: afterV1,
        }),
        stored({
          id: "n2",
          kind: "comment",
          body: "Version two note",
          createdAt: afterV2,
        }),
      ],
    };
    const user = userEvent.setup();
    const view = renderApp(`/items/${itemId}`);
    const aside = await conversation();
    expect(
      await within(aside).findByText("Version two note"),
    ).toBeInTheDocument();
    await user.click(within(aside).getByRole("button", { name: /Version 1/ }));
    expect(within(aside).getByText("Version one note")).toBeInTheDocument();

    db.artifacts = {
      [itemId]: [
        artifact(1, v1At, "superseded"),
        artifact(2, v2At, "superseded"),
        artifact(3, "2026-12-04T00:00:00.000Z"),
      ],
    };
    db.messages = {
      [itemId]: [
        ...(db.messages[itemId] ?? []),
        stored({
          id: "n3",
          kind: "comment",
          body: "Version three note",
          createdAt: "2026-12-04T01:00:00.000Z",
        }),
      ],
    };
    await view.queryClient.invalidateQueries({
      queryKey: ["items", itemId],
    });
    expect(
      await within(aside).findByText("Version three note"),
    ).toBeInTheDocument();
    expect(within(aside).getByText("Version one note")).toBeInTheDocument();
    expect(
      within(aside).queryByText("Version two note"),
    ).not.toBeInTheDocument();
    expect(
      within(aside).getByRole("button", { name: /Version 2/ }),
    ).toHaveAttribute("aria-expanded", "false");
    await waitFor(() => {
      expect(within(aside).getByText("Version 3")).toBeInTheDocument();
    });
  });
});
