import { expect, type Page, test } from "@playwright/test";

async function addStation(
  page: Page,
  name: string,
  artifact: string,
  first = false,
) {
  await page
    .getByRole("button", {
      name: first ? "Add your first station" : "Add station",
      exact: !first,
    })
    .click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill(name);
  await add.getByLabel("Artifact").fill(artifact);
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();
}

async function settleLayout(page: Page) {
  await page.evaluate("document.fonts.ready");
  await page.waitForFunction(
    "document.getAnimations().every((animation) => animation.playState === 'finished' || animation.playState === 'idle' || animation.playState === 'paused')",
  );
  await page.evaluate(
    "new Promise((resolve) => { requestAnimationFrame(() => { requestAnimationFrame(() => resolve()); }); })",
  );
}

async function readPartPositions(page: Page, station: string) {
  const positions = (await page.evaluate(`(() => {
    const stationName = ${JSON.stringify(station)};
    const article = Array.from(document.querySelectorAll("article")).find((node) => {
      const labelledBy = node.getAttribute("aria-labelledby");
      const title = labelledBy
        ? document.getElementById(labelledBy)?.textContent?.trim()
        : node.getAttribute("aria-label");
      return title === stationName;
    });
    if (!article) throw new Error("missing station " + stationName);
    return ["TAKES", "WORKER", "MAKES", "REVIEWED BY"].map((label) => {
      const heading = Array.from(article.querySelectorAll("h3")).find(
        (node) => node.textContent?.trim() === label,
      );
      if (!heading) throw new Error(label + " is missing on " + stationName);
      const rect = heading.getBoundingClientRect();
      return {
        x: rect.x + window.scrollX,
        y: rect.y + window.scrollY,
      };
    });
  })()`)) as { x: number; y: number }[];
  const takes = positions[0];
  const worker = positions[1];
  const makes = positions[2];
  const reviewed = positions[3];
  if (!takes || !worker || !makes || !reviewed) {
    throw new Error(`missing part positions on ${station}`);
  }
  return { takes, worker, makes, reviewed };
}

test("WEB-ROW-11 stacks the four parts on a phone and places them in columns on desktop", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await addStation(page, "Proposal", "Change proposal", true);
  await addStation(page, "Spec", "Spec document");

  await page.setViewportSize({ width: 1280, height: 800 });
  await settleLayout(page);
  await expect(async () => {
    const { takes, worker, makes, reviewed } = await readPartPositions(
      page,
      "Proposal",
    );
    expect(Math.abs(takes.y - worker.y)).toBeLessThan(8);
    expect(Math.abs(worker.y - makes.y)).toBeLessThan(8);
    expect(Math.abs(makes.y - reviewed.y)).toBeLessThan(8);
    expect(takes.x).toBeLessThan(worker.x);
    expect(worker.x).toBeLessThan(makes.x);
    expect(makes.x).toBeLessThan(reviewed.x);
  }).toPass();

  await page.setViewportSize({ width: 375, height: 800 });
  await settleLayout(page);
  await expect(async () => {
    const { takes, worker, makes, reviewed } = await readPartPositions(
      page,
      "Proposal",
    );
    expect(worker.y).toBeGreaterThan(takes.y);
    expect(makes.y).toBeGreaterThan(worker.y);
    expect(reviewed.y).toBeGreaterThan(makes.y);
    expect(Math.abs(takes.x - worker.x)).toBeLessThan(8);
  }).toPass();
  const overflow = await page
    .getByRole("region", { name: "Assembly line" })
    .evaluate((element) => {
      const root = element.ownerDocument.documentElement;
      return root.scrollWidth > root.clientWidth;
    });
  expect(overflow).toBe(false);
});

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

test("WEB-CFG-01 WEB-CFG-02 WEB-CFG-04 configures a station from its card", async ({
  page,
}) => {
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
  await expect(page).toHaveURL(/\/line\/.+/);
  await expect(
    page.getByRole("dialog", { name: "Configure: Proposal" }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("heading", { level: 1, name: "Proposal" }),
  ).toBeVisible();
  const crumb = page.getByRole("navigation", { name: "Breadcrumb" });
  await expect(crumb).toContainText("Line / Proposal");
  await expect(crumb.getByRole("link", { name: "Line" })).toHaveAttribute(
    "href",
    "/line",
  );
  const output = page.getByRole("region", { name: "2 Output" });
  const guidelines = output.getByLabel("Guidelines");
  await expect(guidelines).toHaveAttribute(
    "placeholder",
    "Describe how this artifact must be written",
  );
  await guidelines.fill("A proposal has a goal");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Configuration saved")).toBeVisible();
  await expect(page.getByText(/Last saved/)).toBeVisible();
  await crumb.getByRole("link", { name: "Line" }).click();
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();
  await expect(
    page.getByRole("article", { name: "Proposal" }),
  ).not.toContainText("A proposal has a goal");
});

test("WEB-CFG-08 WEB-CFG-09 loads an earlier revision from history", async ({
  page,
}) => {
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
  await expect(
    page.getByRole("heading", { level: 1, name: "Proposal" }),
  ).toBeVisible();
  const guidelines = page
    .getByRole("region", { name: "2 Output" })
    .getByLabel("Guidelines");
  await guidelines.fill("First");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("button", { name: "Save" })).toBeDisabled();
  await page.mouse.move(0, 0);
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);
  await guidelines.fill("Second");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("button", { name: "Save" })).toBeDisabled();
  await page.mouse.move(0, 0);
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);

  await page.getByRole("tab", { name: "History" }).click();
  const list = page.getByRole("list", { name: "Configuration revisions" });
  const rows = list.getByRole("listitem");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("r2");
  await expect(rows.nth(1)).toContainText("r1");
  await expect(rows.nth(1)).toContainText("(first)");
  await expect(rows.nth(0)).toContainText("Output guidelines");
  await page.getByRole("button", { name: "View revision 1" }).click();
  await expect(
    page.getByRole("heading", { name: "Output guidelines" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Load into form" }).click();
  await expect(page.getByRole("tab", { name: "Settings" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(
    page.getByRole("region", { name: "2 Output" }).getByLabel("Guidelines"),
  ).toHaveValue("First");
  await expect(page.getByRole("button", { name: "Save" })).toBeEnabled();
});

test("WEB-CFG-03 stacks Worker, Output, and Review on a phone and places them side by side on desktop", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("button", { name: "Configure" }).click();
  await expect(
    page.getByRole("heading", { level: 1, name: "Proposal" }),
  ).toBeVisible();

  await page.setViewportSize({ width: 1280, height: 800 });
  const desktopWorker = await page
    .getByRole("heading", { name: "1 Worker" })
    .boundingBox();
  const desktopOutput = await page
    .getByRole("heading", { name: "2 Output" })
    .boundingBox();
  const desktopReview = await page
    .getByRole("heading", { name: "3 Review" })
    .boundingBox();
  if (!desktopWorker || !desktopOutput || !desktopReview) {
    throw new Error("station sections are missing on desktop");
  }
  expect(Math.abs(desktopWorker.y - desktopOutput.y)).toBeLessThan(8);
  expect(Math.abs(desktopOutput.y - desktopReview.y)).toBeLessThan(8);
  expect(desktopWorker.x).toBeLessThan(desktopOutput.x);
  expect(desktopOutput.x).toBeLessThan(desktopReview.x);

  await page.setViewportSize({ width: 375, height: 800 });
  const phoneWorker = await page
    .getByRole("heading", { name: "1 Worker" })
    .boundingBox();
  const phoneOutput = await page
    .getByRole("heading", { name: "2 Output" })
    .boundingBox();
  const phoneReview = await page
    .getByRole("heading", { name: "3 Review" })
    .boundingBox();
  if (!phoneWorker || !phoneOutput || !phoneReview) {
    throw new Error("station sections are missing on a phone");
  }
  expect(phoneOutput.y).toBeGreaterThan(phoneWorker.y);
  expect(phoneReview.y).toBeGreaterThan(phoneOutput.y);
  expect(Math.abs(phoneWorker.x - phoneOutput.x)).toBeLessThan(8);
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
  await page.getByRole("menuitem", { name: "Move down" }).click();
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
  await expect(
    page.getByRole("heading", { level: 1, name: "Spec" }),
  ).toBeVisible();
  await page.getByRole("checkbox", { name: "Inspect this artifact" }).check();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Configuration saved")).toBeVisible();
  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Line" })
    .click();
  await expect(page.getByRole("article", { name: "Spec" })).toBeVisible();

  await expect(
    page.getByRole("link", { name: "0 building at Input" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "0 building at Spec" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "0 inspecting at Spec" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "0 to review at Spec" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "0 inspecting at Input" }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("link", { name: /changes requested/ }),
  ).toHaveCount(0);

  await page.getByRole("link", { name: "0 building at Spec" }).click();
  await expect(page.getByText("Showing Spec")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Spec - 0" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Input - 0" })).toHaveCount(0);
  await page.getByRole("link", { name: "Show all stations" }).click();
  await expect(page.getByText("Showing Spec")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Input - 0" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Spec - 0" })).toBeVisible();
});

test("WEB-ROW-01 stacks twenty stations vertically in a narrow window", async ({
  page,
}) => {
  await page.setViewportSize({ width: 600, height: 800 });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("button", { name: "Menu" })).toBeVisible();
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
  await page.reload();

  const region = page.getByRole("region", { name: "Assembly line" });
  await expect(region.getByRole("article")).toHaveCount(20);
  const first = page.getByRole("article", { name: "Station 1", exact: true });
  const second = page.getByRole("article", { name: "Station 2", exact: true });
  const firstBox = await first.boundingBox();
  const secondBox = await second.boundingBox();
  expect(firstBox && secondBox && secondBox.y > firstBox.y).toBe(true);
  const overflow = await region.evaluate((element) => {
    const root = element.ownerDocument.documentElement;
    return root.scrollWidth > root.clientWidth;
  });
  expect(overflow).toBe(false);
  await page
    .getByRole("article", { name: "Station 20", exact: true })
    .scrollIntoViewIfNeeded();
  await expect(
    page.getByRole("article", { name: "Station 20", exact: true }),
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
  await page.reload();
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
  await page.reload();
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

test("WEB-INB-01 WEB-INB-02 shows the Inbox row on the Line", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  const emptyInbox = page.getByRole("region", { name: "Inbox" });
  await expect(
    emptyInbox.getByRole("heading", { name: "Inbox" }),
  ).toBeVisible();
  await expect(emptyInbox.getByText("0 waiting")).toBeVisible();
  await expect(emptyInbox.getByText(/takes these/)).toHaveCount(0);
  await expect(
    emptyInbox.getByRole("link", { name: "Open Inbox" }),
  ).toHaveAttribute("href", "/board?stationId=inbox&project=all");
  await expect(
    page.getByRole("button", { name: "Add your first station" }),
  ).toBeVisible();

  await addStation(page, "Proposal", "Change proposal", true);
  const inbox = page.getByRole("region", { name: "Inbox" });
  await expect(inbox.getByText("0 waiting")).toBeVisible();
  await expect(inbox.getByText("Proposal takes these.")).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Add station at position 1" }),
  ).toHaveCount(0);
  const proposal = page.getByRole("article", { name: "Proposal" });
  const inboxBox = await inbox.boundingBox();
  const stationBox = await proposal.boundingBox();
  expect(inboxBox && stationBox && inboxBox.y < stationBox.y).toBe(true);

  await inbox.getByRole("link", { name: "Open Inbox" }).click();
  await expect(page).toHaveURL(/\/board\?stationId=inbox/);
  await expect(page.getByText("Showing Inbox")).toBeVisible();
});

test("WEB-INB-04 WEB-INB-05 WEB-INB-06 shows people at work on the Line", async ({
  page,
}) => {
  await page.addInitScript(() => {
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
        return Response.json({
          inbox: { waiting: 0 },
          stations: [
            {
              stationId: "11111111-1111-4111-8111-111111111111",
              counts: {
                in_progress: 0,
                changes_requested: 0,
                inspecting: 0,
                awaiting_review: 0,
                done: 0,
              },
              working: [
                {
                  itemId: "item-12",
                  itemNumber: 12,
                  by: "Ada",
                  role: "builder",
                  expiresAt: "2099-01-01T00:00:00.000Z",
                },
                {
                  itemId: "item-15",
                  itemNumber: 15,
                  by: "",
                  role: "inspector",
                  expiresAt: "2099-01-01T00:00:00.000Z",
                },
              ],
            },
          ],
          sendBacks: [],
        });
      }
      return original(input, init);
    };
  });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.evaluate(() => {
    sessionStorage.setItem(
      "assemble.mock.stations",
      JSON.stringify([
        {
          id: "11111111-1111-4111-8111-111111111111",
          name: "Proposal",
          artifact: "Change proposal",
          position: 1,
          createdAt: "2026-01-15T09:00:00.000Z",
        },
      ]),
    );
  });
  await page.reload();

  const proposal = page.getByRole("article", { name: "Proposal" });
  await expect(
    proposal.getByRole("link", { name: "Ada on #12" }),
  ).toBeVisible();
  await expect(
    proposal.getByRole("link", { name: "Ada on #12" }),
  ).toHaveAttribute("href", "/items/item-12");
  await expect(
    proposal.getByRole("link", { name: "Someone on #15" }),
  ).toBeVisible();
  await expect(
    proposal.getByRole("heading", { name: "WORKER" }).locator(".."),
  ).toContainText("Ada on #12");
  await expect(
    proposal.getByRole("heading", { name: "REVIEWED BY" }).locator(".."),
  ).toContainText("Someone on #15");
  await expect(
    proposal.getByRole("heading", { name: "WORKER" }).locator(".."),
  ).not.toContainText("Someone on #15");
});

test("WEB-INB-03 keeps the Inbox row when counts fail", async ({ page }) => {
  await stubLineSendBacks(page, { fail: true });
  await openLineWithStations(page);
  const inbox = page.getByRole("region", { name: "Inbox" });
  await expect(inbox.getByRole("heading", { name: "Inbox" })).toBeVisible();
  await expect(inbox.getByRole("link", { name: "Open Inbox" })).toBeVisible();
  await expect(inbox.getByText("Proposal takes these.")).toBeVisible();
  await expect(inbox.getByText(/waiting/)).toHaveCount(0);
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load the counts.",
  );
  await expect(page.getByRole("button", { name: "Retry" })).toBeVisible();
});

test("WEB-STN-01 WEB-STN-04 WEB-STN-07 WEB-STN-08 WEB-STN-09 edits artifact name and WIP limit on the station page", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByLabel("WIP limit").fill("3");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Actions for Proposal" }).click();
  await page.getByRole("menuitem", { name: "Edit" }).click();
  const edit = page.getByRole("dialog", { name: "Edit station" });
  await expect(edit.getByLabel("Name")).toHaveValue("Proposal");
  await expect(edit.getByLabel("Artifact")).toHaveValue("proposal");
  await expect(edit.getByLabel("Position")).toHaveValue("1");
  await expect(edit.getByLabel("WIP limit")).toHaveValue("3");
  await edit.getByRole("button", { name: "Cancel" }).click();
  await expect(edit).toBeHidden();

  await page.getByRole("button", { name: "Configure" }).click();
  await expect(
    page.getByRole("heading", { level: 1, name: "Proposal" }),
  ).toBeVisible();
  const worker = page.getByRole("region", { name: "1 Worker" });
  const output = page.getByRole("region", { name: "2 Output" });
  await expect(
    worker.getByLabel("Items at the same time (WIP limit)"),
  ).toHaveValue("3");
  await expect(output.getByLabel("Artifact name")).toHaveValue("proposal");
  await expect(output.getByText("Makes: proposal")).toHaveCount(0);

  await output.getByLabel("Artifact name").fill("proposal page");
  await worker.getByLabel("Items at the same time (WIP limit)").fill("0");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(
    worker.getByText("Use a whole number from 1 to 99, or leave it empty."),
  ).toBeVisible();
  await expect(
    worker.getByLabel("Items at the same time (WIP limit)"),
  ).toHaveAttribute("aria-invalid", "true");

  await worker.getByLabel("Items at the same time (WIP limit)").fill("5");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Station saved")).toBeVisible();
  await expect(page.getByText("Not saved yet")).toBeVisible();
  await expect(page.getByRole("button", { name: "Save" })).toBeDisabled();

  await page.getByRole("tab", { name: "History" }).click();
  await expect(
    page.getByText("Artifact name and WIP limit are not in the history."),
  ).toBeVisible();
  await page.getByRole("tab", { name: "Settings" }).click();
  await expect(output.getByLabel("Artifact name")).toHaveValue("proposal page");
  await expect(
    worker.getByLabel("Items at the same time (WIP limit)"),
  ).toHaveValue("5");

  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Line" })
    .click();
  await expect(page.getByRole("article", { name: "Proposal" })).toContainText(
    "proposal page",
  );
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

  const implementation = page.getByRole("article", { name: "Implementation" });
  await expect(implementation.getByText("Sent back to")).toBeVisible();
  const line = implementation.getByRole("button", {
    name: "Implementation sent back to Spec: 2 in the last 7 days",
  });
  await expect(line).toBeVisible();
  const overflow = await implementation.evaluate((element) => {
    const root = element.ownerDocument.documentElement;
    return root.scrollWidth > root.clientWidth;
  });
  expect(overflow).toBe(false);
  await line.click();
  await expect(
    page.getByRole("dialog", {
      name: "Sent back from Implementation to Spec",
    }),
  ).toBeVisible();
});

test("WEB-LNE-01 WEB-LNE-02 WEB-LNE-03 adds a line from the actions menu", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await expect(
    page.getByRole("button", { name: "Line actions" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a line" });
  await expect(
    dialog.getByText("Choose this line for a project to send its items here."),
  ).toBeVisible();
  await dialog.getByLabel("Name").fill("Groundwork line");
  await dialog.getByRole("button", { name: "Add line" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText(/No stations yet/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    "Groundwork line",
  );
});

test("WEB-LNE-07 renames the chosen line", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await addStation(page, "Proposal", "Change proposal", true);
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const add = page.getByRole("dialog", { name: "Add a line" });
  await add.getByLabel("Name").fill("Groundwork line");
  await add.getByRole("button", { name: "Add line" }).click();
  await expect(add).toBeHidden();
  await page.getByRole("button", { name: "Lines" }).click();
  await page.getByRole("menuitemradio", { name: "Main line" }).click();
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();

  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Rename this line" }).click();
  const rename = page.getByRole("dialog", { name: "Rename this line" });
  await expect(rename.getByLabel("Name")).toHaveValue("Main line");
  await rename.getByLabel("Name").fill("Software line");
  await rename.getByRole("button", { name: "Save" }).click();
  await expect(rename).toBeHidden();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    "Software line",
  );
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();
});

test("WEB-LNE-02 wraps a long line name on a phone", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a line" });
  const longName = "n".repeat(64);
  await dialog.getByLabel("Name").fill(longName);
  await dialog.getByRole("button", { name: "Add line" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    longName,
  );
  await page.getByRole("button", { name: "Lines" }).click();
  await expect(
    page.getByRole("menuitemradio", { name: longName }),
  ).toBeVisible();
  await settleLayout(page);
  const overflow = await page.evaluate(
    "document.documentElement.scrollWidth > document.documentElement.clientWidth",
  );
  expect(overflow).toBe(false);
  const menuOverflow = await page.getByRole("menu").evaluate((menu) => {
    const root = menu.ownerDocument.documentElement;
    return (
      menu.scrollWidth > menu.clientWidth || root.scrollWidth > root.clientWidth
    );
  });
  expect(menuOverflow).toBe(false);
});

test("WEB-CPY-01 WEB-CPY-02 copies a line from the add dialog", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await addStation(page, "Proposal", "Change proposal", true);
  await addStation(page, "Spec", "Spec document");
  await addStation(page, "Build", "Build notes");

  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a line" });
  await expect(
    dialog.getByRole("radio", { name: "No stations" }),
  ).toBeChecked();
  await expect(
    dialog.getByRole("combobox", { name: "Line to copy" }),
  ).toBeDisabled();
  await dialog.getByRole("radio", { name: "A copy of" }).check();
  await expect(
    dialog.getByRole("combobox", { name: "Line to copy" }),
  ).toBeEnabled();
  await expect(
    dialog.getByText(
      "3 stations with their settings and agents. Items are not copied.",
    ),
  ).toBeVisible();
  await dialog.getByLabel("Name").fill("Groundwork line");
  await dialog.getByRole("button", { name: "Add line" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    "Groundwork line",
  );
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();
  await expect(page.getByRole("article", { name: "Spec" })).toBeVisible();
  await expect(page.getByRole("article", { name: "Build" })).toBeVisible();
  await expect(
    page.getByText(
      "Proposal: 0 building, 0 changes requested, 0 awaiting review",
    ),
  ).toBeAttached();
});

test("WEB-CPY-03 keeps the add dialog open when a copy fails", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await addStation(page, "Proposal", "Change proposal", true);
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const first = page.getByRole("dialog", { name: "Add a line" });
  await first.getByLabel("Name").fill("Groundwork line");
  await first.getByRole("button", { name: "Add line" }).click();
  await expect(first).toBeHidden();

  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a line" });
  await dialog.getByLabel("Name").fill("Groundwork line");
  await dialog.getByRole("radio", { name: "A copy of" }).check();
  await dialog
    .getByRole("combobox", { name: "Line to copy" })
    .selectOption({ label: "Main line" });
  await dialog.getByRole("button", { name: "Add line" }).click();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("alert")).toHaveText(
    "A line with this name already exists.",
  );
  await expect(dialog.getByLabel("Name")).toHaveValue("Groundwork line");
  await expect(dialog.getByRole("radio", { name: "A copy of" })).toBeChecked();
  await expect(
    dialog.getByRole("combobox", { name: "Line to copy" }),
  ).toHaveValue(/.+/);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    "Groundwork line",
  );
  await page.getByRole("button", { name: "Lines" }).click();
  await expect(
    page.getByRole("menuitemradio", { name: "Main line" }),
  ).toBeVisible();
  await expect(
    page.getByRole("menuitemradio", { name: "Groundwork line" }),
  ).toBeVisible();
  await expect(page.getByRole("menuitemradio")).toHaveCount(2);
});

test("WEB-CPY-01 wraps a long copy source name on a phone", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const add = page.getByRole("dialog", { name: "Add a line" });
  const longName = "n".repeat(64);
  await add.getByLabel("Name").fill(longName);
  await add.getByRole("button", { name: "Add line" }).click();
  await expect(add).toBeHidden();

  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a line" });
  await dialog.getByRole("radio", { name: "A copy of" }).check();
  await dialog
    .getByRole("combobox", { name: "Line to copy" })
    .selectOption({ label: longName });
  await expect(
    dialog.getByText(
      "0 stations with their settings and agents. Items are not copied.",
    ),
  ).toBeVisible();
  await settleLayout(page);
  const overflow = await dialog.evaluate((node) => {
    const root = node.ownerDocument.documentElement;
    return (
      node.scrollWidth > node.clientWidth || root.scrollWidth > root.clientWidth
    );
  });
  expect(overflow).toBe(false);
});
