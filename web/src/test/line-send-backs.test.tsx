import {
  cleanup,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it, vi } from "vitest";
import type { Station } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { db, type MockSendBack } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";
const day = 24 * 60 * 60 * 1000;

const zeroCounts = {
  in_progress: 0,
  changes_requested: 0,
  inspecting: 0,
  awaiting_review: 0,
  done: 0,
};

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
}

function lineStations() {
  db.authenticated = true;
  db.stations = [station("spec", "Spec", 1), station("input", "Input", 2)];
}

function summaryBody(
  sendBacks: { fromStationId: string; toStationId: string; count: number }[],
  stationIds = ["spec", "input"],
) {
  return {
    stations: stationIds.map((stationId) => ({
      stationId,
      counts: zeroCounts,
    })),
    sendBacks,
  };
}

function entry(
  title: string,
  status: MockSendBack["status"],
  at: string,
  itemId = "item-1",
) {
  return { itemId, title, status, at };
}

function arcButton(count: number, from: string, to: string, days = 7) {
  const items = count === 1 ? "item" : "items";
  const dayWord = days === 1 ? "day" : "days";
  return screen.findByRole("button", {
    name: `${count} ${items} sent back from ${from} to ${to} in the last ${days} ${dayWord}`,
  });
}

describe("send-back arcs", () => {
  it.each([
    { count: 1, tier: "thin", stroke: "1.5", items: "item" },
    { count: 2, tier: "medium", stroke: "2.5", items: "items" },
    { count: 3, tier: "medium", stroke: "2.5", items: "items" },
    { count: 4, tier: "medium", stroke: "2.5", items: "items" },
    { count: 5, tier: "thick", stroke: "4", items: "items" },
  ])(
    "draws $count sent back as $tier",
    async ({ count, tier, stroke, items }) => {
      lineStations();
      server.use(
        http.get("/api/line/summary", () =>
          HttpResponse.json(
            summaryBody([
              { fromStationId: "spec", toStationId: "input", count },
            ]),
          ),
        ),
      );
      renderApp("/line");

      const button = await arcButton(count, "Spec", "Input");
      expect(button).toHaveTextContent(`${count} sent back, 7 days`);
      expect(button).toHaveAttribute("type", "button");
      expect(button).toHaveAttribute("aria-haspopup", "dialog");
      expect(button).toHaveAttribute("aria-expanded", "false");
      expect(button.className).toContain("focus-visible:ring-3");
      expect(button).toHaveAccessibleName(
        `${count} ${items} sent back from Spec to Input in the last 7 days`,
      );
      const region = screen.getByRole("region", { name: "Assembly line" });
      const path = region.querySelector("[data-thickness]");
      expect(path).toHaveAttribute("data-thickness", tier);
      expect(path).toHaveAttribute("stroke-width", stroke);
      expect(region.querySelector("svg")).toHaveAttribute(
        "aria-hidden",
        "true",
      );
      expect(button.closest("svg")).toBeNull();
    },
  );

  it("skips unknown stations, self-loops, and counts below 1", async () => {
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "missing", toStationId: "spec", count: 4 },
            { fromStationId: "spec", toStationId: "spec", count: 3 },
            { fromStationId: "spec", toStationId: "input", count: 0 },
            { fromStationId: "input", toStationId: "gone", count: 8 },
            { fromStationId: "input", toStationId: "spec", count: 2 },
          ]),
        ),
      ),
    );
    renderApp("/line");

    expect(await arcButton(2, "Input", "Spec")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /from Spec to Input/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /from Spec to Spec/ }),
    ).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /sent back/ })).toHaveLength(
      1,
    );
  });

  it("gives the arc layer no height when nothing is drawn", async () => {
    lineStations();
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Spec: 0" }),
    ).toBeInTheDocument();
    const layer = document.querySelector("[data-send-backs]");
    expect(layer).toBeInstanceOf(HTMLElement);
    expect((layer as HTMLElement).style.height).toBe("0px");
    expect(
      screen.queryByRole("button", { name: /sent back/ }),
    ).not.toBeInTheDocument();
  });

  it("measures arcs from the station cards and stacks overlaps", async () => {
    db.authenticated = true;
    db.stations = [
      station("spec", "Spec", 1),
      station("input", "Input", 2),
      station("review", "Review", 3),
    ];
    const rects = new Map<string, DOMRect>([
      ["station-spec", new DOMRect(0, 0, 200, 100)],
      ["station-input", new DOMRect(320, 10, 200, 80)],
      ["station-review", new DOMRect(640, 0, 200, 100)],
    ]);
    const spy = vi
      .spyOn(HTMLElement.prototype, "getBoundingClientRect")
      .mockImplementation(function mockRect(this: HTMLElement) {
        return rects.get(this.id) ?? new DOMRect(0, 0, 0, 0);
      });
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody(
            [
              { fromStationId: "spec", toStationId: "input", count: 1 },
              { fromStationId: "review", toStationId: "input", count: 1 },
            ],
            ["spec", "input", "review"],
          ),
        ),
      ),
    );
    try {
      renderApp("/line");
      await waitFor(() => {
        expect(paths().map((path) => path.getAttribute("d"))).toEqual([
          "M 100 100 L 100 128 L 420 128 L 420 96 M 414 96 L 420 90 L 426 96",
          "M 740 100 L 740 168 L 420 168 L 420 96 M 414 96 L 420 90 L 426 96",
        ]);
      });

      rects.set("station-input", new DOMRect(320, 10, 200, 140));
      window.dispatchEvent(new Event("resize"));
      await waitFor(() => {
        expect(paths()[0]?.getAttribute("d")).toBe(
          "M 100 100 L 100 178 L 420 178 L 420 156 M 414 156 L 420 150 L 426 156",
        );
      });
    } finally {
      spy.mockRestore();
    }
  });

  it("opens from the keyboard and from the arc stroke", async () => {
    const user = userEvent.setup();
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", () =>
        HttpResponse.json({ sendBacks: [] }),
      ),
    );
    renderApp("/line");

    const button = await arcButton(1, "Spec", "Input");
    screen.getByRole("button", { name: "Add station at position 3" }).focus();
    await user.tab();
    expect(button).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(
      await screen.findByRole("dialog", {
        name: "Sent back from Spec to Input",
      }),
    ).toBeInTheDocument();
    expect(button).toHaveAttribute("aria-expanded", "true");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(button).toHaveFocus();

    await user.keyboard(" ");
    expect(
      await screen.findByRole("dialog", {
        name: "Sent back from Spec to Input",
      }),
    ).toBeInTheDocument();
    await user.keyboard("{Escape}");

    const hit = document.querySelector('path[stroke="transparent"]');
    expect(hit).not.toBeNull();
    await user.click(hit as Element);
    expect(
      await screen.findByRole("dialog", {
        name: "Sent back from Spec to Input",
      }),
    ).toBeInTheDocument();
  });

  it("hides arcs while the summary loads and after it fails", async () => {
    lineStations();
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        );
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Spec" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Window")).toBeInTheDocument();
    expect(document.querySelector("[data-send-backs]")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /sent back/ }),
    ).not.toBeInTheDocument();
    release();
    expect(await arcButton(1, "Spec", "Input")).toBeInTheDocument();

    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          { error: { code: "internal", message: "down" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    await user.selectOptions(screen.getByLabelText("Window"), "8");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(
      screen.queryByRole("button", { name: /sent back/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByLabelText("Window")).toBeInTheDocument();
  });
});

describe("send-back window", () => {
  it("is a 1 to 30 day picker under the line, hidden when the line is empty", async () => {
    const user = userEvent.setup();
    db.authenticated = true;
    renderApp("/line");

    expect(
      await screen.findByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Window")).not.toBeInTheDocument();
    cleanup();

    lineStations();
    const days: string[] = [];
    server.use(
      http.get("/api/line/summary", ({ request }) => {
        days.push(new URL(request.url).searchParams.get("days") ?? "");
        return HttpResponse.json(
          summaryBody([
            { fromStationId: "input", toStationId: "spec", count: 2 },
          ]),
        );
      }),
    );
    renderApp("/line");

    const picker = await screen.findByLabelText("Window");
    expect(picker).toHaveValue("7");
    const options = within(picker).getAllByRole("option");
    expect(options).toHaveLength(30);
    expect(options[0]).toHaveTextContent("1 day");
    expect(options[1]).toHaveTextContent("2 days");
    expect(options[29]).toHaveTextContent("30 days");
    expect(picker.className).toContain("rounded-lg");
    expect(picker.className).toContain("focus-visible:ring-3");
    expect(
      picker.compareDocumentPosition(
        screen.getByRole("region", { name: "Assembly line" }),
      ) & Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    await waitFor(() => expect(days).toContain("7"));

    await user.selectOptions(picker, "14");
    await waitFor(() => expect(days).toContain("14"));
    expect(
      await screen.findByRole("button", {
        name: "2 items sent back from Input to Spec in the last 14 days",
      }),
    ).toHaveTextContent("2 sent back, 14 days");

    await user.selectOptions(picker, "1");
    expect(
      await screen.findByRole("button", {
        name: "2 items sent back from Input to Spec in the last 1 day",
      }),
    ).toHaveTextContent("2 sent back, 1 day");
  });

  it("keeps station counts while the next window loads", async () => {
    const user = userEvent.setup();
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    let calls = 0;
    let release = () => {};
    server.use(
      http.get("/api/line/summary", async ({ request }) => {
        calls += 1;
        const days = new URL(request.url).searchParams.get("days");
        if (calls > 1) {
          await new Promise<void>((resolve) => {
            release = resolve;
          });
        }
        return HttpResponse.json({
          stations: [
            {
              stationId: "spec",
              counts: { ...zeroCounts, in_progress: days === "2" ? 4 : 2 },
            },
          ],
          sendBacks: [],
        });
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "Building at Spec: 2" }),
    ).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Window"), "2");
    expect(
      screen.getByRole("link", { name: "Building at Spec: 2" }),
    ).toBeInTheDocument();
    release();
    expect(
      await screen.findByRole("link", { name: "Building at Spec: 4" }),
    ).toBeInTheDocument();
  });
});

describe("send-back dialog", () => {
  it("lists send-backs for the clicked arc", async () => {
    const user = userEvent.setup();
    const urls: string[] = [];
    const newer = "2026-12-12T09:14:03.000Z";
    const older = "2026-12-11T08:00:00.000Z";
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 2 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", ({ request }) => {
        urls.push(request.url);
        return HttpResponse.json({
          sendBacks: [
            entry("Newer draft", "changes_requested", newer),
            entry("Older draft", "in_progress", older, "item-2"),
          ],
        });
      }),
    );
    renderApp("/line");

    await user.click(await arcButton(2, "Spec", "Input"));
    const dialog = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    expect(within(dialog).getByText("Last 7 days")).toBeInTheDocument();
    const url = new URL(urls[0] ?? "");
    expect(url.pathname).toBe("/api/line/send-backs");
    expect(url.searchParams.get("fromStationId")).toBe("spec");
    expect(url.searchParams.get("toStationId")).toBe("input");
    expect(url.searchParams.get("days")).toBe("7");
    const items = within(dialog).getAllByRole("listitem");
    expect(items.map((item) => item.textContent)).toEqual([
      `Newer draftChanges requested${formatLastSaved(newer)}`,
      `Older draftIn progress${formatLastSaved(older)}`,
    ]);
    expect(items[0]?.querySelector("time")).toHaveAttribute("datetime", newer);
    expect(items[1]?.querySelector("time")).toHaveAttribute("datetime", older);
    expect(within(dialog).queryByRole("link")).not.toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: "Close" }),
    ).toBeInTheDocument();
  });

  it("shows a loading state, then the list", async () => {
    const user = userEvent.setup();
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", async () => {
        await pending;
        return HttpResponse.json({
          sendBacks: [
            entry("Draft", "awaiting_review", "2026-12-12T09:14:03.000Z"),
          ],
        });
      }),
    );
    renderApp("/line");

    await user.click(await arcButton(1, "Spec", "Input"));
    const loading = await screen.findByText("Loading send-backs…");
    expect(loading).toHaveAttribute("role", "status");
    expect(
      screen.queryByText("No send-backs in this window."),
    ).not.toBeInTheDocument();
    release();
    const dialog = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    expect(await within(dialog).findByText("Draft")).toBeInTheDocument();
    expect(within(dialog).getByText("Awaiting review")).toBeInTheDocument();
    expect(screen.queryByText("Loading send-backs…")).not.toBeInTheDocument();
  });

  it("says when the window has no send-backs", async () => {
    const user = userEvent.setup();
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", () =>
        HttpResponse.json({ sendBacks: [] }),
      ),
    );
    renderApp("/line");

    await user.click(await arcButton(1, "Spec", "Input"));
    const dialog = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    expect(
      within(dialog).getByText("No send-backs in this window."),
    ).toBeInTheDocument();
    expect(within(dialog).queryByRole("listitem")).not.toBeInTheDocument();
    expect(within(dialog).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("retries after a failed list", async () => {
    const user = userEvent.setup();
    let fail = true;
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", () => {
        if (fail) {
          return HttpResponse.json(
            { error: { code: "internal", message: "down" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({
          sendBacks: [entry("Draft", "done", "2026-12-12T09:14:03.000Z")],
        });
      }),
    );
    renderApp("/line");

    await user.click(await arcButton(1, "Spec", "Input"));
    const dialog = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Could not load the send-backs.",
    );
    expect(
      screen.queryByText("Could not load the counts."),
    ).not.toBeInTheDocument();
    fail = false;
    await user.click(within(dialog).getByRole("button", { name: "Retry" }));
    expect(await within(dialog).findByText("Draft")).toBeInTheDocument();
    expect(within(dialog).getByText("Done")).toBeInTheDocument();
    expect(within(dialog).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("follows a 401 to sign-in", async () => {
    const user = userEvent.setup();
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", () =>
        HttpResponse.json(
          { error: { code: "unauthenticated", message: "Sign in required" } },
          { status: 401 },
        ),
      ),
    );
    renderApp("/line");

    await user.click(await arcButton(1, "Spec", "Input"));
    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/line",
    );
    expect(
      screen.queryByText("Could not load the send-backs."),
    ).not.toBeInTheDocument();
  });

  it("returns focus to the arc when the dialog closes", async () => {
    const user = userEvent.setup();
    lineStations();
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json(
          summaryBody([
            { fromStationId: "spec", toStationId: "input", count: 1 },
          ]),
        ),
      ),
      http.get("/api/line/send-backs", () =>
        HttpResponse.json({ sendBacks: [] }),
      ),
    );
    renderApp("/line");

    const button = await arcButton(1, "Spec", "Input");
    await user.click(button);
    const dialog = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    await user.click(within(dialog).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(button).toHaveFocus();

    await user.keyboard("{Enter}");
    const again = await screen.findByRole("dialog", {
      name: "Sent back from Spec to Input",
    });
    const overlay = document.querySelector("[data-slot='dialog-overlay']");
    expect(overlay).not.toBeNull();
    await user.click(overlay as Element);
    expect(again).not.toBeInTheDocument();
    expect(button).toHaveFocus();
  });

  it("reloads the open list when the window changes and the arc remains", async () => {
    const listDays: string[] = [];
    lineStations();
    server.use(
      http.get("/api/line/summary", ({ request }) => {
        const days = new URL(request.url).searchParams.get("days");
        return HttpResponse.json(
          summaryBody([
            {
              fromStationId: "spec",
              toStationId: "input",
              count: days === "3" ? 4 : 2,
            },
          ]),
        );
      }),
      http.get("/api/line/send-backs", ({ request }) => {
        const params = new URL(request.url).searchParams;
        listDays.push(params.get("days") ?? "");
        return HttpResponse.json({
          sendBacks: [
            entry("Draft", "in_progress", "2026-12-12T09:14:03.000Z"),
          ],
        });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(await arcButton(2, "Spec", "Input"));
    expect(await screen.findByText("Draft")).toBeInTheDocument();
    expect(listDays).toEqual(["7"]);
    fireEvent.change(
      screen.getByRole("combobox", { name: "Window", hidden: true }),
      { target: { value: "3" } },
    );
    expect(
      await screen.findByRole("dialog", {
        name: "Sent back from Spec to Input",
      }),
    ).toBeInTheDocument();
    expect(await screen.findByText("Last 3 days")).toBeInTheDocument();
    await waitFor(() => expect(listDays).toContain("3"));
    expect(await screen.findByText("Draft")).toBeInTheDocument();
    expect(
      await screen.findByRole("button", {
        name: "4 items sent back from Spec to Input in the last 3 days",
        hidden: true,
      }),
    ).toHaveAttribute("aria-expanded", "true");
  });

  it("closes the dialog and focuses the window when the arc disappears", async () => {
    lineStations();
    server.use(
      http.get("/api/line/summary", ({ request }) => {
        const days = new URL(request.url).searchParams.get("days");
        return HttpResponse.json(
          summaryBody(
            days === "1"
              ? []
              : [{ fromStationId: "spec", toStationId: "input", count: 1 }],
          ),
        );
      }),
      http.get("/api/line/send-backs", () =>
        HttpResponse.json({
          sendBacks: [
            entry("Draft", "in_progress", "2026-12-12T09:14:03.000Z"),
          ],
        }),
      ),
    );
    const user = userEvent.setup();
    renderApp("/line");

    await user.click(await arcButton(1, "Spec", "Input"));
    expect(await screen.findByText("Draft")).toBeInTheDocument();
    fireEvent.change(
      screen.getByRole("combobox", { name: "Window", hidden: true }),
      { target: { value: "1" } },
    );
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    expect(
      screen.queryByRole("button", { name: /sent back/ }),
    ).not.toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByLabelText("Window")).toHaveFocus();
    });
    expect(screen.getByLabelText("Window")).toHaveValue("1");
  });
});

describe("line send-backs mock", () => {
  function sendBackUrl(search = "") {
    return new URL(
      `/api/line/send-backs${search}`,
      window.location.origin,
    ).toString();
  }

  function summaryUrl(search = "") {
    return new URL(
      `/api/line/summary${search}`,
      window.location.origin,
    ).toString();
  }

  function back(
    fromStationId: string,
    toStationId: string,
    at: string,
    title = "Draft",
    itemId = "item-1",
  ): MockSendBack {
    return {
      itemId,
      title,
      status: "in_progress",
      fromStationId,
      toStationId,
      at,
    };
  }

  it("requires a session before it checks the query", async () => {
    let response = await fetch(sendBackUrl());
    expect(response.status).toBe(401);
    response = await fetch(sendBackUrl("?days=0"));
    expect(response.status).toBe(401);

    db.authenticated = true;
    for (const search of [
      "",
      "?fromStationId=spec",
      "?toStationId=input",
      "?fromStationId=&toStationId=input",
      "?fromStationId=spec&toStationId=",
    ]) {
      response = await fetch(sendBackUrl(search));
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({
        error: {
          code: "invalid_request",
          message: "fromStationId and toStationId are required",
        },
      });
    }
    for (const days of ["0", "31", "1.5", "01", "abc", ""]) {
      response = await fetch(
        sendBackUrl(`?fromStationId=spec&toStationId=input&days=${days}`),
      );
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({
        error: {
          code: "invalid_request",
          message: "days must be an integer from 1 to 30",
        },
      });
    }
    for (const days of ["1", "30"]) {
      response = await fetch(
        sendBackUrl(`?fromStationId=spec&toStationId=input&days=${days}`),
      );
      expect(response.status).toBe(200);
    }
    response = await fetch(
      sendBackUrl("?fromStationId=spec&toStationId=input"),
    );
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ sendBacks: [] });
  });

  it("lists the pair newest first inside the window", async () => {
    db.authenticated = true;
    const recent = new Date(Date.now() - 60 * 60 * 1000).toISOString();
    const earlier = new Date(Date.now() - 2 * day).toISOString();
    const outside = new Date(Date.now() - 8 * day).toISOString();
    const edge = new Date(Date.now() - 7 * day + 60_000).toISOString();
    db.sendBacks = [
      back("spec", "input", earlier, "Earlier", "item-1"),
      back("spec", "input", outside, "Old", "item-9"),
      back("other", "input", recent, "Other", "item-3"),
      back("spec", "input", recent, "Recent", "item-1"),
      { ...back("spec", "input", edge, "Edge", "item-4"), status: "done" },
    ];

    const response = await fetch(
      sendBackUrl("?fromStationId=spec&toStationId=input"),
    );
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({
      sendBacks: [
        {
          itemId: "item-1",
          title: "Recent",
          status: "in_progress",
          at: recent,
        },
        {
          itemId: "item-1",
          title: "Earlier",
          status: "in_progress",
          at: earlier,
        },
        { itemId: "item-4", title: "Edge", status: "done", at: edge },
      ],
    });

    const narrow = await fetch(
      sendBackUrl("?fromStationId=spec&toStationId=input&days=1"),
    );
    expect(await narrow.json()).toEqual({
      sendBacks: [
        {
          itemId: "item-1",
          title: "Recent",
          status: "in_progress",
          at: recent,
        },
      ],
    });
  });

  it("counts send-backs on the current line in station order", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 2), station("input", "Input", 1)];
    const recent = new Date(Date.now() - 60 * 60 * 1000).toISOString();
    const mid = new Date(Date.now() - 3 * day).toISOString();
    const outside = new Date(Date.now() - 8 * day).toISOString();
    db.sendBacks = [
      back("spec", "input", recent, "One", "item-1"),
      back("spec", "input", recent, "Two", "item-2"),
      back("input", "spec", recent, "Back", "item-3"),
      back("input", "spec", mid, "Mid", "item-8"),
      back("spec", "spec", recent, "Loop", "item-4"),
      back("spec", "missing", recent, "Gone", "item-5"),
      back("missing", "input", recent, "Lost", "item-6"),
      back("input", "spec", outside, "Old", "item-7"),
    ];

    const response = await fetch(summaryUrl());
    expect(response.status).toBe(200);
    const body = (await response.json()) as {
      sendBacks: {
        fromStationId: string;
        toStationId: string;
        count: number;
      }[];
    };
    expect(body.sendBacks).toEqual([
      { fromStationId: "input", toStationId: "spec", count: 2 },
      { fromStationId: "spec", toStationId: "input", count: 2 },
      { fromStationId: "spec", toStationId: "spec", count: 1 },
    ]);

    const narrow = await fetch(summaryUrl("?days=1"));
    const narrowBody = (await narrow.json()) as typeof body;
    expect(narrowBody.sendBacks).toEqual([
      { fromStationId: "input", toStationId: "spec", count: 1 },
      { fromStationId: "spec", toStationId: "input", count: 2 },
      { fromStationId: "spec", toStationId: "spec", count: 1 },
    ]);
  });
});

function paths() {
  return [...document.querySelectorAll("[data-thickness]")] as SVGPathElement[];
}
