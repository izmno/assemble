import { expect, test } from "@playwright/test";

test("WEB-PRJ-01 WEB-PRJ-02 chooses a project's line when more than one line exists", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Line actions" }).click();
  await page.getByRole("menuitem", { name: "Add a line" }).click();
  const addLine = page.getByRole("dialog", { name: "Add a line" });
  await addLine.getByLabel("Name").fill("Groundwork line");
  await addLine.getByRole("button", { name: "Add line" }).click();
  await expect(addLine).toBeHidden();

  await page.getByRole("link", { name: "Projects" }).click();
  await expect(page.getByRole("heading", { name: "Projects" })).toBeVisible();
  await expect(
    page.getByText("No projects yet. Add the first one."),
  ).toBeVisible();
  await page.locator("#add-project").click();
  const add = page.getByRole("dialog", { name: "Add project" });
  await expect(add.getByLabel("Line")).toHaveValue(/.+/);
  await expect(add.getByLabel("Line").locator("option").nth(0)).toHaveText(
    "Main line",
  );
  await expect(add.getByLabel("Line").locator("option").nth(1)).toHaveText(
    "Groundwork line",
  );
  await expect(
    add.getByText(
      "New items and items in the Inbox use this line. Work in progress finishes on its current line.",
    ),
  ).toBeVisible();
  await add.getByLabel("Name").fill("Groundwork");
  await add.getByLabel("Line").selectOption({ label: "Groundwork line" });
  await expect(
    add.getByText(
      "This line has no stations yet. Items wait in the Inbox until you add one.",
    ),
  ).toBeVisible();
  await add.getByRole("button", { name: "Add project" }).click();
  await expect(add).toBeHidden();

  const lineLink = page.getByRole("link", { name: "Groundwork line" });
  await expect(lineLink).toBeVisible();
  await lineLink.click();
  await expect(page.getByRole("heading", { name: "Line" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Lines" })).toContainText(
    "Groundwork line",
  );

  await page.getByRole("link", { name: "Projects" }).click();
  await page.getByRole("button", { name: "Edit" }).click();
  const edit = page.getByRole("dialog", { name: "Edit project" });
  await expect(edit.getByLabel("Line")).toHaveValue(/.+/);
  await expect(edit.getByLabel("Line")).toContainText("Groundwork line");
});

test("WEB-PRJ-01 hides the line name and selector when only one line exists", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Projects" }).click();
  await expect(
    page.getByText("No projects yet. Add the first one."),
  ).toBeVisible();
  await page.locator("#add-project").click();
  const add = page.getByRole("dialog", { name: "Add project" });
  await expect(add.getByLabel("Line")).toHaveCount(0);
  await add.getByLabel("Name").fill("Solo");
  await add.getByRole("button", { name: "Add project" }).click();
  await expect(add).toBeHidden();
  await expect(page.getByText("Solo")).toBeVisible();
  await expect(page.getByRole("link", { name: "Main line" })).toHaveCount(0);
});
