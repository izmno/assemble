import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Station } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const createdAt = "2026-12-01T00:00:00.000Z";
const specId = "33333333-3333-4333-8333-333333333333";

function station(): Station {
  return {
    id: specId,
    name: "Spec",
    artifact: "Spec",
    position: 1,
    createdAt,
  };
}

function waitingItem(index: number): MockItem {
  return {
    id: `wait-${index}`,
    title: `Waiting ${index}`,
    description: null,
    source: null,
    createdAt,
    stationId: specId,
    status: "awaiting_review",
    statusChangedAt: createdAt,
    number: index,
  };
}

function seedWaiting(count: number) {
  db.authenticated = true;
  db.stations = [station()];
  db.items = Array.from({ length: count }, (_, index) =>
    waitingItem(index + 1),
  );
}

function topBar() {
  const bar = document.querySelector("[data-slot='phone-top-bar']");
  if (!(bar instanceof HTMLElement)) throw new Error("missing phone top bar");
  return bar;
}

function menu() {
  const panel = document.querySelector("[data-slot='phone-menu']");
  if (!(panel instanceof HTMLElement)) throw new Error("missing phone menu");
  return panel;
}

function overlay() {
  const node = document.querySelector("[data-slot='phone-menu-overlay']");
  if (!(node instanceof HTMLElement)) throw new Error("missing menu overlay");
  return node;
}

async function openMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "Menu" }));
  return screen.findByRole("dialog", { name: "Menu" });
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("phone navigation", () => {
  it("WEB-NAV-01 shows one 56 px top bar with the logo, Review count, and menu button", async () => {
    seedWaiting(81);
    setViewportWidth(390);
    renderApp("/line");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: "Review (81)" }),
    ).toBeInTheDocument();

    const bar = topBar();
    expect(bar).toHaveClass("h-14");
    expect(
      within(bar).getByRole("link", { name: "Assemble home" }),
    ).toBeVisible();
    expect(
      within(bar).getByRole("link", { name: "Review (81)" }),
    ).toBeVisible();
    expect(within(bar).getByRole("button", { name: "Menu" })).toBeVisible();
    expect(
      screen.queryByRole("link", { name: "Line" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Board" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Items" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Projects" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Settings" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Assemble v0.1.5")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /account menu/ }),
    ).not.toBeInTheDocument();
  });

  it("WEB-NAV-01 fits Review (100) with the logo and menu button at 320 px", async () => {
    seedWaiting(100);
    setViewportWidth(320);
    renderApp("/line");

    const bar = await screen.findByRole("link", { name: "Review (100)" });
    expect(topBar()).toContainElement(bar);
    expect(
      within(topBar()).getByRole("link", { name: "Assemble home" }),
    ).toBeInTheDocument();
    expect(
      within(topBar()).getByRole("button", { name: "Menu" }),
    ).toBeInTheDocument();
    expect(topBar()).toHaveClass("h-14");
  });

  it("WEB-NAV-02 lets the top bar scroll away with the page", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    const bar = topBar();
    expect(bar).not.toHaveClass("sticky", "fixed");
    expect(bar.className).not.toMatch(/\bsticky\b|\bfixed\b/);
    expect(bar.closest("[data-slot='phone-menu']")).toBeNull();
    window.scrollTo(0, 400);
    expect(window.scrollY).toBe(400);
    expect(bar).toBeInTheDocument();
  });

  it("WEB-NAV-03 opens Review from the top bar and hides the Review button there", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    await user.click(await screen.findByRole("link", { name: "Review" }));
    expect(
      await screen.findByRole("heading", { name: "Review" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/review");
    expect(
      within(topBar()).queryByRole("link", { name: /^Review/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Menu" })).toBeInTheDocument();
  });

  it("WEB-NAV-04 shows the waiting count on the Review button and in the menu", async () => {
    seedWaiting(81);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Review (81)" }),
    ).toBeInTheDocument();
    const panel = await openMenu(user);
    const reviewRow = within(panel).getByRole("link", {
      name: "Review 81 waiting",
    });
    expect(reviewRow).toBeVisible();
    expect(reviewRow).toHaveTextContent("Review");
    expect(reviewRow).toHaveTextContent("81 waiting");
    const reviewLabel = within(reviewRow).getByText("Review");
    const waitingLabel = within(reviewRow).getByText("81 waiting");
    expect(
      reviewLabel.compareDocumentPosition(waitingLabel) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(reviewRow).toHaveClass("justify-between");
  });

  it("WEB-NAV-04 omits the number when nothing waits or the count is not known", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Review" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Review \(/ }),
    ).not.toBeInTheDocument();
    let panel = await openMenu(user);
    expect(within(panel).getByRole("link", { name: "Review" })).toBeVisible();
    expect(within(panel).queryByText(/waiting/)).not.toBeInTheDocument();

    cleanup();
    seedWaiting(3);
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/items", async ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("status") === "awaiting_review") {
          await gate;
        }
      }),
    );
    renderApp("/line");
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Review" })).toBeInTheDocument();
    panel = await openMenu(user);
    expect(within(panel).getByRole("link", { name: "Review" })).toBeVisible();
    release();
    await waitFor(() => {
      expect(topBar()).toHaveTextContent("Review (3)");
    });
    expect(
      within(menu()).getByRole("link", { name: "Review 3 waiting" }),
    ).toBeVisible();

    cleanup();
    seedWaiting(3);
    server.use(
      http.get("/api/items", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    renderApp("/line");
    expect(
      await screen.findByRole("link", { name: "Review" }),
    ).toBeInTheDocument();
    panel = await openMenu(userEvent.setup());
    expect(within(panel).getByRole("link", { name: "Review" })).toBeVisible();
  });

  it("WEB-NAV-05 opens the menu over a darkened page and shows a cross", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/line");

    const panel = await openMenu(user);
    expect(panel).toBeVisible();
    expect(overlay()).toHaveClass("bg-black/40");
    const close = within(panel).getByRole("button", { name: "Close" });
    expect(close).toBeVisible();
    const top = close.parentElement;
    expect(top).not.toBeNull();
    if (top) {
      expect(
        within(top).getByRole("link", { name: "Assemble home" }),
      ).toBeVisible();
      expect(
        close.compareDocumentPosition(
          within(top).getByRole("link", { name: "Assemble home" }),
        ) & Node.DOCUMENT_POSITION_PRECEDING,
      ).toBeTruthy();
    }
  });

  it("WEB-NAV-06 lists every page on a 48 px row and marks the current page", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/board");

    const panel = await openMenu(user);
    const nav = within(panel).getByRole("navigation", { name: "Primary" });
    const rows = within(nav).getAllByRole("link");
    expect(rows.map((row) => row.textContent)).toEqual([
      "Review",
      "Line",
      "Board",
      "Items",
      "Projects",
      "Settings",
    ]);
    for (const row of rows) {
      expect(row).toHaveClass("h-12");
    }
    expect(within(nav).getByRole("link", { name: "Board" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(within(nav).getByRole("link", { name: "Line" })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("WEB-NAV-06 shows Review on the left and the waiting count on the right", async () => {
    seedWaiting(81);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/board");

    const panel = await openMenu(user);
    const nav = within(panel).getByRole("navigation", { name: "Primary" });
    const rows = within(nav).getAllByRole("link");
    expect(rows.map((row) => row.querySelector("span")?.textContent)).toEqual([
      "Review",
      "Line",
      "Board",
      "Items",
      "Projects",
      "Settings",
    ]);
    const reviewRow = rows[0];
    expect(reviewRow).toBeDefined();
    if (!reviewRow) throw new Error("missing Review row");
    expect(within(reviewRow).getByText("Review")).toBeVisible();
    expect(within(reviewRow).getByText("81 waiting")).toBeVisible();
    expect(reviewRow).toHaveClass("h-12", "justify-between");
  });

  it("WEB-NAV-07 shows the account, Log out, and the version without Assemble", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    const assign = vi.fn();
    vi.stubGlobal("location", { ...window.location, assign });
    renderApp("/line");

    const panel = await openMenu(user);
    expect(within(panel).getByText("Ada Lovelace")).toBeVisible();
    expect(within(panel).getByText("ada@assemble.dev")).toBeVisible();
    expect(
      within(panel).getByRole("button", { name: "Log out" }),
    ).toBeVisible();
    expect(within(panel).getByText("v0.1.5")).toBeVisible();
    expect(
      within(panel).queryByText(/Assemble v0\.1\.5/),
    ).not.toBeInTheDocument();
    expect(panel.querySelector("[data-slot='avatar']")).not.toBeNull();

    await user.click(within(panel).getByRole("button", { name: "Log out" }));
    await waitFor(() => expect(db.authenticated).toBe(false));
    expect(assign).toHaveBeenCalledWith("/");
    cleanup();
    renderApp("/");
    expect(
      await screen.findByRole("heading", { name: "Sign in" }),
    ).toBeInTheDocument();
  });

  it("WEB-NAV-08 leaves out the version row when there is no release version", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    server.use(http.get("/api/version", () => HttpResponse.error()));
    const user = userEvent.setup();
    renderApp("/line");

    const panel = await openMenu(user);
    expect(panel.querySelector("[data-slot='phone-menu-version']")).toBeNull();
    expect(within(panel).queryByText("v0.1.5")).not.toBeInTheDocument();
  });

  it("WEB-NAV-09 closes the menu from a page choice, a tap beside it, the cross, and Escape", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    let panel = await openMenu(user);
    await user.click(within(panel).getByRole("link", { name: "Settings" }));
    expect(
      await screen.findByRole("heading", { name: "Settings" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/settings");
    expect(
      screen.queryByRole("dialog", { name: "Menu" }),
    ).not.toBeInTheDocument();

    panel = await openMenu(user);
    await user.click(overlay());
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(router.state.location.pathname).toBe("/settings");

    panel = await openMenu(user);
    await user.click(within(panel).getByRole("button", { name: "Close" }));
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(router.state.location.pathname).toBe("/settings");

    await openMenu(user);
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(router.state.location.pathname).toBe("/settings");
  });

  it("WEB-NAV-10 closes the menu and shows wide navigation at 768 px", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/board");

    await openMenu(user);
    setViewportWidth(768);
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Menu" }),
    ).not.toBeInTheDocument();
    expect(await screen.findByText("Assemble v0.1.5")).toBeInTheDocument();
  });

  it("WEB-NAV-11 keeps focus in the open menu and returns it to the menu button", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/line");

    const panel = await openMenu(user);
    const logout = within(panel).getByRole("button", { name: "Log out" });
    logout.focus();
    expect(logout).toHaveFocus();
    await user.tab();
    expect(panel.contains(document.activeElement)).toBe(true);
    await user.tab({ shift: true });
    expect(panel.contains(document.activeElement)).toBe(true);

    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    const menuButton = screen.getByRole("button", { name: "Menu" });
    expect(document.activeElement).toBe(menuButton);

    await user.click(menuButton);
    await user.click(
      within(await screen.findByRole("dialog", { name: "Menu" })).getByRole(
        "button",
        { name: "Close" },
      ),
    );
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Menu" }),
    );

    await user.click(screen.getByRole("button", { name: "Menu" }));
    await user.click(
      within(await screen.findByRole("dialog", { name: "Menu" })).getByRole(
        "link",
        { name: "Board" },
      ),
    );
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Menu" }),
      ).not.toBeInTheDocument(),
    );
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Menu" }),
    );
  });

  it("points the menu button at the dialog with aria-controls", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/line");

    const menuButton = await screen.findByRole("button", { name: "Menu" });
    const controls = menuButton.getAttribute("aria-controls");
    expect(controls).toBeTruthy();
    const panel = await openMenu(user);
    expect(panel).toHaveAttribute("id", controls);
  });

  it("WEB-NAV-12 keeps the pages in the menu between 480 and 767 px", async () => {
    seedWaiting(0);
    setViewportWidth(600);
    const user = userEvent.setup();
    const { router } = renderApp("/line");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Board" }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Menu" }));
    await user.click(
      within(await screen.findByRole("dialog", { name: "Menu" })).getByRole(
        "link",
        { name: "Board" },
      ),
    );
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
  });

  it("WEB-NAV-13 scrolls the menu so Log out and the version come into view", async () => {
    seedWaiting(0);
    setViewportWidth(390);
    Object.defineProperty(window, "innerHeight", {
      configurable: true,
      value: 320,
    });
    const user = userEvent.setup();
    renderApp("/line");

    const panel = await openMenu(user);
    expect(panel).toHaveClass("overflow-y-auto");
    panel.scrollTop = panel.scrollHeight;
    expect(
      within(panel).getByRole("button", { name: "Log out" }),
    ).toBeVisible();
    expect(within(panel).getByText("v0.1.5")).toBeVisible();
  });

  it("WEB-NAV-14 keeps the wide sidebar, account menu, and version", async () => {
    seedWaiting(0);
    setViewportWidth(1280);
    renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    const nav = screen.getByRole("navigation", { name: "Primary" });
    expect(
      within(nav)
        .getAllByRole("link")
        .map((link) => link.textContent?.replace(/\s+/g, " ").trim()),
    ).toEqual(["Review", "Line", "Board", "Items", "Projects", "Settings"]);
    expect(await screen.findByText("Assemble v0.1.5")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Menu" }),
    ).not.toBeInTheDocument();
    expect(document.querySelector("[data-slot='phone-top-bar']")).toBeNull();
  });

  it("WEB-NAV-15 keeps the review bar and hides the menu button in review mode", async () => {
    seedWaiting(1);
    db.artifacts = {
      "wait-1": [
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    setViewportWidth(390);
    const user = userEvent.setup();
    renderApp("/review");

    await user.click(
      await screen.findByRole("button", { name: /Review all \d+/ }),
    );
    expect(
      await screen.findByRole("navigation", { name: "Review" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Exit review" })).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Menu" }),
    ).not.toBeInTheDocument();
    expect(document.querySelector("[data-slot='phone-top-bar']")).toBeNull();
  });

  it("WEB-NAV-16 keeps the item bottom bar and decision buttons on a phone", async () => {
    seedWaiting(1);
    db.artifacts = {
      "wait-1": [
        {
          version: 1,
          stationId: specId,
          type: "text",
          status: "current",
          content: "Draft",
          note: null,
          createdBy: "Ada Lovelace",
          createdAt,
        },
      ],
    };
    setViewportWidth(390);
    renderApp("/items/wait-1");

    expect(
      await screen.findByRole("heading", { level: 1, name: /Waiting 1/ }),
    ).toBeInTheDocument();
    const bar = document.querySelector("[data-slot='phone-bottom-bar']");
    if (!(bar instanceof HTMLElement)) throw new Error("missing bottom bar");
    expect(bar).toHaveClass("fixed", "bottom-0");
    expect(
      within(bar).getByRole("button", { name: /^Approve/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Menu" })).toBeInTheDocument();
  });
});
