import { expect, test } from "@playwright/test";

test("adds a station from the empty line", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();

  await expect(
    page.getByText(
      "No stations yet. The assembly line will appear here once a pipeline is configured.",
    ),
  ).toBeVisible();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const dialog = page.getByRole("dialog", { name: "Add station" });
  await expect(dialog.getByLabel("Position")).toHaveValue("1");
  await dialog.getByLabel("Name").fill("Input");
  await dialog.getByLabel("Artifact").fill("Input entry");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();

  await expect(dialog).toBeHidden();
  const card = page.getByRole("article", { name: "Input" });
  await expect(card).toBeVisible();
  await expect(card).toBeFocused();
  await expect(card).toContainText("Input entry");
});

test("configures a station from its card", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add).toBeHidden();

  await page.getByRole("button", { name: "Configure" }).click();
  const panel = page.getByRole("dialog", { name: "Configure: Proposal" });
  await expect(panel).toBeVisible();
  await expect(page.getByRole("article", { name: "Proposal" })).toBeVisible();
  const guidelines = panel.getByLabel("Guidelines");
  await expect(guidelines).toHaveAttribute(
    "placeholder",
    "Describe how this artifact must be written",
  );
  await guidelines.fill("A proposal has a goal");
  await panel.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Configuration saved")).toBeVisible();
  await expect(panel.getByText(/Last saved/)).toBeVisible();
  await expect(
    page.getByRole("article", { name: "Proposal" }),
  ).not.toContainText("A proposal has a goal");
  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toBeHidden();
});

test("configure panel covers a narrow screen", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Line" }).click();
  await page.getByRole("button", { name: "Add your first station" }).click();
  const add = page.getByRole("dialog", { name: "Add station" });
  await add.getByLabel("Name").fill("Proposal");
  await add.getByLabel("Artifact").fill("proposal");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("button", { name: "Configure" }).click();

  const panel = page.getByRole("dialog", { name: "Configure: Proposal" });
  await expect(panel).toBeVisible();
  const box = await panel.boundingBox();
  expect(box?.x).toBe(0);
  expect(box?.width).toBe(375);
  expect(box?.height).toBe(800);
  await panel.getByRole("button", { name: "Close" }).focus();
  await page.keyboard.press("Tab");
  await expect(panel.getByLabel("Guidelines")).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(panel.getByRole("button", { name: "Close" })).toBeFocused();
});

test("scrolls twenty stations sideways in a narrow window", async ({
  page,
}) => {
  await page.setViewportSize({ width: 600, height: 800 });
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("navigation", { name: "Primary" })).toBeVisible();
  await page.evaluate(async () => {
    for (let index = 1; index <= 20; index += 1) {
      const response = await fetch("/api/stations", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Requested-With": "assemble",
        },
        body: JSON.stringify({
          name: `Station ${index}`,
          artifact: `Artifact ${index}`,
        }),
      });
      if (!response.ok) throw new Error(`create ${index}: ${response.status}`);
    }
  });
  await page.getByRole("link", { name: "Line" }).click();

  const region = page.getByRole("region", { name: "Assembly line" });
  await expect(region.getByRole("article")).toHaveCount(20);
  const scrolls = await region.evaluate((element) => {
    const view = element.ownerDocument.defaultView;
    const list = element.querySelector("ol");
    if (!view || !list) throw new Error("line layout is missing");
    return {
      overflowX: view.getComputedStyle(element).overflowX,
      wrap: view.getComputedStyle(list).flexWrap,
      canScroll: element.scrollWidth > element.clientWidth,
    };
  });
  expect(scrolls.overflowX).toBe("auto");
  expect(scrolls.wrap).toBe("nowrap");
  expect(scrolls.canScroll).toBe(true);
  await region.evaluate((element) => {
    element.scrollLeft = element.scrollWidth;
  });
  await expect(
    page.getByRole("article", { name: "Station 20" }),
  ).toBeInViewport();
});
