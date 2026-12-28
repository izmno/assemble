import { expect, type Page, test } from "@playwright/test";

const specId = "33333333-3333-4333-8333-333333333333";
const implId = "44444444-4444-4444-8444-444444444444";

function station(id: string, name: string, position: number) {
  return {
    id,
    name,
    artifact: name,
    position,
    createdAt: "2026-01-15T09:00:00.000Z",
  };
}

async function signIn(page: Page) {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
}

async function seedStations(page: Page, rows: ReturnType<typeof station>[]) {
  await page.evaluate((stations) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(stations));
  }, rows);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
}

async function addItems(
  page: Page,
  items: { title: string; stationId?: string }[],
) {
  for (const item of items) {
    await page.getByRole("button", { name: "Add item" }).click();
    const dialog = page.getByRole("dialog", { name: "Add item" });
    await dialog.getByLabel("Title").fill(item.title);
    if (item.stationId) {
      await dialog.getByLabel("Start at").selectOption(item.stationId);
    }
    await dialog.getByRole("button", { name: "Add item" }).click();
    await expect(dialog).toBeHidden();
  }
}

function column(page: Page, name: string) {
  return page.getByRole("region", { name });
}

function cardList(page: Page, name: string) {
  return column(page, name).locator("[data-slot='board-column-list']");
}

test("WEB-SCR-01 keeps the page still while a long column scrolls", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await signIn(page);
  await seedStations(page, [
    station(specId, "Spec", 1),
    station(implId, "Implementation", 2),
  ]);
  await addItems(page, [
    ...Array.from({ length: 5 }, (_, index) => ({
      title: `Spec item ${index + 1}`,
      stationId: specId,
    })),
    ...Array.from({ length: 29 }, (_, index) => ({
      title: `Implementation item ${index + 1}`,
      stationId: implId,
    })),
  ]);

  await expect(
    page.getByRole("heading", { name: "Implementation - 29" }),
  ).toBeVisible();
  const list = cardList(page, "Implementation - 29");
  await expect(list).toBeVisible();
  expect(await page.evaluate("window.scrollY")).toBe(0);

  await list.evaluate((node) => {
    node.scrollTop = 240;
  });
  await expect
    .poll(async () => list.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(100);
  expect(await page.evaluate("window.scrollY")).toBe(0);
  await expect(page.getByRole("navigation", { name: "Primary" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: /Ada Lovelace account menu/ }),
  ).toBeVisible();
  await expect(
    page.getByRole("searchbox", { name: "Search items" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Implementation - 29" }),
  ).toBeVisible();
  expect(
    await cardList(page, "Spec - 5").evaluate((node) => node.scrollTop),
  ).toBe(0);
});

test("WEB-SCR-02 uses 320px columns and page scroll on a short wide screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 480 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(
    page,
    Array.from({ length: 8 }, (_, index) => ({
      title: `Short screen item ${index + 1}`,
      stationId: implId,
    })),
  );

  const columnBox = await column(page, "Implementation - 8").boundingBox();
  if (!columnBox) throw new Error("missing column");
  expect(columnBox.height).toBeGreaterThanOrEqual(318);
  expect(columnBox.height).toBeLessThanOrEqual(322);

  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  await expect
    .poll(async () => page.evaluate("window.scrollY"))
    .toBeGreaterThan(0);
});

test("WEB-SCR-03 scrolls the page, then the column, on a narrow screen", async ({
  page,
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(
    page,
    Array.from({ length: 16 }, (_, index) => ({
      title: `Phone item ${index + 1}`,
      stationId: implId,
    })),
  );

  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  await expect
    .poll(async () => page.evaluate("window.scrollY"))
    .toBeGreaterThan(0);
  await expect(
    page.getByRole("heading", { name: "Implementation - 16" }),
  ).toBeVisible();

  const list = cardList(page, "Implementation - 16");
  const metrics = await list.evaluate((node) => ({
    scrollHeight: node.scrollHeight,
    clientHeight: node.clientHeight,
  }));
  expect(metrics.scrollHeight).toBeGreaterThan(metrics.clientHeight);
  await list.evaluate((node) => {
    node.scrollTop = 180;
  });
  await expect
    .poll(async () => list.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(80);
});

test("WEB-SCR-04 shows a slim scroll bar on hover or keyboard focus", async ({
  page,
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 800 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(
    page,
    Array.from({ length: 16 }, (_, index) => ({
      title: `Hover item ${index + 1}`,
      stationId: implId,
    })),
  );

  const region = column(page, "Implementation - 16");
  const list = cardList(page, "Implementation - 16");
  await page.mouse.move(0, 0);
  await page.getByRole("heading", { name: "Board" }).hover();
  expect(
    await list.evaluate((node) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      return view.getComputedStyle(node).scrollbarWidth;
    }),
  ).toBe("none");

  await region.hover();
  expect(
    await list.evaluate((node) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      return view.getComputedStyle(node).scrollbarWidth;
    }),
  ).toBe("thin");
  const thumb = await list.evaluate((node) => {
    const view = node.ownerDocument.defaultView;
    if (!view) throw new Error("missing view");
    return view.getComputedStyle(node, "::-webkit-scrollbar").width;
  });
  expect(["6px", "thin", ""]).toContain(thumb);

  await page.mouse.move(0, 0);
  await region.getByRole("link").first().focus();
  expect(
    await list.evaluate((node) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      return view.getComputedStyle(node).scrollbarWidth;
    }),
  ).toBe("thin");
});

test("WEB-SCR-05 WEB-SCR-06 show edge fades only when more cards remain", async ({
  page,
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 800 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(
    page,
    Array.from({ length: 20 }, (_, index) => ({
      title: `Fade item ${index + 1}`,
      stationId: implId,
    })),
  );

  const region = column(page, "Implementation - 20");
  const list = cardList(page, "Implementation - 20");
  const top = region.locator("[data-slot='column-fade-top']");
  const bottom = region.locator("[data-slot='column-fade-bottom']");

  await expect(top).toHaveAttribute("data-visible", "false");
  await expect(bottom).toHaveAttribute("data-visible", "true");

  await list.evaluate((node) => {
    node.scrollTop = 120;
  });
  await expect(top).toHaveAttribute("data-visible", "true");
  await expect(bottom).toHaveAttribute("data-visible", "true");
  const heading = region.getByRole("heading", { level: 2 });
  const headingBox = await heading.boundingBox();
  const fadeBox = await top.boundingBox();
  if (!headingBox || !fadeBox) throw new Error("missing fade box");
  expect(fadeBox.y).toBeGreaterThanOrEqual(
    headingBox.y + headingBox.height - 1,
  );

  await list.evaluate((node) => {
    node.scrollTop = node.scrollHeight;
  });
  await expect(top).toHaveAttribute("data-visible", "true");
  await expect(bottom).toHaveAttribute("data-visible", "false");
});

test("WEB-SCR-07 keeps cards 280px wide", async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 800 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(
    page,
    Array.from({ length: 20 }, (_, index) => ({
      title: `Width item ${index + 1}`,
      stationId: implId,
    })),
  );

  const region = column(page, "Implementation - 20");
  const columnBox = await region.boundingBox();
  if (!columnBox) throw new Error("missing column");
  expect(Math.round(columnBox.width)).toBe(304);
  for (const card of await region.getByRole("link").all()) {
    const box = await card.boundingBox();
    if (!box) throw new Error("missing card");
    expect(Math.round(box.width)).toBe(280);
  }
});

test("WEB-SCR-08 keeps scrolling and fades on an empty line in the dark theme", async ({
  page,
}) => {
  test.setTimeout(90_000);
  await page.emulateMedia({ colorScheme: "dark" });
  await page.setViewportSize({ width: 1280, height: 800 });
  await signIn(page);
  await addItems(
    page,
    Array.from({ length: 16 }, (_, index) => ({
      title: `Inbox item ${index + 1}`,
    })),
  );

  await expect(page.locator("html")).toHaveClass(/dark/);
  await expect(page.getByRole("heading", { name: "Inbox - 16" })).toBeVisible();
  const list = cardList(page, "Inbox - 16");
  await list.evaluate((node) => {
    node.scrollTop = 160;
  });
  await expect
    .poll(async () => list.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(80);
  expect(await page.evaluate("window.scrollY")).toBe(0);
  await expect(
    column(page, "Inbox - 16").locator("[data-slot='column-fade-top']"),
  ).toHaveAttribute("data-visible", "true");
  const fadeColor = await column(page, "Inbox - 16")
    .locator("[data-slot='column-fade-top']")
    .evaluate((node) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      return view.getComputedStyle(node).backgroundImage;
    });
  expect(fadeColor).not.toBe("none");
});

test("WEB-SCR-09 leaves filters and other pages scrolling as before", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await signIn(page);
  await seedStations(page, [station(implId, "Implementation", 1)]);
  await addItems(page, [
    { title: "Rate-limit login", stationId: implId },
    { title: "Dark mode for the board", stationId: implId },
  ]);

  const cards = column(page, "Implementation - 2").getByRole("link");
  await expect(cards.nth(0)).toContainText("Dark mode for the board");
  await expect(cards.nth(1)).toContainText("Rate-limit login");
  await page
    .getByRole("searchbox", { name: "Search items" })
    .fill("Rate-limit");
  await expect(
    page.getByRole("heading", { name: "Implementation - 1" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: /Rate-limit login/ }),
  ).toBeVisible();

  await page.getByRole("link", { name: "Items" }).click();
  await expect(page.getByRole("heading", { name: "Items" })).toBeVisible();
  expect(
    await page.evaluate("getComputedStyle(document.documentElement).overflow"),
  ).not.toBe("hidden");

  await page.getByRole("link", { name: "Line" }).click();
  await expect(page.getByRole("heading", { name: "Line" })).toBeVisible();
  expect(
    await page.evaluate("getComputedStyle(document.documentElement).overflow"),
  ).not.toBe("hidden");
});
