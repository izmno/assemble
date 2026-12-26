import { expect, type Page, test } from "@playwright/test";

async function addItem(page: Page, title: string) {
  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill(title);
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();
}

test("adds a dependency and clears the flag it raises", async ({ page }) => {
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
  ];
  await page.evaluate((rows) => {
    sessionStorage.setItem("assemble.mock.stations", JSON.stringify(rows));
  }, stations);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await addItem(page, "Board stations");
  await addItem(page, "Rate-limit login");

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await page.getByRole("tab", { name: "Details" }).click();
  const links = page.getByRole("region", { name: "Links" });
  await links.getByRole("button", { name: "Link item" }).click();
  await links.getByRole("combobox").fill("stations");
  await links.getByRole("option", { name: /Board stations/ }).click();
  const depends = links.getByRole("list", { name: "Depends on" });
  await expect(depends).toContainText("Board stations");
  await expect(depends).toContainText("Inbox · In progress");

  await depends.getByRole("link", { name: /Board stations/ }).click();
  await page.getByRole("tab", { name: "Details" }).click();
  const by = page.getByRole("list", { name: "Depended on by" });
  await expect(by).toContainText("Rate-limit login");
  await page
    .getByRole("button", { name: "Write the Change proposal artifact" })
    .click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByLabel("Content").fill("draft");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();

  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Board" })
    .click();
  const card = page.getByRole("link", { name: /Rate-limit login/ });
  await expect(card).toContainText("Upstream changed");
  await card.click();

  const flags = page.getByRole("region", { name: "Flags" });
  await expect(flags.getByRole("status")).toContainText(
    'Upstream changed: "Board stations" has a new version (v1)',
  );
  await flags.getByRole("button", { name: /Clear/ }).click();
  await expect(flags).toBeHidden();
});
