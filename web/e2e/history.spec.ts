import { expect, test } from "@playwright/test";

test("shows a review decision in the item history", async ({ page }) => {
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
  await page.getByRole("tab", { name: "Details" }).click();
  const history = page.getByRole("list", { name: "History" });
  await expect(history.getByRole("listitem")).toHaveText([
    /Ada Lovelace created the item/,
  ]);

  await page.getByRole("tab", { name: "Conversation" }).click();
  await page
    .getByRole("button", { name: "Write the Change proposal artifact" })
    .click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByLabel("Content").fill("draft");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();

  await page.getByRole("button", { name: "Approve and move to Spec" }).click();
  await page.getByRole("tab", { name: "Details" }).click();
  await expect(history.getByRole("listitem")).toHaveText([
    /Ada Lovelace approved v1 at Change proposal$/,
    /Ada Lovelace submitted v1 at Change proposal/,
    /Ada Lovelace created the item/,
  ]);
});
