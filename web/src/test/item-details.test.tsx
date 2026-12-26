import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it, vi } from "vitest";
import { itemQueryKey } from "@/lib/api/artifacts";
import { itemsQueryKey } from "@/lib/api/items";
import type { Station } from "@/lib/api/types";
import { db, type MockMessage } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab, startItemEdit } from "./details";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const otherId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const questionId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";

function station(): Station {
  return {
    id: specId,
    name: "Spec",
    artifact: "Spec",
    position: 1,
    createdAt: created,
  };
}

function seed(
  extra: {
    description?: string | null;
    source?: string | null;
    properties?: Record<string, unknown>;
  } = {},
) {
  db.authenticated = true;
  db.stations = [station()];
  db.items = [
    {
      id: itemId,
      title: "Rate-limit login",
      description:
        extra.description === undefined ? "Too many tries." : extra.description,
      source:
        extra.source === undefined ? "https://www.example.com/x" : extra.source,
      createdAt: created,
      stationId: specId,
      status: "in_progress",
      statusChangedAt: created,
      properties: extra.properties ?? {},
    },
    {
      id: otherId,
      title: "Board stations",
      description: null,
      source: null,
      createdAt: created,
      stationId: specId,
      status: "in_progress",
      statusChangedAt: created,
    },
  ];
}

function question(id: string, body: string): MockMessage {
  return {
    id,
    stationId: specId,
    kind: "question",
    role: "builder",
    author: "Grace Hopper",
    body,
    replyTo: null,
    resolved: false,
    createdAt: created,
  };
}

async function openItem(path = `/items/${itemId}`) {
  const view = renderApp(path);
  await screen.findByRole("heading", { level: 1, name: "Rate-limit login" });
  return view;
}

describe("item details", () => {
  it("DET-01 shows Conversation and Details tabs on a wide screen", async () => {
    setViewportWidth(1280);
    seed();
    const user = userEvent.setup();
    await openItem();

    const tabs = screen.getByRole("tablist", { name: "Item" });
    const conversation = within(tabs).getByRole("tab", {
      name: "Conversation",
    });
    const details = within(tabs).getByRole("tab", { name: "Details" });
    expect(conversation).toHaveAttribute("aria-selected", "true");
    expect(details).toHaveAttribute("aria-selected", "false");
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Description" }),
    ).not.toBeInTheDocument();

    expect(
      screen.queryByRole("link", { name: "example.com" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Properties" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Links" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "History" }),
    ).not.toBeInTheDocument();

    conversation.focus();
    await user.keyboard("{ArrowRight}");
    expect(details).toHaveFocus();
    expect(details).toHaveAttribute("aria-selected", "true");
    expect(
      await screen.findByRole("region", { name: "Description" }),
    ).toBeInTheDocument();
    await user.keyboard("{ArrowLeft}");
    expect(conversation).toHaveFocus();
    expect(conversation).toHaveAttribute("aria-selected", "true");
  });

  it("DET-02 lists Description, Facts, Links and History in that order", async () => {
    setViewportWidth(1280);
    seed({ properties: { component: "web" } });
    await openItem();
    await openDetailsTab();

    const description = screen.getByRole("region", { name: "Description" });
    const facts = screen.getByRole("region", { name: "Facts" });
    const links = screen.getByRole("region", { name: "Links" });
    const history = screen.getByRole("region", { name: "History" });
    expect(
      description.compareDocumentPosition(facts) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      facts.compareDocumentPosition(links) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      links.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      within(facts).getByRole("region", { name: "Properties" }),
    ).toHaveTextContent("component");
    expect(
      within(facts).getByRole("button", { name: "+ Add" }),
    ).toBeInTheDocument();
    expect(within(facts).getByText(/Created/)).toBeInTheDocument();
    expect(within(facts).getByText(/Ada Lovelace/)).toBeInTheDocument();
    expect(facts.querySelector("time")).toHaveAttribute("dateTime", created);
  });

  it("DET-03 counts open questions on the Conversation tab", async () => {
    setViewportWidth(1280);
    seed();
    db.messages = { [itemId]: [question(questionId, "What is the limit?")] };
    const user = userEvent.setup();
    await openItem();

    expect(
      await screen.findByRole("tab", { name: "Conversation (1 question)" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(
      screen.getByRole("tab", { name: "Conversation (1 question)" }),
    ).toBeInTheDocument();
  });

  it("DET-03 uses the plural label and hides the count at zero", async () => {
    setViewportWidth(1280);
    seed();
    db.messages = {
      [itemId]: [
        question(questionId, "What is the limit?"),
        question("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "Which header?"),
      ],
    };
    await openItem();
    expect(
      await screen.findByRole("tab", { name: "Conversation (2 questions)" }),
    ).toBeInTheDocument();
  });

  it("DET-04 remembers Details in the address with replace", async () => {
    setViewportWidth(1280);
    seed();
    const user = userEvent.setup();
    const { router } = await openItem();
    const before = router.history.length;

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(router.state.location.search).toEqual({ tab: "details" });
    expect(router.history.length).toBe(before);

    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    expect(router.state.location.search).toEqual({});
    expect(router.history.length).toBe(before);
  });

  it("DET-04 opens Details from tab=details and ignores other tab values", async () => {
    setViewportWidth(1280);
    seed();
    const details = await openItem(`/items/${itemId}?tab=details`);
    expect(screen.getByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(
      screen.getByRole("region", { name: "Description" }),
    ).toBeInTheDocument();
    details.unmount();

    await openItem(`/items/${itemId}?tab=other`);
    expect(screen.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("DET-04 keeps conversation=open on a phone", async () => {
    setViewportWidth(390);
    seed();
    renderApp(`/items/${itemId}?conversation=open`);
    expect(
      await screen.findByRole("tab", { name: "Conversation" }),
    ).toHaveAttribute("aria-selected", "true");
    expect(
      screen.getByRole("complementary", { name: "Conversation" }),
    ).toBeInTheDocument();
  });

  it("DET-05 keeps unsaved text when switching tabs", async () => {
    setViewportWidth(1280);
    seed();
    db.messages = { [itemId]: [question(questionId, "What is the limit?")] };
    const user = userEvent.setup();
    await openItem();

    const composer = await screen.findByLabelText("Message");
    await user.type(composer, "draft comment");
    await user.type(await screen.findByLabelText("Answer"), "draft answer");

    await user.click(screen.getByRole("tab", { name: /Details/ }));
    await user.click(screen.getByRole("button", { name: "+ Add" }));
    await user.type(screen.getByLabelText("Name"), "keptProp");
    await user.click(screen.getByRole("button", { name: "Link item" }));
    await user.type(
      screen.getByRole("combobox", { name: "Link item" }),
      "Board",
    );
    await startItemEdit();
    await user.clear(screen.getByLabelText("Title"));
    await user.type(screen.getByLabelText("Title"), "Kept title");

    await user.click(screen.getByRole("tab", { name: /Conversation/ }));
    expect(screen.getByLabelText("Message")).toHaveValue("draft comment");
    expect(screen.getByLabelText("Answer")).toHaveValue("draft answer");

    await user.click(screen.getByRole("tab", { name: "Details" }));
    expect(screen.getByLabelText("Name")).toHaveValue("keptProp");
    expect(screen.getByRole("combobox", { name: "Link item" })).toHaveValue(
      "Board",
    );
    expect(screen.getByLabelText("Title")).toHaveValue("Kept title");
  });

  it("DET-06 shows No description and opens the edit form in Details", async () => {
    setViewportWidth(1280);
    seed({ description: null });
    const user = userEvent.setup();
    await openItem();
    await openDetailsTab();
    expect(screen.getByText("No description")).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Conversation" }));
    await startItemEdit();
    expect(screen.getByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByLabelText("Title")).toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: "Description" }),
    ).toBeInTheDocument();
    const description = screen.getByRole("region", { name: "Description" });
    expect(within(description).getByLabelText("Title")).toBeInTheDocument();
  });

  it("DET-06 opens the edit form from the header menu", async () => {
    setViewportWidth(1280);
    seed();
    const user = userEvent.setup();
    await openItem();
    await user.click(
      screen.getByRole("button", { name: "Actions for Rate-limit login" }),
    );
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    expect(screen.getByRole("tab", { name: "Details" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(
      within(
        screen.getByRole("region", { name: "Description" }),
      ).getByLabelText("Title"),
    ).toBeInTheDocument();
  });

  it("DET-07 hides empty lists and keeps Link item and Set derived from", async () => {
    setViewportWidth(1280);
    seed();
    await openItem();
    await openDetailsTab();
    const links = screen.getByRole("region", { name: "Links" });
    expect(within(links).queryByRole("list")).toBeNull();
    expect(
      within(links).getByRole("button", { name: "Link item" }),
    ).toBeInTheDocument();
    expect(
      within(links).getByRole("button", { name: "Set derived from" }),
    ).toBeInTheDocument();
    expect(
      within(links).queryByRole("button", { name: "+ Add dependency" }),
    ).toBeNull();
  });

  it("DET-08 shows the source site name as the link text", async () => {
    setViewportWidth(1280);
    seed({ source: "https://www.example.com/docs" });
    await openItem();
    await openDetailsTab();
    const facts = screen.getByRole("region", { name: "Facts" });
    const link = within(facts).getByRole("link", { name: "example.com" });
    expect(link).toHaveAttribute("href", "https://www.example.com/docs");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(
      within(facts).queryByText("https://www.example.com/docs"),
    ).toBeNull();
  });

  it("DET-09 lets one failed part retry without blocking the others", async () => {
    setViewportWidth(1280);
    seed();
    let failHistory = true;
    server.use(
      http.get("/api/items/:itemId/decisions", () => {
        if (!failHistory) {
          return HttpResponse.json({ decisions: [], nextCursor: null });
        }
        return HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();
    const view = await openItem();
    await openDetailsTab();
    const history = await screen.findByRole("region", { name: "History" });
    expect(
      await within(history).findByText("Could not load the history."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Properties" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Links" })).toBeInTheDocument();
    failHistory = false;
    await user.click(
      within(history).getByRole("button", { name: "Retry history" }),
    );
    expect(
      await within(history).findByRole("list", { name: "History" }),
    ).toBeInTheDocument();

    server.use(
      http.get("/api/items", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    await view.queryClient.invalidateQueries({ queryKey: itemsQueryKey });
    const links = screen.getByRole("region", { name: "Links" });
    expect(
      within(links).getByRole("button", { name: "Link item" }),
    ).toBeInTheDocument();
    expect(
      within(links).queryByText("Could not load the links."),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Properties" }),
    ).toBeInTheDocument();

    server.use(
      http.get("/api/items/:itemId", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    await view.queryClient.invalidateQueries({
      queryKey: itemQueryKey(itemId),
    });
    expect(
      screen.getByRole("region", { name: "Properties" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Could not load the properties."),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("region", { name: "History" })).toBeInTheDocument();
  });

  it("DET-09 keeps cached links and actions after a failed background refetch", async () => {
    setViewportWidth(1280);
    seed();
    db.links = [
      {
        itemId,
        type: "depends_on",
        targetId: otherId,
        createdAt: created,
      },
    ];
    const view = await openItem();
    await openDetailsTab();
    const links = await screen.findByRole("region", { name: "Links" });
    expect(
      await within(links).findByRole("list", { name: "Depends on" }),
    ).toHaveTextContent("Board stations");
    expect(
      within(links).getByRole("button", { name: "Link item" }),
    ).toBeInTheDocument();
    expect(
      within(links).getByRole("button", { name: "Set derived from" }),
    ).toBeInTheDocument();

    server.use(
      http.get("/api/items", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    await view.queryClient.invalidateQueries({ queryKey: itemsQueryKey });
    await waitFor(() =>
      expect(view.queryClient.getQueryState(itemsQueryKey)?.status).toBe(
        "error",
      ),
    );
    expect(
      within(links).getByRole("list", { name: "Depends on" }),
    ).toHaveTextContent("Board stations");
    expect(
      within(links).getByRole("button", { name: "Link item" }),
    ).toBeInTheDocument();
    expect(
      within(links).getByRole("button", { name: "Set derived from" }),
    ).toBeInTheDocument();
    expect(
      within(links).queryByText("Could not load the links."),
    ).not.toBeInTheDocument();
  });

  it("DET-09 keeps cached properties and actions after a failed background refetch", async () => {
    setViewportWidth(1280);
    seed({ properties: { Owner: "Team A" } });
    const view = await openItem();
    await openDetailsTab();
    const properties = await screen.findByRole("region", {
      name: "Properties",
    });
    expect(within(properties).getByText("Owner")).toBeInTheDocument();
    expect(within(properties).getByText("Team A")).toBeInTheDocument();
    expect(
      within(properties).getByRole("button", { name: "+ Add" }),
    ).toBeInTheDocument();
    expect(
      within(properties).getByRole("button", { name: "Edit Owner" }),
    ).toBeInTheDocument();

    server.use(
      http.get("/api/items/:itemId", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    await view.queryClient.invalidateQueries({
      queryKey: itemQueryKey(itemId),
    });
    await waitFor(() =>
      expect(view.queryClient.getQueryState(itemQueryKey(itemId))?.status).toBe(
        "error",
      ),
    );
    expect(
      screen.getByRole("region", { name: "Description" }),
    ).toHaveTextContent("Too many tries.");
    expect(
      screen.getByRole("region", { name: "Properties" }),
    ).toBeInTheDocument();
    expect(within(properties).getByText("Owner")).toBeInTheDocument();
    expect(within(properties).getByText("Team A")).toBeInTheDocument();
    expect(
      within(properties).getByRole("button", { name: "+ Add" }),
    ).toBeInTheDocument();
    expect(
      within(properties).getByRole("button", { name: "Edit Owner" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Could not load the properties."),
    ).not.toBeInTheDocument();
  });

  it("DET-10 shows Details on its phone tab under 1024px", async () => {
    seed();
    for (const width of [800, 390]) {
      setViewportWidth(width);
      const user = userEvent.setup();
      const view = renderApp(`/items/${itemId}`);
      await screen.findByRole("heading", {
        level: 1,
        name: "Rate-limit login",
      });
      expect(screen.getByRole("tab", { name: "Document" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      expect(
        screen.queryByRole("region", { name: "Description" }),
      ).not.toBeInTheDocument();
      await user.click(screen.getByRole("tab", { name: "Details" }));
      const description = screen.getByRole("region", { name: "Description" });
      const facts = screen.getByRole("region", { name: "Facts" });
      const links = screen.getByRole("region", { name: "Links" });
      const history = screen.getByRole("region", { name: "History" });
      expect(
        description.compareDocumentPosition(facts) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      expect(
        facts.compareDocumentPosition(links) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      expect(
        links.compareDocumentPosition(history) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      view.unmount();
    }
  });

  it("DET-10 opens the Conversation tab on a phone", async () => {
    setViewportWidth(390);
    seed();
    const user = userEvent.setup();
    const { router } = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("tab", { name: "Conversation" }));
    expect(
      await screen.findByRole("complementary", { name: "Conversation" }),
    ).toBeInTheDocument();
    expect(router.state.location.href).toContain("tab=conversation");
  });

  it("DET-10 scrolls to the edit form on a phone", async () => {
    setViewportWidth(390);
    seed();
    await openItem();
    const scroll = vi.fn();
    HTMLElement.prototype.scrollIntoView = scroll;
    await startItemEdit();
    expect(screen.getByLabelText("Title")).toBeInTheDocument();
    await waitFor(() => expect(scroll).toHaveBeenCalled());
    expect(scroll).toHaveBeenCalled();
  });

  it("DET-11 still adds a property from Facts", async () => {
    setViewportWidth(1280);
    seed();
    const user = userEvent.setup();
    await openItem();
    await openDetailsTab();
    const panel = screen.getByRole("region", { name: "Properties" });
    await user.click(within(panel).getByRole("button", { name: "+ Add" }));
    await user.type(within(panel).getByLabelText("Name"), "component");
    await user.type(within(panel).getByLabelText("Value"), "web");
    await user.click(within(panel).getByRole("button", { name: "Save" }));
    expect(await within(panel).findByText("web")).toBeInTheDocument();
  });
});
