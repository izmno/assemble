import { expect, type Page, test } from "@playwright/test";

async function signIn(page: Page) {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
}

async function openLongItem(page: Page) {
  await signIn(page);
  await page.evaluate(() => {
    sessionStorage.setItem(
      "assemble.mock.stations",
      JSON.stringify([
        {
          id: "22222222-2222-4222-8222-222222222222",
          name: "Change proposal",
          artifact: "Change proposal",
          position: 1,
          createdAt: "2026-01-15T09:00:00.000Z",
        },
      ]),
    );
  });
  await page.reload();
  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();
  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await page
    .getByRole("button", { name: "Write the Change proposal artifact" })
    .click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  const long = Array.from(
    { length: 80 },
    (_, index) => `Paragraph ${index + 1} of the long draft.`,
  ).join("\n\n");
  await submit.getByLabel("Content").fill(long);
  await submit.getByLabel("Note").fill("first pass");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await expect(page.getByRole("combobox", { name: "Version" })).toBeVisible();
}

function pane(page: Page, slot: "document-pane" | "side-pane") {
  return page.locator(`[data-slot='${slot}']`);
}

async function backgroundLightness(
  target: ReturnType<Page["locator"]>,
): Promise<number> {
  return target.evaluate((node) => {
    const view = node.ownerDocument.defaultView;
    if (!view) throw new Error("missing view");
    const color = view.getComputedStyle(node).backgroundColor;
    const canvas = node.ownerDocument.createElement("canvas");
    canvas.width = 1;
    canvas.height = 1;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("missing canvas");
    context.fillStyle = color;
    context.fillRect(0, 0, 1, 1);
    const pixel = context.getImageData(0, 0, 1, 1).data;
    const r = pixel[0] ?? 0;
    const g = pixel[1] ?? 0;
    const b = pixel[2] ?? 0;
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  });
}

test("PAN-01 PAN-02 PAN-03 fill and scroll the two panes on a wide screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await openLongItem(page);

  const documentPane = pane(page, "document-pane");
  const sidePane = pane(page, "side-pane");
  const documentBox = await documentPane.boundingBox();
  const sideBox = await sidePane.boundingBox();
  if (!documentBox || !sideBox) throw new Error("missing pane box");
  expect(documentBox.height).toBeGreaterThanOrEqual(400);
  expect(sideBox.height).toBeGreaterThanOrEqual(400);
  expect(sideBox.width).toBeGreaterThanOrEqual(340);
  const rowWidth = documentBox.width + sideBox.width;
  expect(sideBox.width).toBeGreaterThanOrEqual(Math.min(rowWidth / 3, 340) - 1);
  expect(Math.abs(sideBox.width - Math.max(rowWidth / 3, 340))).toBeLessThan(
    24,
  );

  const documentColor = await documentPane.evaluate((node) => {
    const view = node.ownerDocument.defaultView;
    if (!view) throw new Error("missing view");
    return view.getComputedStyle(node).backgroundColor;
  });
  const pageColor = await page.evaluate(
    "getComputedStyle(document.body).backgroundColor",
  );
  expect(documentColor).not.toBe(pageColor);

  await documentPane.evaluate((node) => {
    node.scrollTop = 240;
  });
  await expect
    .poll(async () => documentPane.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(100);
  expect(await sidePane.evaluate((node) => node.scrollTop)).toBe(0);
  expect(await page.evaluate("window.scrollY")).toBe(0);

  await sidePane.evaluate((node) => {
    node.scrollTop = 40;
  });
  expect(await documentPane.evaluate((node) => node.scrollTop)).toBeGreaterThan(
    100,
  );
});

test("PAN-02 keeps 400px panes and page scroll on a short wide screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 500 });
  await openLongItem(page);
  const documentPane = pane(page, "document-pane");
  const sidePane = pane(page, "side-pane");
  const documentBox = await documentPane.boundingBox();
  const sideBox = await sidePane.boundingBox();
  if (!documentBox || !sideBox) throw new Error("missing pane box");
  expect(documentBox.height).toBeGreaterThanOrEqual(395);
  expect(documentBox.height).toBeLessThanOrEqual(460);
  expect(sideBox.height).toBeGreaterThanOrEqual(395);
  expect(sideBox.height).toBeLessThanOrEqual(460);

  const documentScroll = await documentPane.evaluate((node) => ({
    scrollHeight: node.scrollHeight,
    clientHeight: node.clientHeight,
  }));
  expect(documentScroll.scrollHeight).toBeGreaterThan(
    documentScroll.clientHeight,
  );
  await documentPane.evaluate((node) => {
    node.scrollTop = 240;
  });
  await expect
    .poll(async () => documentPane.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(100);
  expect(await sidePane.evaluate((node) => node.scrollTop)).toBe(0);

  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  await expect
    .poll(async () => page.evaluate("window.scrollY"))
    .toBeGreaterThan(0);
});

test("PAN-04 stacks the panes and scrolls the page as one at 800px", async ({
  page,
}) => {
  await page.setViewportSize({ width: 800, height: 700 });
  await openLongItem(page);
  const documentBox = await pane(page, "document-pane").boundingBox();
  const sideBox = await pane(page, "side-pane").boundingBox();
  if (!documentBox || !sideBox) throw new Error("missing pane box");
  expect(sideBox.y).toBeGreaterThan(documentBox.y + documentBox.height - 1);
  expect(
    await pane(page, "document-pane").evaluate((node) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      return view.getComputedStyle(node).overflowY;
    }),
  ).not.toBe("auto");
  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  await expect
    .poll(async () => page.evaluate("window.scrollY"))
    .toBeGreaterThan(0);
});

test("PAN-05 through PAN-08 show the version row, submitter, note, and document menu", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await openLongItem(page);
  const row = page.locator("[data-slot='version-row']");
  await expect(row).toContainText("Change proposal");
  await expect(page.getByRole("combobox", { name: "Version" })).toHaveValue(
    "1",
  );
  await expect(
    page.getByRole("combobox", { name: "Version" }).locator("option"),
  ).toHaveText(["v1 current"]);
  const submitted = page.getByRole("button", { name: /Submitted / });
  await expect(submitted).toBeVisible();
  await submitted.hover();
  await expect(row).toContainText("Ada Lovelace");
  await expect(page.getByText('"first pass"')).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Submit new version" }),
  ).toHaveCount(0);
  await page.getByRole("button", { name: "Document actions" }).click();
  await expect(
    page.getByRole("menuitem", { name: "Submit new version" }),
  ).toBeVisible();
});

test("shows a lighter pane than the page background in the dark theme", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.setViewportSize({ width: 1280, height: 800 });
  await openLongItem(page);
  await expect(page.locator("html")).toHaveClass(/dark/);
  const paneLightness = await backgroundLightness(pane(page, "document-pane"));
  const pageLightness = await backgroundLightness(page.locator("body"));
  expect(paneLightness).toBeGreaterThan(pageLightness);
});
