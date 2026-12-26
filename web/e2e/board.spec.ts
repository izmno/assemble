import { expect, test } from "@playwright/test";

test("adds a board item and opens its detail", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();

  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Inbox - 0" })).toBeVisible();
  await expect(
    page.getByText("No items yet. Add the first one."),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await expect(dialog.getByRole("button", { name: "Add item" })).toBeDisabled();
  await dialog.getByLabel("Title").fill("   ");
  await expect(dialog.getByRole("button", { name: "Add item" })).toBeDisabled();
  await dialog.getByLabel("Title").fill("Rate-limit login");
  await dialog
    .getByLabel("Description")
    .fill("Too many tries on the login form.");
  await dialog.getByLabel("Source link").fill("https://example.com/x");
  await dialog.getByRole("button", { name: "Add item" }).click();

  await expect(dialog).toBeHidden();
  await expect(page.getByRole("heading", { name: "Inbox - 1" })).toBeVisible();
  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page).toHaveURL(/\/items\//);
  await expect(
    page.getByRole("heading", { name: "Rate-limit login" }),
  ).toBeVisible();
  await page.getByRole("tab", { name: "Details" }).click();
  await expect(
    page.getByText("Too many tries on the login form."),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "example.com" })).toHaveAttribute(
    "href",
    "https://example.com/x",
  );
  await page.getByRole("button", { name: /Actions for / }).click();
  await expect(page.getByRole("menuitem", { name: "Edit" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: /^(move|delete)/i }),
  ).toHaveCount(0);
});

function station(id: string, name: string, position: number) {
  return {
    id,
    name,
    artifact: name,
    position,
    createdAt: "2026-01-15T09:00:00.000Z",
  };
}

test("shows a column for each station", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  const stations = [
    station("66666666-6666-4666-8666-666666666666", "Release", 6),
    station("22222222-2222-4222-8222-222222222222", "Proposed change", 2),
    station("44444444-4444-4444-8444-444444444444", "Implementation", 4),
    station("11111111-1111-4111-8111-111111111111", "Input", 1),
    station("55555555-5555-4555-8555-555555555555", "Review", 5),
    station("33333333-3333-4333-8333-333333333333", "Spec", 3),
  ];
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, stations);
  await page.reload();

  const columns = page.getByRole("region", { name: "Board columns" });
  await expect(columns.getByRole("heading", { level: 2 })).toHaveText([
    "Input - 0",
    "Proposed change - 0",
    "Spec - 0",
    "Implementation - 0",
    "Review - 0",
    "Release - 0",
  ]);
  expect(
    await columns.evaluate((node) => node.scrollWidth > node.clientWidth),
  ).toBe(true);

  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await dialog.getByLabel("Title").fill("Rate-limit login");
  await dialog
    .getByLabel("Description")
    .fill("Too many tries on the login form.");
  await dialog.getByRole("button", { name: "Add item" }).click();
  await expect(dialog).toBeHidden();

  await expect(columns.getByRole("heading", { level: 2 })).toHaveText([
    "Inbox - 1",
    "Input - 0",
    "Proposed change - 0",
    "Spec - 0",
    "Implementation - 0",
    "Review - 0",
    "Release - 0",
  ]);
  const inbox = page.getByRole("region", { name: "Inbox - 1" });
  const card = inbox.getByRole("link").first();
  await expect(card).toContainText("Rate-limit login");
  await expect(card.getByText("Inbox", { exact: true })).toBeVisible();
  await expect(card.getByText("In progress")).toHaveCount(0);

  await page
    .getByRole("group", { name: "Status" })
    .getByRole("button")
    .last()
    .focus();
  await page.keyboard.press("Tab");
  await expect(card).toBeFocused();
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/items\//);
  await expect(
    page.getByRole("heading", { name: "Rate-limit login" }),
  ).toBeVisible();
  await page.getByRole("tab", { name: "Details" }).click();
  await expect(
    page.getByText("Too many tries on the login form."),
  ).toBeVisible();
  await page.getByRole("button", { name: /Actions for / }).click();
  await expect(page.getByRole("menuitem", { name: "Edit" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: /^(move|delete)/i }),
  ).toHaveCount(0);
});
