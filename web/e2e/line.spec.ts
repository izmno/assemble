import { expect, type Page, test } from "@playwright/test";

test("adds a station from the empty line", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await expect(
    page.getByText(
      "No stations yet. The assembly line will appear here once a pipeline is configured.",
    ),
  ).toBeVisible();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const dialog = page.getByRole("dialog", { name: "Add station" });
  await expect(dialog.getByLabel("Position")).toHaveValue("1");
  await dialog.getByLabel("Name").fill("Input");
  await dialog.getByLabel("Artifact").fill("Input entry");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();

  await expect(dialog).toBeHidden();
  const card = page.getByRole("article", { name: "Input" });
  await expect(card).toBeVisible();
  await expect(card).toBeFocused();
  await expect(card).toContainText("Input entry");
});

test("configures a station from its card", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Configure" }).click();
  const panel = page.getByRole("dialog", { name: "Configure: Proposal" });
  await expect(panel).toBeVisible();
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();
  const guidelines = panel.getByLabel("Guidelines");
  await expect(guidelines).toHaveAttribute(
    "placeholder",
    "Describe how this artifact must be written",
  );
  await guidelines.fill("A proposal has a goal");
  await panel.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Configuration saved")).toBeVisible();
  await expect(panel.getByText(/Last saved/)).toBeVisible();
  await expect(
    page.getByRole("article", { name: "Proposal" }),
  ).not.toContainText("A proposal has a goal");
  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toBeHidden();
});

test("loads an earlier revision from history", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Configure" }).click();
  const panel = page.getByRole("dialog", { name: "Configure: Proposal" });
  const guidelines = panel.getByLabel("Guidelines");
  await guidelines.fill("First");
  await panel.getByRole("button", { name: "Save" }).click();
  await expect(panel.getByRole("button", { name: "Save" })).toBeDisabled();
  await page.mouse.move(0, 0);
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);
  await guidelines.fill("Second");
  await panel.getByRole("button", { name: "Save" }).click();
  await expect(panel.getByRole("button", { name: "Save" })).toBeDisabled();
  await page.mouse.move(0, 0);
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);

  await panel.getByRole("tab", { name: "History" }).click();
  const list = panel.getByRole("list", { name: "Configuration revisions" });
  const rows = list.getByRole("listitem");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("r2");
  await expect(rows.nth(1)).toContainText("r1");
  await expect(rows.nth(1)).toContainText("(first)");
  await panel.getByRole("button", { name: "View revision 1" }).click();
  await panel.getByRole("button", { name: "Load into form" }).click();
  await expect(panel.getByRole("tab", { name: "Settings" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(panel.getByLabel("Guidelines")).toHaveValue("First");
  await expect(panel.getByRole("button", { name: "Save" })).toBeEnabled();
});

test("configure panel covers a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("button", { name: "Configure" }).click();

  const panel = page.getByRole("dialog", { name: "Configure: Proposal" });
  await expect(panel).toBeVisible();
  const box = await panel.boundingBox();
  expect(box?.x).toBe(0);
  expect(box?.width).toBe(375);
  expect(box?.height).toBe(800);
  await panel.getByRole("button", { name: "Close" }).focus();
  await page.keyboard.press("Tab");
  await expect(panel.getByRole("tab", { name: "Settings" })).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(panel.getByLabel("Guidelines")).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(panel.getByRole("tab", { name: "Settings" })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(panel.getByRole("button", { name: "Close" })).toBeFocused();
});

test("renames, moves, and removes stations from the card menu", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Input");
  await add.getByLabel("Artifact").fill("Input entry");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Add station", exact: true }).click();
  await add.getByLabel("Name").fill("Spec");
  await add.getByLabel("Artifact").fill("Spec page");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Actions for Spec" }).click();
  await page.getByRole("menuitem", { name: "Edit" }).click();
  const edit = page.getByRole("dialog", { name: "Edit station" });
  await expect(edit.getByLabel("Name")).toHaveValue("Spec");
  await expect(edit.getByLabel("Artifact")).toHaveValue("Spec page");
  await expect(edit.getByLabel("Position")).toHaveValue("2");
  await expect(edit.getByLabel("Position")).toContainText("2 (end)");
  await edit.getByLabel("Name").fill("Specification");
  await edit.getByLabel("Position").selectOption("1");
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(edit).toBeHidden();
  const renamed = page.getByRole("article", { name: "Specification" });
  await expect(renamed).toBeFocused();
  await expect(page.getByRole("article").first()).toContainText(
    "Specification",
  );

  await page.getByRole("button", { name: "Actions for Specification" }).click();
  await page.getByRole("menuitem", { name: "Move right" }).click();
  await expect(page.getByRole("article").first()).toContainText("Input");
  await expect(renamed).toBeFocused();

  await page.getByRole("button", { name: "Actions for Input" }).click();
  await page.getByRole("menuitem", { name: "Remove station" }).click();
  const confirm = page.getByRole("alertdialog");
  await expect(confirm).toContainText('Remove station "Input"?');
  await expect(confirm).toContainText(
    "Its configuration is deleted. Stations after it move up one place.",
  );
  await confirm.getByRole("button", { name: "Remove station" }).click();
  await expect(confirm).toBeHidden();
  await expect(page.getByRole("article", { name: "Input" })).toHaveCount(0);
  await expect(renamed).toBeFocused();

  const actions = page.getByRole("button", {
    name: "Actions for Specification",
  });
  await actions.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menuitem", { name: "Edit" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(actions).toBeFocused();
});

test("opens a station's board from a line count", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Input");
  await add.getByLabel("Artifact").fill("Input entry");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Add station", exact: true }).click();
  await add.getByLabel("Name").fill("Spec");
  await add.getByLabel("Artifact").fill("Spec page");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  const spec = page.getByRole("article", { name: "Spec" });
  await spec.getByRole("button", { name: "Configure" }).click();
  const panel = page.getByRole("dialog", { name: "Configure: Spec" });
  await panel.getByRole("checkbox", { name: "Inspect this artifact" }).check();
  await panel.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Configuration saved")).toBeVisible();
  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toBeHidden();

  await expect(
    page.getByRole("link", { name: "Building at Input: 0" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Building at Spec: 0" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Inspecting after Spec: 0" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Awaiting review after Spec: 0" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Inspecting after Input: 0" }),
  ).toHaveCount(0);
  await expect(page.getByText("changes req.")).toHaveCount(0);

  await page.getByRole("link", { name: "Building at Spec: 0" }).click();
  await expect(page.getByText("Showing Spec")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Spec - 0" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Input - 0" })).toHaveCount(0);
  await page.getByRole("link", { name: "Show all stations" }).click();
  await expect(page.getByText("Showing Spec")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Input - 0" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Spec - 0" })).toBeVisible();
});

test("scrolls twenty stations sideways in a narrow window", async ({
  page,
}) => {
  await page.setViewportSize({ width: 600, height: 800 });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("navigation", { name: "Primary" })).toBeVisible();
  await page.evaluate(async () => {
    for (let index = 1; index <= 20; index += 1) {
      const response = await fetch("/api/stations", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Requested-With": "assemble",
        },
        body: JSON.stringify({
          name: `Station ${index}`,
          artifact: `Artifact ${index}`,
        }),
      });
      if (!response.ok) throw new Error(`create ${index}: ${response.status}`);
    }
  });
  await page.getByRole("link", { name: "Line" }).click();

  const region = page.getByRole("region", { name: "Assembly line" });
  await expect(region.getByRole("article")).toHaveCount(20);
  const scrolls = await region.evaluate((element) => {
    const view = element.ownerDocument.defaultView;
    const list = element.querySelector("ol");
    if (!view || !list) throw new Error("line layout is missing");
    return {
      overflowX: view.getComputedStyle(element).overflowX,
      wrap: view.getComputedStyle(list).flexWrap,
      canScroll: element.scrollWidth > element.clientWidth,
    };
  });
  expect(scrolls.overflowX).toBe("auto");
  expect(scrolls.wrap).toBe("nowrap");
  expect(scrolls.canScroll).toBe(true);
  await region.evaluate((element) => {
    element.scrollLeft = element.scrollWidth;
  });
  await expect(
    page.getByRole("article", { name: "Station 20" }),
  ).toBeInViewport();
});

test("picks a send-back window once the line has stations", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await expect(page.getByLabel("Window")).toHaveCount(0);

  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Input");
  await add.getByLabel("Artifact").fill("Input entry");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  const windowPicker = page.getByLabel("Window");
  await expect(windowPicker).toBeVisible();
  await expect(windowPicker).toHaveValue("7");
  await expect(windowPicker.locator("option")).toHaveCount(30);
  await expect(windowPicker.locator("option").first()).toHaveText("1 day");
  await expect(windowPicker.locator("option").last()).toHaveText("30 days");
  const summary = page.waitForRequest(
    (request) =>
      request.url().includes("/api/line/summary") &&
      new URL(request.url()).searchParams.get("days") === "14",
  );
  await windowPicker.selectOption("14");
  await summary;
  await expect(windowPicker).toHaveValue("14");
  await expect(page.getByRole("button", { name: /sent back/ })).toHaveCount(0);
});

const createdAt = "2026-01-15T09:00:00.000Z";
const proposalId = "11111111-1111-4111-8111-111111111111";
const specId = "22222222-2222-4222-8222-222222222222";
const implementationId = "33333333-3333-4333-8333-333333333333";

const lineStations = [
  {
    id: proposalId,
    name: "Proposal",
    artifact: "Proposal",
    position: 1,
    createdAt,
  },
  { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt },
  {
    id: implementationId,
    name: "Implementation",
    artifact: "Implementation",
    position: 3,
    createdAt,
  },
];

const zeroCounts = {
  in_progress: 0,
  changes_requested: 0,
  inspecting: 0,
  awaiting_review: 0,
  done: 0,
};

async function stubLineSendBacks(
  page: Page,
  options: {
    sendBacks?: {
      fromStationId: string;
      toStationId: string;
      count: number;
    }[];
    oneDaySendBacks?: {
      fromStationId: string;
      toStationId: string;
      count: number;
    }[];
    items?: { itemId: string; title: string; status: string; at: string }[];
    delayMs?: number;
    fail?: boolean;
  } = {},
) {
  await page.addInitScript(
    ({ stations, counts, options: stub }) => {
      const original = globalThis.fetch.bind(globalThis);
      globalThis.fetch = async (input, init) => {
        const raw =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : input.url;
        let url: URL;
        try {
          url = new URL(raw);
        } catch {
          return original(input, init);
        }
        if (url.pathname === "/api/line/summary") {
          if (stub.fail) {
            return Response.json(
              { error: { code: "internal", message: "down" } },
              { status: 500 },
            );
          }
          if (stub.delayMs) {
            await new Promise((resolve) => {
              setTimeout(resolve, stub.delayMs);
            });
          }
          const days = url.searchParams.get("days") ?? "7";
          const sendBacks =
            days === "1" && stub.oneDaySendBacks
              ? stub.oneDaySendBacks
              : (stub.sendBacks ?? []);
          return Response.json({
            stations: stations.map((station) => ({
              stationId: station.id,
              counts,
            })),
            sendBacks,
          });
        }
        if (url.pathname === "/api/line/send-backs") {
          return Response.json({ sendBacks: stub.items ?? [] });
        }
        return original(input, init);
      };
    },
    {
      stations: lineStations,
      counts: zeroCounts,
      options,
    },
  );
}

async function openLineWithStations(page: Page) {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, lineStations);
  await page.getByRole("link", { name: "Line" }).click();
  await expect(
    page.getByRole("article", { name: "Implementation" }),
  ).toBeVisible();
}

test("shows send-backs as a list on the sending station", async ({ page }) => {
  await stubLineSendBacks(page, {
    sendBacks: [
      {
        fromStationId: implementationId,
        toStationId: specId,
        count: 2,
      },
      {
        fromStationId: implementationId,
        toStationId: proposalId,
        count: 1,
      },
    ],
    items: [
      {
        itemId: "item-1",
        title: "Draft",
        status: "changes_requested",
        at: "2026-12-12T09:14:03.000Z",
      },
    ],
  });
  await openLineWithStations(page);

  const region = page.getByRole("region", { name: "Assembly line" });
  await expect(region.locator("svg")).toHaveCount(0);
  await expect(region.locator("[data-send-backs]")).toHaveCount(0);

  const implementation = page.getByRole("article", { name: "Implementation" });
  await expect(implementation.getByText("Sent back to")).toBeVisible();
  const lines = implementation.getByRole("button", { name: /sent back to/ });
  await expect(lines).toHaveCount(2);
  await expect(lines.nth(0)).toHaveText(/Proposal/);
  await expect(lines.nth(0)).toHaveText(/1/);
  await expect(lines.nth(1)).toHaveText(/Spec/);
  await expect(lines.nth(1)).toHaveText(/2/);
  await expect(lines.nth(0)).toHaveAccessibleName(
    "Implementation sent back to Proposal: 1 in the last 7 days",
  );
  await expect(lines.nth(1)).toHaveAccessibleName(
    "Implementation sent back to Spec: 2 in the last 7 days",
  );

  await expect(
    page.getByRole("article", { name: "Proposal" }).getByText("Sent back to"),
  ).toHaveCount(0);
  await expect(
    page.getByRole("article", { name: "Spec" }).getByText("Sent back to"),
  ).toHaveCount(0);

  const windowPicker = page.getByLabel("Window");
  await expect(windowPicker).toBeVisible();
  await expect(windowPicker).toHaveValue("7");
  await expect(windowPicker.locator("option")).toHaveCount(30);
  await expect(
    implementation.getByRole("button", { name: "Configure" }),
  ).toBeVisible();
  await expect(
    implementation.getByRole("button", { name: "Actions for Implementation" }),
  ).toBeVisible();

  await lines.nth(1).click();
  const dialog = page.getByRole("dialog", {
    name: "Sent back from Implementation to Spec",
  });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText("Draft")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(lines.nth(1)).toBeFocused();
});

test("hides send-back lists while counts load or fail", async ({ page }) => {
  await stubLineSendBacks(page, {
    delayMs: 1500,
    sendBacks: [
      {
        fromStationId: implementationId,
        toStationId: specId,
        count: 2,
      },
    ],
  });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, lineStations);
  await page.getByRole("link", { name: "Line" }).click();
  await expect(
    page.getByRole("article", { name: "Implementation" }),
  ).toBeVisible();
  await expect(page.getByText("Sent back to")).toHaveCount(0);
  await expect(
    page.getByRole("button", {
      name: "Implementation sent back to Spec: 2 in the last 7 days",
    }),
  ).toBeVisible();
});

test("hides send-back lists after a summary error", async ({ page }) => {
  await stubLineSendBacks(page, { fail: true });
  await openLineWithStations(page);
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load the counts.",
  );
  await expect(page.getByText("Sent back to")).toHaveCount(0);
  await expect(page.getByLabel("Window")).toBeVisible();
});

test("closes the send-back dialog when the pair leaves the window", async ({
  page,
}) => {
  await stubLineSendBacks(page, {
    sendBacks: [
      {
        fromStationId: implementationId,
        toStationId: specId,
        count: 1,
      },
    ],
    oneDaySendBacks: [],
    items: [
      {
        itemId: "item-1",
        title: "Draft",
        status: "in_progress",
        at: "2026-12-12T09:14:03.000Z",
      },
    ],
  });
  await openLineWithStations(page);

  const line = page.getByRole("button", {
    name: "Implementation sent back to Spec: 1 in the last 7 days",
  });
  await line.click();
  await expect(
    page.getByRole("dialog", {
      name: "Sent back from Implementation to Spec",
    }),
  ).toBeVisible();
  await page.getByLabel("Window").selectOption("1");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByLabel("Window")).toBeFocused();
  await expect(page.getByText("Sent back to")).toHaveCount(0);
});

test("keeps send-back lists usable on a phone-width line", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await stubLineSendBacks(page, {
    sendBacks: [
      {
        fromStationId: implementationId,
        toStationId: specId,
        count: 2,
      },
    ],
  });
  await openLineWithStations(page);

  const region = page.getByRole("region", { name: "Assembly line" });
  const implementation = page.getByRole("article", { name: "Implementation" });
  await expect(implementation.getByText("Sent back to")).toBeVisible();
  const line = implementation.getByRole("button", {
    name: "Implementation sent back to Spec: 2 in the last 7 days",
  });
  await expect(line).toBeVisible();
  const layout = await region.evaluate((element) => {
    const view = element.ownerDocument.defaultView;
    const list = element.querySelector("ol");
    if (!view || !list) throw new Error("line layout is missing");
    return {
      overflowX: view.getComputedStyle(element).overflowX,
      wrap: view.getComputedStyle(list).flexWrap,
    };
  });
  expect(layout.overflowX).toBe("auto");
  expect(layout.wrap).toBe("nowrap");
  await line.click();
  await expect(
    page.getByRole("dialog", {
      name: "Sent back from Implementation to Spec",
    }),
  ).toBeVisible();
});
