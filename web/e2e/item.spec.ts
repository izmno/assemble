import { expect, test } from "@playwright/test";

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
  await expect(
    page.getByText("Too many tries on the login form."),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "https://example.com/x" }),
  ).toHaveAttribute("href", "https://example.com/x");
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
