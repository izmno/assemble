import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { openDetailsTab } from "./details";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const created = "2026-12-01T00:00:00.000Z";

const stops: Array<() => void> = [];

afterEach(() => {
  for (const stop of stops) stop();
  stops.length = 0;
});

function seed(extra: Partial<MockItem> = {}) {
  setViewportWidth(1280);
  db.authenticated = true;
  db.items = [
    {
      id: itemId,
      number: 22,
      title: "Rate-limit login",
      description: null,
      source: null,
      createdAt: created,
      stationId: null,
      status: "in_progress",
      statusChangedAt: created,
      revision: 1,
      properties: {},
      ...extra,
    },
  ];
}

function watchRequests() {
  const paths: string[] = [];
  const puts: unknown[] = [];
  const controller = new AbortController();
  stops.push(() => controller.abort());
  server.events.on(
    "request:start",
    ({ request }: { request: Request }) => {
      const path = new URL(request.url).pathname;
      if (!path.startsWith("/api/items/")) return;
      paths.push(`${request.method} ${path}`);
      if (request.method !== "PUT" || !path.endsWith("/properties")) return;
      void request
        .clone()
        .json()
        .then((body) => {
          puts.push(body);
        });
    },
    { signal: controller.signal },
  );
  return { paths, puts };
}

describe("item number and properties", () => {
  it("shows #22 on the board card and in the item header", async () => {
    seed();
    const user = userEvent.setup();
    renderApp("/board");

    const card = await screen.findByRole("link", { name: /Rate-limit login/ });
    expect(card.textContent?.trim().startsWith("#22")).toBe(true);
    const number = card.querySelector("span span");
    expect(number?.textContent).toBe("#22");
    await user.click(card);

    const heading = await screen.findByRole("heading", { level: 1 });
    expect(heading.textContent?.trim().startsWith("#22")).toBe(true);
    expect(heading.querySelector("span")?.textContent).toBe("#22");
    expect(heading).toHaveTextContent("Rate-limit login");
  });

  it("opens /items/22 and uses the item id for later requests", async () => {
    seed();
    const seen = watchRequests();
    renderApp("/items/22");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /Rate-limit login/,
      }),
    ).toBeInTheDocument();
    await waitFor(() => {
      const later = seen.paths.filter((path) => path !== "GET /api/items/22");
      expect(later.length).toBeGreaterThan(0);
      expect(later.every((path) => path.includes(`/api/items/${itemId}`))).toBe(
        true,
      );
    });
    expect(seen.paths.some((path) => path === "GET /api/items/22")).toBe(true);
  });

  it("shows the existing not-found state for an unknown number", async () => {
    seed();
    renderApp("/items/99");
    expect(
      await screen.findByRole("heading", { name: "Item not found" }),
    ).toBeInTheDocument();
  });

  it("shows the load error for a leading zero", async () => {
    seed();
    renderApp("/items/0");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the item.",
    );
    expect(
      screen.queryByRole("heading", { name: "Item not found" }),
    ).not.toBeInTheDocument();
  });

  it("refetches by item id after the items cache is invalidated", async () => {
    seed();
    const seen = watchRequests();
    const view = renderApp("/items/22");
    await screen.findByRole("heading", { name: /Rate-limit login/ });
    await waitFor(() => {
      expect(
        seen.paths.filter((path) => path === "GET /api/items/22"),
      ).toHaveLength(1);
    });
    const before = seen.paths.length;
    await view.queryClient.invalidateQueries({
      queryKey: ["items"],
      exact: false,
    });
    const later = seen.paths.slice(before);
    expect(later.length).toBeGreaterThan(0);
    expect(later).not.toContain("GET /api/items/22");
    expect(later.some((path) => path === `GET /api/items/${itemId}`)).toBe(
      true,
    );
    expect(later.every((path) => path.includes(`/api/items/${itemId}`))).toBe(
      true,
    );
  });

  it("lists every property, with links and yes or no", async () => {
    seed({
      properties: {
        pr: { url: "https://example.com/pull/1" },
        breaking: false,
        baseline: true,
        component: "web",
      },
    });
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();

    const panel = await screen.findByRole("region", { name: "Properties" });
    const rows = within(panel).getAllByRole("listitem");
    const cells = rows.map((row) =>
      [...row.querySelectorAll(":scope > span")].map(
        (cell) => cell.textContent,
      ),
    );
    expect(cells).toEqual([
      ["baseline", "Yes"],
      ["breaking", "No"],
      ["component", "web"],
      ["pr", "https://example.com/pull/1"],
    ]);
    const link = within(panel).getByRole("link", {
      name: "https://example.com/pull/1",
    });
    expect(link).toHaveAttribute("href", "https://example.com/pull/1");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("adds, changes, and removes a property through the properties route", async () => {
    seed();
    const seen = watchRequests();
    const user = userEvent.setup();
    renderApp("/items/22");
    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();

    const panel = await screen.findByRole("region", { name: "Properties" });
    expect(
      within(panel).getByRole("button", { name: "+ Add" }),
    ).toBeInTheDocument();
    expect(within(panel).getByText("No properties.")).toBeInTheDocument();

    await user.click(within(panel).getByRole("button", { name: "+ Add" }));
    await user.type(within(panel).getByLabelText("Name"), "expectedSloc");
    await user.selectOptions(within(panel).getByLabelText("Kind"), "number");
    await user.type(within(panel).getByLabelText("Value"), "90");
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(seen.puts).toHaveLength(1));
    expect(seen.puts[0]).toEqual({ properties: { expectedSloc: 90 } });
    expect(seen.paths).toContain(`PUT /api/items/${itemId}/properties`);
    expect(await within(panel).findByText("90")).toBeInTheDocument();
    expect(within(panel).getByText("expectedSloc")).toBeInTheDocument();

    await user.click(
      within(panel).getByRole("button", { name: "Edit expectedSloc" }),
    );
    const value = within(panel).getByLabelText("Value");
    await user.clear(value);
    await user.type(value, "120");
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(seen.puts).toHaveLength(2));
    expect(seen.puts[1]).toEqual({ properties: { expectedSloc: 120 } });
    expect(await within(panel).findByText("120")).toBeInTheDocument();

    await user.click(
      within(panel).getByRole("button", { name: "Remove expectedSloc" }),
    );
    await waitFor(() => expect(seen.puts).toHaveLength(3));
    expect(seen.puts[2]).toEqual({ properties: { expectedSloc: null } });
    await waitFor(() => {
      expect(within(panel).queryByText("expectedSloc")).not.toBeInTheDocument();
    });
    expect(within(panel).getByText("No properties.")).toBeInTheDocument();
  });

  it("shows a server validation error next to the field and keeps the input", async () => {
    seed();
    const user = userEvent.setup();
    renderApp(`/items/${itemId}`);
    await screen.findByRole("heading", { level: 1 });
    await openDetailsTab();

    const panel = await screen.findByRole("region", { name: "Properties" });
    await user.click(within(panel).getByRole("button", { name: "+ Add" }));
    await user.type(within(panel).getByLabelText("Name"), "Bad-Key");
    await user.type(within(panel).getByLabelText("Value"), "kept");
    await user.click(within(panel).getByRole("button", { name: "Save" }));

    const alert = await within(panel).findByRole("alert");
    const name = within(panel).getByLabelText("Name");
    expect(alert).toHaveTextContent("property Bad-Key: invalid key");
    expect(name).toHaveValue("Bad-Key");
    expect(within(panel).getByLabelText("Value")).toHaveValue("kept");
    expect(name).toHaveAttribute("aria-invalid", "true");
    expect(name).toHaveAttribute("aria-describedby", alert.id);
    expect(name.parentElement?.contains(alert)).toBe(true);
  });
});
