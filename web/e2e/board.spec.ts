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
  await page.getByRole("button", { name: /Rate-limit login/ }).click();
  const detail = page.getByRole("dialog", { name: "Rate-limit login" });
  await expect(
    detail.getByText("Too many tries on the login form."),
  ).toBeVisible();
  await expect(
    detail.getByRole("link", { name: "https://example.com/x" }),
  ).toHaveAttribute("href", "https://example.com/x");
  await expect(
    detail.getByRole("button", { name: /edit|move|delete/i }),
  ).toHaveCount(0);
});
