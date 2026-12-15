import { expect, test } from "@playwright/test";

test("shows a soft WIP limit and still accepts work", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Input");
  await add.getByLabel("Artifact").fill("Input entry");
  await add.getByLabel("WIP limit").fill("1");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("link", { name: "Board" }).click();
  await page.getByRole("button", { name: "Add item" }).click();
  const item = page.getByRole("dialog", { name: "Add item" });
  await item.getByLabel("Title").fill("Rate-limit login");
  await item.getByRole("button", { name: "Add item" }).click();
  await expect(item).toBeHidden();

  await expect(page.getByRole("heading", { name: "Inbox - 1" })).toBeVisible();
  await expect(
    page.getByRole("region", { name: "Inbox - 1" }).getByText("Inbox", {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Input 0 / 1" }),
  ).toBeVisible();
  await expect(page.getByRole("img", { name: /WIP limit/ })).toHaveCount(0);

  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Actions for Input" }).click();
  await page.getByRole("menuitem", { name: "Edit" }).click();
  const edit = page.getByRole("dialog", { name: "Edit station" });
  await expect(edit.getByLabel("WIP limit")).toHaveValue("1");
  await edit.getByLabel("WIP limit").fill("0");
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(
    edit.getByText("Use a whole number from 1 to 99, or leave it empty."),
  ).toBeVisible();

  await edit.getByLabel("WIP limit").fill("");
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(edit).toBeHidden();

  await page.getByRole("link", { name: "Board" }).click();
  await expect(page.getByRole("heading", { name: "Input - 0" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Inbox - 1" })).toBeVisible();
  await expect(page.getByRole("img", { name: /WIP limit/ })).toHaveCount(0);
});
