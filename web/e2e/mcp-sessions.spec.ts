import { expect, test } from "@playwright/test";

test("disconnects an MCP session", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Settings" }).click();
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();

  const list = page.getByRole("list", { name: "MCP sessions" });
  await expect(list.getByText("Example Assistant")).toBeVisible();
  await expect(list.getByText("Sample Editor")).toBeVisible();
  await expect(list.getByText("Unknown client")).toBeVisible();

  await list.getByRole("button", { name: "Disconnect Sample Editor" }).click();
  const dialog = page.getByRole("alertdialog", {
    name: "Disconnect Sample Editor?",
  });
  await dialog.getByRole("button", { name: "Disconnect", exact: true }).click();

  await expect(page.getByText("Disconnected Sample Editor")).toBeVisible();
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await expect(list.getByText("Sample Editor")).toHaveCount(0);
});
