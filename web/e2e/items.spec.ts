import { expect, type Page, test } from "@playwright/test";

async function addItem(page: Page, title: string) {
  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await dialog.getByLabel("Title").fill(title);
  await dialog.getByRole("button", { name: "Add item" }).click();
  await expect(dialog).toBeHidden();
}

test("searches items on the Board and the Items page", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  await addItem(page, "Inbox flow");
  await addItem(page, "Edit");
  await expect(page.getByRole("heading", { name: "Inbox - 2" })).toBeVisible();

  await page.getByRole("searchbox", { name: "Search items" }).fill("flow");
  await expect(page.getByRole("heading", { name: "Inbox - 1" })).toBeVisible();
  await expect(page.getByRole("link", { name: /Inbox flow/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /Edit/ })).toHaveCount(0);
  await expect(page).toHaveURL(/q=flow/);

  await page
    .getByRole("navigation", { name: "Primary" })
    .getByRole("link", { name: "Items" })
    .click();
  await expect(page.getByRole("heading", { name: "Items" })).toBeVisible();
  const rows = page.getByRole("table").getByRole("row");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(1)).toContainText("Edit");

  await page.getByRole("searchbox", { name: "Search items" }).fill("flow");
  await expect(page).toHaveURL(/\/items\?q=flow/);
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(1)).toContainText("Inbox flow");

  await page.getByRole("searchbox", { name: "Search items" }).fill("zzz");
  await expect(page.getByText("No items match")).toBeVisible();
});
