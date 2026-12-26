import { expect, test } from "@playwright/test";

test("opens Details beside the conversation and keeps the address", async ({
  page,
}) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const dialog = page.getByRole("dialog", { name: "Add item" });
  await dialog.getByLabel("Title").fill("Rate-limit login");
  await dialog.getByLabel("Description").fill("Too many tries.");
  await dialog.getByLabel("Source link").fill("https://www.example.com/x");
  await dialog.getByRole("button", { name: "Add item" }).click();
  await expect(dialog).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page.getByRole("tab", { name: "Conversation" })).toBeVisible();
  await expect(page.getByText("Too many tries.")).toBeHidden();

  await page.getByRole("tab", { name: "Details" }).click();
  await expect(page).toHaveURL(/tab=details/);
  await expect(page.getByText("Too many tries.")).toBeVisible();
  await expect(page.getByRole("link", { name: "example.com" })).toHaveAttribute(
    "href",
    "https://www.example.com/x",
  );
  await expect(page.getByRole("region", { name: "Facts" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Link item" })).toBeVisible();

  await page.getByRole("tab", { name: "Conversation" }).click();
  await expect(page).not.toHaveURL(/tab=details/);
});
