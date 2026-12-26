import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockArtifact, type MockMessage } from "@/mocks/db";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const questionId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt: created };
}

function artifact(
  version: number,
  stationId: string,
  status: string,
  content: string,
): MockArtifact {
  return {
    version,
    stationId,
    type: "text",
    status,
    content,
    note: null,
    createdBy: "Ada Lovelace",
    createdAt: created,
    inspections: [],
  };
}

function question(): MockMessage {
  return {
    id: questionId,
    stationId: inputId,
    kind: "question",
    role: "builder",
    author: "Grace Hopper",
    body: "Which limit?",
    replyTo: null,
    resolved: false,
    createdAt: created,
  };
}

function seed(extra: { stationId?: string | null; status?: string } = {}) {
  db.authenticated = true;
  db.stations = [station(inputId, "Input", 1), station(specId, "Spec", 2)];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description: "Too many tries.",
      source: null,
      createdAt: created,
      stationId: extra.stationId === undefined ? inputId : extra.stationId,
      status: extra.status ?? "awaiting_review",
      statusChangedAt: created,
    },
  ];
  db.artifacts = {
    [itemId]: [
      artifact(1, inputId, "superseded", "First draft"),
      artifact(2, inputId, "current", "Current draft"),
      artifact(1, specId, "current", "Spec draft"),
    ],
  };
}

function mockScroll() {
  return {
    get y() {
      return window.scrollY;
    },
    set y(next: number) {
      window.scrollTo(0, next);
    },
  };
}

describe("phone tabs", () => {
  beforeEach(() => {
    setViewportWidth(390);
  });

  it("PHO-01 shows three tabs on small screens and two columns on a wide screen", async () => {
    seed({ status: "in_progress" });
    for (const width of [390, 800]) {
      setViewportWidth(width);
      const view = renderApp(`/items/${itemId}`);
      await screen.findByRole("heading", {
        level: 1,
        name: /Rate-limit login/,
      });
      const tabs = screen.getByRole("tablist", { name: "Item" });
      expect(
        within(tabs)
          .getAllByRole("tab")
          .map((tab) => tab.textContent),
      ).toEqual(["Document", "Conversation", "Details"]);
      expect(screen.getByRole("tab", { name: "Document" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      expect(screen.getByRole("region", { name: "Document" })).toBeVisible();
      expect(
        screen.queryByRole("complementary", { name: "Conversation" }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("region", { name: "Description" }),
      ).not.toBeInTheDocument();
      view.unmount();
    }

    setViewportWidth(1280);
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1, name: /Rate-limit login/ });
    expect(screen.queryByRole("tab", { name: "Document" })).toBeNull();
    expect(screen.getByRole("tab", { name: "Conversation" })).toBeVisible();
    expect(screen.getByRole("region", { name: "Document" })).toBeVisible();
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeVisible();
  });

  it("PHO-01 keeps Conversation after resizing from 390px to 1280px", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}?tab=conversation`);
    await screen.findByRole("tab", { name: "Conversation" });
    expect(screen.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    setViewportWidth(1280);
    expect(
      await screen.findByRole("complementary", { name: "Conversation" }),
    ).toBeVisible();
    expect(screen.queryByRole("tab", { name: "Document" })).toBeNull();
    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(screen.getByRole("region", { name: "Description" })).toBeVisible();
  });

  it("PHO-02 counts open questions on the Conversation tab", async () => {
    seed({ status: "in_progress" });
    db.messages = { [itemId]: [question()] };
    const one = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Conversation (1)" }),
    ).toBeInTheDocument();
    one.unmount();

    db.messages = {
      [itemId]: [
        question(),
        { ...question(), id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" },
      ],
    };
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("tab", { name: "Conversation (2)" }),
    ).toBeInTheDocument();
  });

  it("PHO-03 records the tab in the address and restores it with Back", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    const { router } = renderApp(`/items/${itemId}`);
    await screen.findByRole("tab", { name: "Document" });
    const start = router.history.length;

    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(router.state.location.search).toEqual({ tab: "conversation" });
    expect(router.history.length).toBe(start + 1);

    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(router.history.length).toBe(start + 1);

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(router.state.location.search).toEqual({ tab: "details" });

    act(() => {
      router.history.back();
    });
    await waitFor(() => {
      expect(screen.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
    });
  });

  it("PHO-03 opens the tab named in the address", async () => {
    seed({ status: "in_progress" });
    const opened = renderApp(`/items/${itemId}?tab=details`);
    expect(await screen.findByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    opened.unmount();
  });

  it("PHO-03 keeps the chosen tab after a live item update", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    const { queryClient } = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("tab", { name: "Details" }));
    const item = db.items[0];
    if (!item) throw new Error("missing item");
    item.title = "Updated title";
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    expect(
      await screen.findByRole("heading", { level: 1, name: /Updated title/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("PHO-04 restores each tab's scroll position", async () => {
    seed({ status: "in_progress" });
    const scroll = mockScroll();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("tab", { name: "Document" });
    scroll.y = 600;
    window.dispatchEvent(new Event("scroll"));
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(scroll.y).toBe(0);
    scroll.y = 120;
    window.dispatchEvent(new Event("scroll"));
    await user.click(screen.getByRole("tab", { name: "Document" }));
    expect(scroll.y).toBe(600);
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(scroll.y).toBe(120);
  });

  it("PHO-04 keeps the saved Conversation scroll when Back restores the page", async () => {
    seed({ status: "in_progress" });
    const scroll = mockScroll();
    const user = userEvent.setup();
    const { router } = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("tab", { name: "Conversation" }));
    scroll.y = 700;
    window.dispatchEvent(new Event("scroll"));
    act(() => {
      router.history.back();
    });
    await waitFor(() => {
      expect(screen.getByRole("tab", { name: "Document" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
    });
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(scroll.y).toBe(700);
  });

  it("PHO-04 keeps Conversation scroll when Back arrives before the scroll event", async () => {
    seed({ status: "in_progress" });
    const scroll = mockScroll();
    const user = userEvent.setup();
    const { router } = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("tab", { name: "Conversation" }));
    scroll.y = 1458;
    window.dispatchEvent(new Event("scroll"));
    scroll.y = 700;
    let tabWhenLeaving: string | null = null;
    const unsubscribe = router.subscribe("onBeforeNavigate", () => {
      const selected = document.querySelector(
        '[role="tab"][aria-selected="true"]',
      );
      tabWhenLeaving = selected?.textContent?.trim() ?? null;
    });
    act(() => {
      router.history.back();
    });
    unsubscribe();
    expect(tabWhenLeaving).toMatch(/^Conversation/);
    await waitFor(() => {
      expect(screen.getByRole("tab", { name: "Document" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
    });
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(scroll.y).toBe(700);
  });

  it("PHO-05 shows the short step and opens the list of steps", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const short = await screen.findByRole("button", {
      name: /Input/,
    });
    expect(short).toHaveAttribute("aria-expanded", "false");
    expect(short).toHaveTextContent("Input");
    expect(short).toHaveTextContent("1 of 2");
    expect(short).toHaveTextContent("Awaiting review");
    expect(
      screen.queryByRole("button", { name: "Spec" }),
    ).not.toBeInTheDocument();
    await user.click(short);
    expect(short).toHaveAttribute("aria-expanded", "true");
    await user.click(screen.getByRole("button", { name: "Spec" }));
    expect(await screen.findByText("Spec draft")).toBeInTheDocument();
  });

  it("PHO-05 shows Inbox on an Inbox item", async () => {
    seed({ stationId: null, status: "in_progress" });
    db.artifacts = {};
    renderApp(`/items/${itemId}`);
    const short = await screen.findByRole("button", { name: "Inbox" });
    expect(short).toHaveAttribute("aria-expanded", "false");
    expect(short).toHaveTextContent("Inbox");
  });

  it("PHO-06 puts review buttons in the bottom bar and opens Conversation from the reason", async () => {
    seed();
    db.messages = { [itemId]: [question()] };
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const bar = await screen.findByRole("button", {
      name: "Approve and move to Spec",
    });
    const bottom = document.querySelector("[data-slot='phone-bottom-bar']");
    if (!(bottom instanceof HTMLElement)) throw new Error("missing bottom bar");
    expect(bottom.contains(bar)).toBe(true);
    const reason = screen.getByRole("button", {
      name: "Answer 1 question to approve",
    });
    expect(
      reason.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    await user.click(reason);
    expect(
      screen.getByRole("tab", { name: "Conversation (1)" }),
    ).toHaveAttribute("aria-selected", "true");
  });

  it("PHO-06 hides review buttons when the item is not awaiting review", async () => {
    seed({ status: "in_progress" });
    renderApp(`/items/${itemId}`);
    await screen.findByRole("tab", { name: "Document" });
    expect(
      screen.queryByRole("button", { name: /^Approve/ }),
    ).not.toBeInTheDocument();
    expect(document.querySelector("[data-slot='phone-bottom-bar']")).toBeNull();
  });

  it("PHO-07 shows the reading notice in the bottom bar", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.selectOptions(
      await screen.findByRole("combobox", { name: "Version" }),
      "1",
    );
    const notice = await screen.findByText(/You are reading version 1/);
    const bottom = document.querySelector("[data-slot='phone-bottom-bar']");
    if (!(bottom instanceof HTMLElement)) throw new Error("missing bottom bar");
    expect(bottom.contains(notice)).toBe(true);
    expect(
      screen.queryByRole("button", { name: /^Approve/ }),
    ).not.toBeInTheDocument();
  });

  it("PHO-08 puts the comment box in the bottom bar on Conversation", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("tab", { name: "Conversation" }));
    const message = await screen.findByLabelText("Message");
    const bottom = document.querySelector("[data-slot='phone-bottom-bar']");
    if (!(bottom instanceof HTMLElement)) throw new Error("missing bottom bar");
    expect(bottom.contains(message)).toBe(true);
    expect(
      screen.queryByRole("button", { name: /^Approve/ }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /1 of 2/ }));
    await user.click(screen.getByRole("button", { name: "Spec" }));
    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(screen.queryByLabelText("Message")).not.toBeInTheDocument();
  });

  it("PHO-09 opens the Conversation tab from conversation=open", async () => {
    seed({ status: "in_progress" });
    renderApp(`/items/${itemId}?conversation=open`);
    expect(
      await screen.findByRole("tab", { name: "Conversation" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeVisible();
  });

  it("PHO-10 removes the sliding panel, jump link, and findings box", async () => {
    seed();
    db.artifacts = {
      [itemId]: [
        {
          ...artifact(2, inputId, "current", "Current draft"),
          inspections: [
            {
              by: "Grace Hopper",
              userId: "55555555-5555-4555-8555-555555555555",
              kind: "agent",
              verdict: "findings",
              findings: [{ severity: "major", text: "broken lock" }],
              summary: null,
              at: created,
            },
          ],
        },
      ],
    };
    db.configs = {
      [inputId]: {
        guidelines: "",
        builder: { instructions: "" },
        inspector: {
          enabled: true,
          instructions: "",
          blocksApproval: true,
        },
        sendBack: "any_earlier",
        revision: 1,
        updatedAt: created,
      },
    };
    renderApp(`/items/${itemId}`);
    await screen.findByRole("tab", { name: "Document" });
    expect(screen.queryByRole("dialog", { name: "Conversation" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: /Conversation -/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
  });

  it("PHO-11 keeps the menu and wide layout", async () => {
    seed();
    const phone = renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("button", { name: /Actions for / }),
    ).toBeInTheDocument();
    phone.unmount();

    setViewportWidth(1280);
    renderApp(`/items/${itemId}?tab=details`);
    expect(await screen.findByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByRole("region", { name: "Description" })).toBeVisible();
    expect(screen.getByRole("region", { name: "Document" })).toBeVisible();
    expect(document.querySelector("[data-slot='phone-bottom-bar']")).toBeNull();
    expect(
      await screen.findByRole("button", { name: "Approve and move to Spec" }),
    ).toBeInTheDocument();
  });

  it("moves between phone tabs with the arrow keys", async () => {
    seed({ status: "in_progress" });
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    const documentTab = await screen.findByRole("tab", { name: "Document" });
    documentTab.focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("tab", { name: "Conversation" })).toHaveFocus();
    expect(screen.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });
});
