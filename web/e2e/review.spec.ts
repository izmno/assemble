import { expect, test } from "@playwright/test";

test("starts a review, skips, decides, and shows the end page", async ({
  page,
}) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  const stations = [
    {
      id: "33333333-3333-4333-8333-333333333333",
      name: "Spec",
      artifact: "Spec",
      position: 1,
      createdAt: "2026-01-15T09:00:00.000Z",
    },
    {
      id: "44444444-4444-4444-8444-444444444444",
      name: "Build",
      artifact: "Build",
      position: 2,
      createdAt: "2026-01-15T09:00:00.000Z",
    },
  ];
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, stations);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  for (const title of ["First waiting", "Second waiting"]) {
    await page.getByRole("button", { name: "Add item" }).click();
    const add = page.getByRole("dialog", { name: "Add item" });
    await add.getByLabel("Title").fill(title);
    await add.getByLabel("Start at").selectOption({ label: "Spec" });
    await add.getByRole("button", { name: "Add item" }).click();
    await expect(add).toBeHidden();
    await page.getByRole("link", { name: new RegExp(title) }).click();
    await page.getByRole("button", { name: "Submit artifact" }).click();
    const submit = page.getByRole("dialog", { name: "Submit artifact" });
    await submit.getByLabel("Content").fill(`${title} draft`);
    await submit.getByRole("button", { name: "Submit" }).click();
    await expect(submit).toBeHidden();
    await page
      .getByRole("navigation", { name: "Primary" })
      .getByRole("link", { name: "Board" })
      .click();
    await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  }

  await page.getByRole("link", { name: /Review/ }).click();
  await expect(page.getByRole("heading", { name: "Review" })).toBeVisible();
  await page.getByRole("button", { name: "Review all 2" }).click();
  await expect(page.getByRole("navigation", { name: "Review" })).toBeVisible();
  await expect(page.getByText("Reviewing 1 of 2")).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Primary" })).toHaveCount(
    0,
  );

  await page.getByRole("button", { name: "Skip" }).click();
  await expect(page.getByText("Reviewing 2 of 2")).toBeVisible();
  await page.getByRole("button", { name: "Approve and move to Build" }).click();
  await expect(page.getByText(/approved\. Moved to Build\./)).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "You've been through all 2 items" }),
  ).toBeVisible();
  await expect(page.getByText("Review finished")).toBeVisible();
  await page.getByRole("button", { name: "Back to Review" }).click();
  await expect(page.getByRole("heading", { name: "Review" })).toBeVisible();
});

test("starts a review from a Board column and returns to the Board", async ({
  page,
}) => {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.evaluate(() => {
    sessionStorage.setItem(
      "assemble.mock.stations",
      JSON.stringify([
        {
          id: "33333333-3333-4333-8333-333333333333",
          name: "Spec",
          artifact: "Spec",
          position: 1,
          createdAt: "2026-01-15T09:00:00.000Z",
        },
        {
          id: "44444444-4444-4444-8444-444444444444",
          name: "Build",
          artifact: "Build",
          position: 2,
          createdAt: "2026-01-15T09:00:00.000Z",
        },
      ]),
    );
  });
  await page.reload();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Board waiting");
  await add.getByLabel("Start at").selectOption({ label: "Spec" });
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();
  await page.getByRole("link", { name: /Board waiting/ }).click();
  await page.getByRole("button", { name: "Submit artifact" }).click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByLabel("Content").fill("Board waiting draft");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await page
    .getByRole("navigation", { name: "Primary" })
    .getByRole("link", { name: "Board" })
    .click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Review 1 at Spec" }).click();
  await expect(page.getByRole("navigation", { name: "Review" })).toBeVisible();
  await expect(page.getByText("Reviewing 1 of 1")).toBeVisible();
  await page.getByRole("button", { name: "Exit review" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  await expect(page).toHaveURL(/\/board/);
});

test("redirects a review address after a reload", async ({ page }) => {
  await page.goto("/review");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Review" })).toBeVisible();
  await page.goto("/items/missing?review=1");
  await expect(page.getByRole("heading", { name: "Review" })).toBeVisible();
  await expect(page).toHaveURL(/\/review/);
  await page.goto("/items/missing?review=end");
  await expect(page.getByRole("heading", { name: "Review" })).toBeVisible();
  await expect(page).toHaveURL(/\/review/);
});
