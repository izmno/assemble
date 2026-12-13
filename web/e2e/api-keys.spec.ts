import { expect, test } from "@playwright/test";

test("creates an API key and deletes it", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Settings" }).click();
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();
  await expect(page.getByText("You have no API keys yet.")).toBeVisible();

  await page.getByRole("button", { name: "Create key" }).click();
  const create = page.getByRole("dialog", { name: "Create API key" });
  await create.getByLabel("Name").fill("ci-bot");
  await create.getByRole("button", { name: "Create key" }).click();

  const reveal = page.getByRole("dialog", { name: "Your new API key" });
  await expect(reveal.getByRole("note")).toBeVisible();
  const secret = (await reveal.locator("code").textContent())?.trim() ?? "";
  expect(secret.startsWith("asm_")).toBe(true);
  await expect(reveal.getByRole("button", { name: "Copy" })).toBeFocused();
  await reveal.getByRole("button", { name: "Done" }).click();
  await expect(reveal).toBeHidden();

  const row = page.getByRole("row").filter({ hasText: "ci-bot" });
  await expect(row).toContainText("Never");
  await expect(row).toContainText(`${secret.slice(0, 8)}...`);
  await expect(page.getByText(secret, { exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Create key" })).toBeFocused();

  await row.getByRole("button", { name: "Delete ci-bot" }).click();
  const confirm = page.getByRole("alertdialog", {
    name: 'Delete API key "ci-bot"?',
  });
  await confirm.getByRole("button", { name: "Delete key" }).click();
  await expect(page.getByText("API key deleted")).toBeVisible();
  await expect(page.getByText("You have no API keys yet.")).toBeVisible();
});
