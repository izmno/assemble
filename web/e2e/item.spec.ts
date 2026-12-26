import { expect, type Page, test } from "@playwright/test";

test("opens an inbox item and returns to the board", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await dialog.getByLabel("Title").fill("Rate-limit login");
  await dialog
    .getByLabel("Description")
    .fill("Too many tries on the login form.");
  await dialog.getByLabel("Source link").fill("https://example.com/x");
  await dialog.getByRole("button", { name: "Add item" }).click();
  await expect(dialog).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page).toHaveURL(/\/items\/[0-9a-f-]+$/);
  await expect(
    page.getByRole("heading", { name: "Rate-limit login" }),
  ).toBeVisible();
  await expect(page).toHaveTitle(/#\d+ Rate-limit login · Assemble/);
  await page.getByRole("tab", { name: "Details" }).click();
  await expect(
    page.getByText("Too many tries on the login form."),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "example.com" })).toHaveAttribute(
    "href",
    "https://example.com/x",
  );
  await expect(page.getByText("Inbox", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Submit artifact" }),
  ).toBeDisabled();

  const back = page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Board" });
  await expect(back).toHaveText("Board");
  await back.click();
  await expect(page).toHaveURL(/\/board$/);
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  await expect(page).toHaveTitle("Board · Assemble");
});

async function openLongReviewItem(page: Page) {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  const stations = [
    {
      id: "22222222-2222-4222-8222-222222222222",
      name: "Change proposal",
      artifact: "Change proposal",
      position: 1,
      createdAt: "2026-01-15T09:00:00.000Z",
    },
    {
      id: "33333333-3333-4333-8333-333333333333",
      name: "Spec",
      artifact: "Spec",
      position: 2,
      createdAt: "2026-01-15T09:00:00.000Z",
    },
  ];
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, stations);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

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
    { length: 120 },
    (_, index) => `Paragraph ${index + 1} of the long review draft.`,
  ).join("\n\n");
  await submit.getByLabel("Content").fill(long);
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await expect(
    page.getByRole("button", { name: "Approve and move to Spec" }),
  ).toBeVisible();
}

test("keeps the title and Approve button in view on a wide screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await openLongReviewItem(page);
  const documentPane = page.locator("[data-slot='document-pane']");
  await documentPane.evaluate((node) => {
    node.scrollTop = node.scrollHeight;
  });
  await expect
    .poll(async () => documentPane.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(400);

  const title = page.getByRole("heading", { level: 1 });
  const approve = page.getByRole("button", {
    name: "Approve and move to Spec",
  });
  const titleBox = await title.boundingBox();
  const approveBox = await approve.boundingBox();
  if (!titleBox || !approveBox) throw new Error("missing bounding box");
  expect(titleBox.y).toBeGreaterThanOrEqual(0);
  expect(approveBox.y).toBeGreaterThanOrEqual(0);
  expect(titleBox.y + titleBox.height).toBeLessThanOrEqual(800);
  expect(approveBox.y + approveBox.height).toBeLessThanOrEqual(800);
});

test("keeps the decision buttons in the bottom bar on a narrow screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await openLongReviewItem(page);
  const approve = page.getByRole("button", {
    name: "Approve and move to Spec",
  });
  await expect(approve).toBeVisible();
  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  await expect
    .poll(async () => page.evaluate("window.scrollY"))
    .toBeGreaterThan(800);
  const approveBox = await approve.boundingBox();
  const viewport = page.viewportSize();
  if (!approveBox || !viewport) throw new Error("missing bounding box");
  expect(approveBox.y).toBeGreaterThanOrEqual(0);
  expect(approveBox.y + approveBox.height).toBeLessThanOrEqual(
    viewport.height + 1,
  );
});

test("edits an item title and description", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await dialog.getByLabel("Title").fill("Rate-limit login");
  await dialog.getByLabel("Description").fill("Too many tries.");
  await dialog.getByRole("button", { name: "Add item" }).click();
  await expect(dialog).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await page.getByRole("button", { name: /Actions for / }).click();
  await page.getByRole("menuitem", { name: "Edit" }).click();
  const editor = page.locator("form", { has: page.getByLabel("Title") });
  await expect(editor.getByRole("tab", { name: "Write" })).toBeVisible();
  await expect(editor.getByRole("tab", { name: "Preview" })).toBeVisible();
  await editor.getByLabel("Title").fill("B");
  await editor.getByLabel("Description").fill("Updated note.");
  await editor.getByRole("button", { name: "Save" }).click();

  await expect(
    page.getByRole("heading", { level: 1, name: "B" }),
  ).toBeVisible();
  await expect(page).toHaveTitle(/#\d+ B · Assemble/);
  await expect(page.getByText("Updated note.")).toBeVisible();
  await expect(page.getByText("Too many tries.")).toHaveCount(0);
  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Board" })
    .click();
  const inbox = page.getByRole("region", { name: "Inbox - 1" });
  await expect(
    inbox.getByRole("link", { name: /^(?:#\d+\s+)?B/ }),
  ).toBeVisible();
});
