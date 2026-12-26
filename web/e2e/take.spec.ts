import { expect, test } from "@playwright/test";

test("takes an inbox item at the first station", async ({ page }) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  const stations = [
    {
      id: "33333333-3333-4333-8333-333333333333",
      name: "Spec",
      artifact: "Spec",
      position: 2,
      createdAt: "2026-01-15T09:00:00.000Z",
    },
    {
      id: "22222222-2222-4222-8222-222222222222",
      name: "Change proposal",
      artifact: "Change proposal",
      position: 1,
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
  await expect(add.getByLabel("Start at")).toHaveValue("inbox");
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page).toHaveURL(/\/items\/[0-9a-f-]+$/);
  const take = page.getByRole("button", {
    name: "Write the Change proposal artifact",
  });
  await expect(take).toBeVisible();
  await take.focus();
  await expect(take).toBeFocused();
  await page.keyboard.press("Enter");

  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByLabel("Content").fill("draft");
  const url = page.url();
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await expect(page).toHaveURL(url);

  const header = page.locator("main header");
  await expect(
    header.getByText("Change proposal", { exact: true }),
  ).toBeVisible();
  await expect(header.getByText("Awaiting review")).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Request changes" }),
  ).toBeVisible();
});
