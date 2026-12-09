import { expect, test } from "@playwright/test";

test("signs in, edits the display name, and logs out", async ({ page }) => {
  await page.goto("/");

  const signIn = page.getByRole("link", { name: "Sign in" });
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(signIn).toHaveAttribute("href", /\/auth\/login\?redirect=/);

  await signIn.click();
  await expect(page.getByRole("navigation", { name: "Primary" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: /Ada Lovelace account menu/ }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "The line is quiet" }),
  ).toBeVisible();

  await page.getByRole("link", { name: "Settings" }).click();
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();
  await page.getByLabel("Display name").fill("Grace Hopper");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Display name updated")).toBeVisible();
  await expect(
    page.getByRole("button", { name: /Grace Hopper account menu/ }),
  ).toBeVisible();

  await page.getByRole("button", { name: /Grace Hopper account menu/ }).click();
  await page.getByRole("menuitem", { name: "Log out" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});
