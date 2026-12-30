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
  await expect(page.getByRole("heading", { name: "Line" })).toBeVisible();
  await expect(page).toHaveURL(/\/line$/);
  await expect(page).toHaveTitle("Line · Assemble");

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

test("shows the Assemble version on signed-in pages", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await expect(page.getByText("Assemble v0.1.5")).toBeVisible();
});

test("places the version at the bottom of the sidebar on a wide screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();

  const settings = page.getByRole("link", { name: "Settings" });
  const label = page.getByText("Assemble v0.1.5");
  await expect(label).toBeVisible();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  const settingsBox = await settings.boundingBox();
  const labelBox = await label.boundingBox();
  if (!settingsBox || !labelBox) {
    throw new Error(
      "expected the settings link and version label to be visible",
    );
  }
  expect(labelBox.y).toBeGreaterThan(settingsBox.y + settingsBox.height);
  expect(labelBox.x).toBeLessThan(240);
});

test("places the version in the phone menu on a small screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto("/line");
  await page.getByRole("link", { name: "Sign in" }).click();

  await expect(page.getByRole("heading", { name: "Line" })).toBeVisible();
  await expect(page.getByText("Assemble v0.1.5")).toHaveCount(0);
  await page.getByRole("button", { name: "Menu" }).click();
  const menu = page.getByRole("dialog", { name: "Menu" });
  await expect(menu.getByRole("link", { name: "Settings" })).toBeVisible();
  const label = menu.getByText("v0.1.5");
  await expect(label).toBeVisible();
  await expect(menu.getByText("Assemble v0.1.5")).toHaveCount(0);

  const settingsBox = await menu
    .getByRole("link", { name: "Settings" })
    .boundingBox();
  const labelBox = await label.boundingBox();
  if (!settingsBox || !labelBox) {
    throw new Error(
      "expected the settings link and version label to be visible",
    );
  }
  expect(labelBox.y).toBeGreaterThan(settingsBox.y);
});
