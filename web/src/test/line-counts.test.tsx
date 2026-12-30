import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import type { Station, StationConfig } from "@/lib/api/types";
import { db, type MockItem } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

const createdAt = "2026-12-01T00:00:00.000Z";

function station(id: string, name: string, position: number): Station {
  return { id, name, artifact: name, position, createdAt };
}

function config(enabled: boolean): StationConfig {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled, instructions: "", blocksApproval: false },
    sendBack: "any_earlier",
    revision: enabled ? 1 : 0,
    updatedAt: enabled ? createdAt : null,
  };
}

function item(id: string, stationId: string | null, status?: string): MockItem {
  return {
    id,
    title: id,
    description: null,
    source: null,
    createdAt,
    stationId,
    statusChangedAt: createdAt,
    ...(status === undefined ? {} : { status }),
  };
}

function many(
  prefix: string,
  stationId: string,
  status: string,
  count: number,
) {
  return Array.from({ length: count }, (_, index) =>
    item(`${prefix}-${index}`, stationId, status),
  );
}

function lineWithWork() {
  db.authenticated = true;
  db.stations = [station("spec", "Spec", 1), station("input", "Input", 2)];
  db.configs = { spec: config(true) };
  db.items = [
    ...many("build", "spec", "in_progress", 2),
    item("change", "spec", "changes_requested"),
    ...many("review", "spec", "awaiting_review", 3),
    ...many("done", "spec", "done", 7),
    item("input-build", "input", "in_progress"),
  ];
}

function summaryUrl(search = "") {
  return new URL(
    `/api/line/summary${search}`,
    window.location.origin,
  ).toString();
}

function failure(status: number, code: string, message: string) {
  return HttpResponse.json({ error: { code, message } }, { status });
}

describe("line counts", () => {
  it("WEB-ROW-06 shows building and changes-requested links in WORKER", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1), station("input", "Input", 2)];
    db.items = [
      ...many("build", "spec", "in_progress", 2),
      item("change", "spec", "changes_requested"),
    ];
    renderApp("/line");

    const spec = await screen.findByRole("article", { name: "Spec" });
    const worker = within(spec).getByRole("heading", {
      name: "WORKER",
    }).parentElement as HTMLElement;
    const building = await within(worker).findByRole("link", {
      name: "2 building at Spec",
    });
    expect(building).toHaveAttribute(
      "href",
      "/board?stationId=spec&project=all",
    );
    expect(building).toHaveTextContent("2 building");
    expect(
      within(worker).getByRole("link", {
        name: "1 changes requested at Spec",
      }),
    ).toHaveTextContent("1 changes requested");

    const input = screen.getByRole("article", { name: "Input" });
    const inputWorker = within(input).getByRole("heading", {
      name: "WORKER",
    }).parentElement as HTMLElement;
    expect(
      await within(inputWorker).findByRole("link", {
        name: "0 building at Input",
      }),
    ).toHaveTextContent("0 building");
    expect(
      within(inputWorker).queryByRole("link", {
        name: /changes requested/,
      }),
    ).not.toBeInTheDocument();
  });

  it("WEB-ROW-07 shows review policy text once the station config is known", async () => {
    db.authenticated = true;
    db.stations = [
      station("proposal", "Proposal", 1),
      station("spec", "Spec", 2),
      station("implementation", "Implementation", 3),
    ];
    db.configs = { proposal: config(true), spec: config(false) };
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config", async ({ params }) => {
        if (String(params.stationId) === "implementation") await pending;
        const enabled = String(params.stationId) === "proposal";
        return HttpResponse.json(config(enabled));
      }),
    );
    renderApp("/line");

    const proposal = await screen.findByRole("article", { name: "Proposal" });
    expect(
      await within(proposal).findByText("Inspector, then a person"),
    ).toBeInTheDocument();
    const spec = screen.getByRole("article", { name: "Spec" });
    expect(await within(spec).findByText("A person")).toBeInTheDocument();
    const implementation = screen.getByRole("article", {
      name: "Implementation",
    });
    expect(
      within(implementation).queryByText("Inspector, then a person"),
    ).not.toBeInTheDocument();
    expect(
      within(implementation).queryByText("A person"),
    ).not.toBeInTheDocument();
    release();
    expect(
      await within(implementation).findByText("A person"),
    ).toBeInTheDocument();
  });

  it("WEB-ROW-08 keeps inspecting visible when the inspector is off and work remains", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.configs = { spec: config(false) };
    db.items = [
      item("look", "spec", "inspecting"),
      ...many("review", "spec", "awaiting_review", 2),
    ];
    renderApp("/line");

    const spec = await screen.findByRole("article", { name: "Spec" });
    const reviewed = within(spec).getByRole("heading", {
      name: "REVIEWED BY",
    }).parentElement as HTMLElement;
    expect(await within(reviewed).findByText("A person")).toBeInTheDocument();
    expect(
      within(reviewed).getByRole("link", { name: "1 inspecting at Spec" }),
    ).toHaveAttribute("href", "/board?stationId=spec&project=all");
    expect(
      within(reviewed).getByRole("link", { name: "2 to review at Spec" }),
    ).toHaveTextContent("2 to review");
  });

  it("shows worker counts and review counts, and never shows done", async () => {
    lineWithWork();
    const user = userEvent.setup();
    renderApp("/line");

    const building = await screen.findByRole("link", {
      name: "2 building at Spec",
    });
    expect(building).toHaveAttribute(
      "href",
      "/board?stationId=spec&project=all",
    );
    expect(building).toHaveClass("focus-visible:outline-2");
    expect(building).toHaveTextContent("2 building");
    expect(screen.getByText("1 changes requested")).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /changes requested at Input/ }),
    ).not.toBeInTheDocument();

    const inspecting = await screen.findByRole("link", {
      name: "0 inspecting at Spec",
    });
    expect(inspecting).toHaveTextContent("0 inspecting");
    expect(
      screen.queryByRole("link", { name: /inspecting at Input/ }),
    ).not.toBeInTheDocument();
    const review = screen.getByRole("link", {
      name: "0 to review at Input",
    });
    expect(review).toHaveTextContent("0 to review");
    expect(
      screen.getByRole("link", { name: "3 to review at Spec" }),
    ).toBeInTheDocument();

    const region = screen.getByRole("region", { name: "Assembly line" });
    expect(region).toHaveTextContent("2 building");
    expect(region.textContent).not.toMatch(/done/i);
    expect(region.textContent).not.toMatch(/\b7\b/);
    const spec = screen.getByRole("article", { name: "Spec" });
    const inputCard = screen.getByRole("article", { name: "Input" });
    const addEnd = screen.getByRole("button", {
      name: "Add station at position 3",
    });
    expect(
      spec.compareDocumentPosition(inputCard) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      inputCard.compareDocumentPosition(review) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      review.compareDocumentPosition(addEnd) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    const list = screen.getByRole("list", { name: "Work on the line" });
    expect(list).toHaveClass("sr-only");
    expect(
      within(list)
        .getAllByRole("listitem")
        .map((entry) => entry.textContent),
    ).toEqual([
      "Spec: 2 building, 1 changes requested, 0 inspecting, 3 awaiting review",
      "Input: 1 building, 0 changes requested, 0 awaiting review",
    ]);

    for (const name of [
      "2 building at Spec",
      "1 changes requested at Spec",
      "0 inspecting at Spec",
      "0 to review at Input",
    ]) {
      await user.click(screen.getByRole("link", { name }));
      expect(
        await screen.findByText(/Showing (Spec|Input)/),
      ).toBeInTheDocument();
      await user.click(screen.getByRole("link", { name: "Line" }));
      await screen.findByRole("link", { name: "2 building at Spec" });
    }
  });

  it.each([
    {
      name: "hides the inspector when it is off and idle",
      enabled: false,
      inspecting: 0,
      shown: false,
    },
    {
      name: "shows a zero inspector when it is on",
      enabled: true,
      inspecting: 0,
      shown: true,
    },
    {
      name: "shows the inspector when work is inspecting",
      enabled: false,
      inspecting: 2,
      shown: true,
    },
  ])("$name", async ({ enabled, inspecting, shown }) => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.configs = { spec: config(enabled) };
    db.items = many("look", "spec", "inspecting", inspecting);
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "0 building at Spec" }),
    ).toBeInTheDocument();
    const name = `${inspecting} inspecting at Spec`;
    if (shown) {
      expect(await screen.findByRole("link", { name })).toBeInTheDocument();
    } else {
      await expect(
        screen.findByRole(
          "link",
          { name: /inspecting at Spec/ },
          { timeout: 400 },
        ),
      ).rejects.toThrow();
    }
  });

  it("shows the inspector during config load only when something is inspecting", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.items = many("look", "beta", "inspecting", 2);
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/stations/:stationId/config", async ({ params }) => {
        await pending;
        return HttpResponse.json(config(String(params.stationId) === "alpha"));
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "0 building at Alpha" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /inspecting at Alpha/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "2 inspecting at Beta" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("list", { name: "Work on the line" }),
    ).toHaveTextContent(
      "Alpha: 0 building, 0 changes requested, 0 awaiting review",
    );

    release();
    expect(
      await screen.findByRole("link", { name: "0 inspecting at Alpha" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("list", { name: "Work on the line" }),
    ).toHaveTextContent(
      "Alpha: 0 building, 0 changes requested, 0 inspecting, 0 awaiting review",
    );
  });

  it("keeps a failed config quiet and shows the inspector only for inspecting work", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.configs = { alpha: config(true) };
    db.items = many("look", "beta", "inspecting", 2);
    server.use(
      http.get("/api/stations/:stationId/config", () =>
        failure(500, "internal", "nope"),
      ),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "2 inspecting at Beta" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /inspecting at Alpha/ }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByText("nope")).not.toBeInTheDocument();
    expect(
      screen.queryByText("Inspector, then a person"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("A person")).not.toBeInTheDocument();
  });

  it("treats a station missing from the summary as zeros", async () => {
    db.authenticated = true;
    db.stations = [station("alpha", "Alpha", 1), station("beta", "Beta", 2)];
    db.configs = { beta: config(true) };
    server.use(
      http.get("/api/line/summary", () =>
        HttpResponse.json({
          stations: [
            {
              stationId: "alpha",
              counts: {
                in_progress: 1,
                changes_requested: 2,
                inspecting: 3,
                awaiting_review: 4,
                done: 9,
              },
            },
          ],
          sendBacks: [
            { fromStationId: "alpha", toStationId: "beta", count: 9 },
          ],
        }),
      ),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "1 building at Alpha" }),
    ).toBeInTheDocument();
    expect(screen.getByText("2 changes requested")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "3 inspecting at Alpha" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "4 to review at Alpha" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "0 building at Beta" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: "0 inspecting at Beta" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "0 to review at Beta" }),
    ).toBeInTheDocument();
    const region = screen.getByRole("region", { name: "Assembly line" });
    expect(
      screen.getByRole("article", { name: "Alpha" }).textContent,
    ).not.toMatch(/\b9\b/);
    expect(
      screen.getByRole("article", { name: "Beta" }).textContent,
    ).not.toMatch(/\b9\b/);
    expect(region.textContent).not.toMatch(/done/i);
  });

  it("renders cards without counts while the summary loads", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    let release = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/line/summary", async () => {
        await pending;
        return HttpResponse.json({
          inbox: { waiting: 0 },
          stations: [],
          sendBacks: [],
        });
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("article", { name: "Spec" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("list", { name: "Work on the line" }),
    ).not.toBeInTheDocument();
    release();
    expect(
      await screen.findByRole("link", { name: "0 building at Spec" }),
    ).toBeInTheDocument();
  });

  it("WEB-ROW-12 keeps station rows and Retry when the summary fails", async () => {
    db.authenticated = true;
    db.stations = [
      {
        ...station("proposal", "Proposal", 1),
        artifact: "Change proposal",
        wipLimit: 1,
      },
    ];
    db.configs = { proposal: config(true) };
    db.items = [item("one", "proposal", "in_progress")];
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    renderApp("/line");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    const card = screen.getByRole("article", { name: "Proposal" });
    expect(within(card).getByText("Inbox item")).toBeInTheDocument();
    expect(within(card).getByText("Change proposal")).toBeInTheDocument();
    expect(
      await within(card).findByText("Inspector, then a person"),
    ).toBeInTheDocument();
    expect(within(card).queryByRole("link")).not.toBeInTheDocument();
    expect(within(card).queryByText("(!)")).not.toBeInTheDocument();
    expect(screen.queryByText("Sent back to")).not.toBeInTheDocument();
  });

  it("shows an alert and retry restores the counts", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.items = [item("one", "spec", "in_progress")];
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load the counts.",
    );
    expect(screen.getByRole("article", { name: "Spec" })).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    server.resetHandlers();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(
      await screen.findByRole("link", { name: "1 building at Spec" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("refetches the summary when the window regains focus", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 1)];
    db.items = [item("one", "spec", "in_progress")];
    const { queryClient } = renderApp("/line");

    expect(
      await screen.findByRole("link", { name: "1 building at Spec" }),
    ).toBeInTheDocument();
    const summary = queryClient
      .getQueryCache()
      .findAll({ queryKey: ["line", "summary"] })[0];
    if (!summary) throw new Error("summary query missing");
    queryClient.setQueryData(
      summary.queryKey,
      queryClient.getQueryData(summary.queryKey),
      { updatedAt: Date.now() - 31_000 },
    );
    db.items = [
      item("one", "spec", "in_progress"),
      item("two", "spec", "in_progress"),
    ];
    window.dispatchEvent(new Event("visibilitychange"));
    expect(
      await screen.findByRole("link", { name: "2 building at Spec" }),
    ).toBeInTheDocument();
  });

  it("follows a 401 on the summary to sign-in", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/line/summary", () =>
        failure(401, "unauthenticated", "Sign in required"),
      ),
    );
    renderApp("/line");

    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/line",
    );
    expect(
      screen.queryByText("Could not load the counts."),
    ).not.toBeInTheDocument();
  });

  it("leaves the empty line unchanged when the summary fails", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/line/summary", () => failure(500, "internal", "down")),
    );
    renderApp("/line");

    expect(
      await screen.findByText(
        "No stations yet. The assembly line will appear here once a pipeline is configured.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Retry" }),
    ).not.toBeInTheDocument();
  });

  it("leaves home and navigation unchanged", async () => {
    db.authenticated = true;
    const { router } = renderApp("/");

    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line");
    expect(screen.getByRole("link", { name: "Line" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Board" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Settings" })).toBeInTheDocument();
    expect(screen.queryByText(/building/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("list", { name: "Work on the line" }),
    ).not.toBeInTheDocument();
  });

  it("sends Assemble home to the Line and keeps Back on the previous page", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    const { router } = renderApp("/board");

    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Assemble home" }));
    expect(
      await screen.findByRole("heading", { name: "Line" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/line");

    act(() => {
      router.history.back();
    });
    expect(
      await screen.findByRole("heading", { name: "Board" }),
    ).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/board");
  });
});

describe("line summary mock", () => {
  it("requires a session and a days value from 1 to 30", async () => {
    let response = await fetch(summaryUrl("?days=0"));
    expect(response.status).toBe(401);

    db.authenticated = true;
    for (const days of ["0", "31", "1.5", "01", "abc", ""]) {
      response = await fetch(summaryUrl(`?days=${days}`));
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({
        error: {
          code: "invalid_request",
          message: "days must be an integer from 1 to 30",
        },
      });
    }
    for (const days of ["1", "30"]) {
      response = await fetch(summaryUrl(`?days=${days}`));
      expect(response.status).toBe(200);
    }
    response = await fetch(summaryUrl());
    expect(response.status).toBe(200);
  });

  it("counts items on current stations and ignores the rest", async () => {
    db.authenticated = true;
    db.stations = [station("spec", "Spec", 2), station("input", "Input", 1)];
    db.items = [
      ...many("build", "input", "in_progress", 2),
      item("change", "input", "changes_requested"),
      item("open", "input"),
      item("look", "spec", "inspecting"),
      item("wait", "spec", "awaiting_review"),
      ...many("done", "spec", "done", 2),
      item("odd", "spec", "nope"),
      item("blank", "spec", ""),
      item("inbox", null, "in_progress"),
      item("lost", "missing", "in_progress"),
    ];

    const response = await fetch(summaryUrl());
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({
      inbox: { waiting: 1 },
      stations: [
        {
          stationId: "input",
          counts: {
            in_progress: 3,
            changes_requested: 1,
            inspecting: 0,
            awaiting_review: 0,
            done: 0,
          },
          working: [],
        },
        {
          stationId: "spec",
          counts: {
            in_progress: 2,
            changes_requested: 0,
            inspecting: 1,
            awaiting_review: 1,
            done: 2,
          },
          working: [],
        },
      ],
      sendBacks: [],
    });
  });
});
