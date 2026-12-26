import { expect, type Page, test } from "@playwright/test";

const findingText = Array.from(
  { length: 120 },
  (_, index) => `findingword${index}`,
).join(" ");
const commentText = Array.from(
  { length: 200 },
  (_, index) => `commentword${index}`,
).join(" ");

async function openReviewItem(page: Page) {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
  await page.evaluate(() => {
    sessionStorage.setItem(
      "assemble.mock.stations",
      JSON.stringify([
        {
          id: "22222222-2222-4222-8222-222222222222",
          name: "Change proposal",
          artifact: "Change proposal",
          position: 1,
          createdAt: "2026-01-15T09:00:00.000Z",
        },
      ]),
    );
  });
  await page.reload();
  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();
  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await page
    .getByRole("button", { name: "Write the Change proposal artifact" })
    .click();
  const submit = page.getByRole("dialog", { name: "Submit artifact" });
  await submit.getByLabel("Content").fill("Draft");
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
}

async function clippedHeight(root: ReturnType<Page["locator"]>) {
  const box = root.locator("[data-clipped='true']").first();
  await expect(box).toBeVisible();
  return box.evaluate((node) => node.getBoundingClientRect().height);
}

test("clamps long wrapped findings and comments in the conversation", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await openReviewItem(page);
  const itemId = new URL(page.url()).pathname.split("/items/")[1];
  if (!itemId) throw new Error("missing item id");

  const recorded = await page.evaluate(
    async ({ id, text }) => {
      const response = await fetch(`/api/items/${id}/artifacts/1/inspection`, {
        method: "POST",
        headers: {
          "content-type": "application/json",
          "X-Requested-With": "assemble",
        },
        body: JSON.stringify({
          verdict: "findings",
          findings: [{ severity: "major", text }],
        }),
      });
      return response.status;
    },
    { id: itemId, text: findingText },
  );
  expect(recorded).toBe(200);

  const conversation = page.getByRole("complementary", {
    name: "Conversation",
  });
  await conversation.getByLabel("Message").fill(commentText);
  await conversation.getByRole("button", { name: "Send" }).click();
  const finding = conversation
    .locator("article")
    .filter({ has: page.getByText("MAJOR", { exact: true }) });
  await expect(finding.getByRole("button", { name: "Show all" })).toBeVisible();
  const findingClamped = await clippedHeight(finding);
  expect(findingClamped).toBeLessThanOrEqual(3 * 24 + 2);
  await finding.getByRole("button", { name: "Show all" }).click();
  await expect(
    finding.getByRole("button", { name: "Show less" }),
  ).toBeVisible();
  const findingOpen = await finding.locator("[data-clipped]").count();
  expect(findingOpen).toBe(0);
  const findingFull = await finding
    .locator("p")
    .filter({ hasText: "findingword0" })
    .evaluate((node) => node.getBoundingClientRect().height);
  expect(findingFull).toBeGreaterThan(findingClamped);

  const comment = conversation
    .locator("article")
    .filter({ hasText: "commentword0" });
  await expect(comment.getByRole("button", { name: "Show all" })).toBeVisible();
  const commentClamped = await clippedHeight(comment);
  expect(commentClamped).toBeLessThanOrEqual(8 * 24 + 2);
  await comment.getByRole("button", { name: "Show all" }).click();
  await expect(
    comment.getByRole("button", { name: "Show less" }),
  ).toBeVisible();
  const commentFull = await comment
    .locator("p")
    .filter({ hasText: "commentword0" })
    .evaluate((node) => node.getBoundingClientRect().height);
  expect(commentFull).toBeGreaterThan(commentClamped);

  await conversation.getByLabel("Message").fill("Short note");
  await conversation.getByRole("button", { name: "Send" }).click();
  const short = conversation
    .locator("article")
    .filter({ hasText: "Short note" });
  await expect(short.getByText("Short note")).toBeVisible();
  await expect(short.getByRole("button", { name: "Show all" })).toHaveCount(0);
});
