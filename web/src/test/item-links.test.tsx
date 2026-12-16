import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { itemQueryKey } from "@/lib/api/artifacts";
import type { Item, ItemFlag } from "@/lib/api/types";
import { db, type MockLink } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const a = "11111111-1111-4111-8111-111111111111";
const b = "22222222-2222-4222-8222-222222222222";
const c = "33333333-3333-4333-8333-333333333333";
const d = "44444444-4444-4444-8444-444444444444";
const impl = "55555555-5555-4555-8555-555555555555";
const at = "2026-12-14T10:00:00.000Z";
const upstream = '"Board stations" has a new version (v3)';

// biome-ignore format: the fixture is one record per line
function seed() {
  setViewportWidth(1280);
  db.authenticated = true;
  db.stations = [{ id: impl, name: "Implementation", artifact: "Code", position: 1, createdAt: at }];
  db.items = [
    { id: a, number: 1, title: "Rate-limit login", description: null, source: null, createdAt: at, stationId: impl, status: "in_progress" },
    { id: b, number: 8, title: "Board stations", description: null, source: null, createdAt: at, stationId: impl, status: "done" },
    { id: c, number: 9, title: "Edit", description: null, source: null, createdAt: at, stationId: null, status: "in_progress" },
    { id: d, number: 23, title: "Audit log", description: null, source: null, createdAt: at, stationId: impl, status: "awaiting_review" },
  ];
}

const link = (itemId: string, type: MockLink["type"], targetId: string) =>
  ({ itemId, type, targetId, createdAt: at }) satisfies MockLink;

function flag(id: string, kind: string, time = at): ItemFlag {
  const message = kind === "upstream_changed" ? upstream : "Claim is stale";
  return {
    id,
    kind,
    message,
    sourceItemId: b,
    reason: "new_version",
    at: time,
  };
}

function setFlags(itemId: string, flags: ItemFlag[]) {
  db.items = db.items.map((row) =>
    row.id === itemId ? { ...row, flags } : row,
  );
}

const section = () => screen.findByRole("region", { name: "Links" });
const list = async (name: string) =>
  within(await section()).findByRole("list", { name });

async function openPicker(name: string) {
  const user = userEvent.setup();
  const links = await section();
  await user.click(within(links).getByRole("button", { name }));
  const box = within(links).getByRole("combobox", {
    name: name.replace("+ ", ""),
  });
  return { user, links, box };
}

const listeners = new Map<string, (event: Event) => void>();
class FakeEventSource {
  readyState = 1;
  addEventListener(type: string, listener: (event: Event) => void) {
    listeners.set(type, listener);
  }
  close() {}
}

describe("item links", () => {
  const installed = globalThis.EventSource;
  beforeEach(seed);
  afterEach(() => {
    globalThis.EventSource = installed;
    server.events.removeAllListeners();
  });

  it("shows the four lists with number, title, station and status", async () => {
    db.links = [link(a, "depends_on", b), link(d, "depends_on", a)];
    renderApp(`/items/${a}`);

    const depends = await list("Depends on");
    await within(depends).findByText("Board stations");
    expect(depends).toHaveTextContent("#8 Board stationsImplementation · Done");
    const dependedOn = await list("Depended on by");
    await within(dependedOn).findByText("Audit log");
    expect(dependedOn).toHaveTextContent("Implementation · Awaiting review");
    expect(within(dependedOn).queryByRole("button")).toBeNull();
    expect(await section()).toHaveTextContent("Not derived from another item.");
    expect(await section()).toHaveTextContent("No items derived from it.");
  });

  it("reads a linked item that is not in the Board list", async () => {
    db.links = [link(a, "derived_from", c)];
    server.use(http.get("/api/items", () => HttpResponse.json({ items: [] })));
    renderApp(`/items/${a}`);

    const parent = await list("Derived from");
    await within(parent).findByText("Edit");
    expect(parent).toHaveTextContent("Inbox · In progress");
  });

  it("adds a dependency from the picker", async () => {
    let posted: unknown = null;
    server.events.on("request:start", async ({ request }) => {
      if (request.method === "POST") posted = await request.clone().json();
    });
    renderApp(`/items/${a}`);

    const { user, links, box } = await openPicker("+ Add dependency");
    await user.type(box, "board");
    await user.click(within(links).getByRole("option", { name: /Board/ }));

    await within(await list("Depends on")).findByText("Board stations");
    expect(posted).toEqual({ type: "depends_on", targetId: b });
    expect(within(links).queryByRole("combobox")).toBeNull();
  });

  it("matches by number or title and leaves out the item and its links", async () => {
    db.links = [link(a, "depends_on", d)];
    renderApp(`/items/${a}`);

    const { user, links, box } = await openPicker("+ Add dependency");
    const offered = () =>
      within(links)
        .queryAllByRole("option")
        .map((row) => row.textContent);
    expect(offered()).toEqual(["#8 Board stations", "#9 Edit"]);
    for (const query of ["8", "#8", "stat"]) {
      await user.clear(box);
      await user.type(box, query);
      expect(offered()).toEqual(["#8 Board stations"]);
    }
    await user.type(box, "zzz");
    expect(within(links).getByText("No matching items.")).toBeVisible();
  });

  it("keeps the picker open with the loop message on a cycle", async () => {
    db.links = [link(b, "depends_on", a)];
    renderApp(`/items/${a}`);

    const { user, links, box } = await openPicker("+ Add dependency");
    await user.type(box, "8{Enter}");

    expect(await within(links).findByRole("alert")).toHaveTextContent(
      "This would create a dependency loop.",
    );
    expect(box).toBeVisible();
    expect(within(links).getByText("No dependencies.")).toBeVisible();
  });

  it("shows the board's message for an existing link", async () => {
    server.use(
      http.post("/api/items/:itemId/links", () =>
        HttpResponse.json(
          { error: { code: "link_exists", message: "Already linked." } },
          { status: 409 },
        ),
      ),
    );
    renderApp(`/items/${a}`);

    const { user, links, box } = await openPicker("+ Add dependency");
    await user.type(box, "Edit{Enter}");
    expect(await within(links).findByRole("alert")).toHaveTextContent(
      "Already linked.",
    );
    expect(box).toBeVisible();
  });

  it("sets derived from and then hides the action", async () => {
    renderApp(`/items/${a}`);

    const { user, links, box } = await openPicker("Set derived from");
    await user.type(box, "board{Enter}");

    await within(await list("Derived from")).findByText("Board stations");
    expect(db.links).toEqual([
      expect.objectContaining({ type: "derived_from" }),
    ]);
    expect(within(links).queryByRole("button", { name: /derived/ })).toBeNull();
  });

  it("removes a dependency with its [x]", async () => {
    const user = userEvent.setup();
    db.links = [link(a, "depends_on", b)];
    const deleted: string[] = [];
    server.events.on("request:start", ({ request }) => {
      if (request.method === "DELETE")
        deleted.push(new URL(request.url).pathname);
    });
    renderApp(`/items/${a}`);

    await user.click(
      await within(await list("Depends on")).findByRole("button", {
        name: "Remove link to Board stations",
      }),
    );
    await within(await section()).findByText("No dependencies.");
    expect(deleted).toEqual([`/api/items/${a}/links/depends_on/${b}`]);
  });

  it("keeps the lists when an action stores an item without links", async () => {
    db.links = [link(a, "depends_on", b)];
    const { queryClient } = renderApp(`/items/${a}`);

    await within(await list("Depends on")).findByText("Board stations");
    act(() => {
      queryClient.setQueryData<Item>(itemQueryKey(a), (item) =>
        item ? { ...item, links: null } : item,
      );
    });
    expect(await list("Depends on")).toHaveTextContent("Board stations");
    await waitFor(() =>
      expect(
        queryClient.getQueryData<Item>(itemQueryKey(a))?.links?.dependsOn,
      ).toEqual([b]),
    );
  });

  it("updates the lists on a live change event", async () => {
    globalThis.EventSource = FakeEventSource as unknown as typeof EventSource;
    renderApp(`/items/${a}`);

    await within(await section()).findByText("No dependencies.");
    db.links = [link(a, "depends_on", b)];
    act(() => {
      listeners.get("item.changed")?.(
        new MessageEvent("item.changed", {
          data: JSON.stringify({ itemId: a }),
        }),
      );
    });
    await within(await list("Depends on")).findByText("Board stations");
  });
});

describe("item flags", () => {
  beforeEach(seed);

  it("shows one notice per flag, oldest first", async () => {
    setFlags(a, [
      flag("f2", "stale_claim", "2026-12-14T12:00:00.000Z"),
      flag("f1", "upstream_changed", "2026-12-14T11:00:00.000Z"),
    ]);
    renderApp(`/items/${a}`);

    const flags = await screen.findByRole("region", { name: "Flags" });
    const [first, second] = within(flags).getAllByRole("status");
    expect(first).toHaveTextContent(`Upstream changed: ${upstream}`);
    expect(within(first as HTMLElement).getByRole("link")).toHaveAttribute(
      "href",
      `/items/${b}`,
    );
    expect(second).toHaveTextContent("Flagged: Claim is stale");
  });

  it("clears a flag, and treats an already cleared flag as cleared", async () => {
    const user = userEvent.setup();
    setFlags(a, [flag("f1", "upstream_changed"), flag("f2", "stale_claim")]);
    renderApp(`/items/${a}`);

    const flags = await screen.findByRole("region", { name: "Flags" });
    await user.click(within(flags).getByRole("button", { name: /Upstream/ }));
    await waitFor(() =>
      expect(within(flags).getAllByRole("status")).toHaveLength(1),
    );
    expect(db.items[0]?.flags).toEqual([flag("f2", "stale_claim")]);

    setFlags(a, []);
    await user.click(within(flags).getByRole("button", { name: /Clear/ }));
    await waitFor(() =>
      expect(screen.queryByRole("region", { name: "Flags" })).toBeNull(),
    );
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows a badge on flagged Board cards only", async () => {
    setFlags(b, [flag("f1", "stale_claim"), flag("f2", "upstream_changed")]);
    setFlags(c, [flag("f3", "stale_claim")]);
    renderApp("/board");

    const card = await screen.findByRole("link", { name: /Board stations/ });
    expect(
      within(card).getByText("Upstream changed").closest("[title]"),
    ).toHaveAttribute("title", `Claim is stale\n${upstream}`);
    const flagged = screen.getByRole("link", { name: /Edit/ });
    expect(within(flagged).getByText("Flagged")).toBeVisible();
    const plain = screen.getByRole("link", { name: /Rate-limit login/ });
    expect(within(plain).queryByText(/Flagged|Upstream/)).toBeNull();
  });

  it("shows the badge on a filtered Board too", async () => {
    setFlags(c, [flag("f3", "stale_claim")]);
    renderApp("/board?q=edit");

    const card = await screen.findByRole("link", { name: /Edit/ });
    expect(within(card).getByText("Flagged")).toBeVisible();
  });
});
