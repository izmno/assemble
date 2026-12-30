import { expect, test } from "@playwright/test";

const pdf = Buffer.from("%PDF-1.7\nPan the map\n");

test("submits a PDF from Choose a file and shows the new version", async ({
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
  await page.getByRole("button", { name: "Write the Spec artifact" }).click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByRole("tab", { name: "Choose a file" }).click();
  await submit.locator('input[type="file"]').setInputFiles({
    name: "pan-the-map.pdf",
    mimeType: "application/pdf",
    buffer: pdf,
  });
  await expect(submit.getByText("pan-the-map.pdf")).toBeVisible();
  await expect(submit.getByText("PDF · 21 B")).toBeVisible();
  await submit.getByLabel("Note").fill("Layout as printed.");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await expect(page.getByText('"Layout as printed."')).toBeVisible();
  await expect(
    page.getByRole("region", { name: "Document" }).getByText("PDF"),
  ).toBeVisible();
});
