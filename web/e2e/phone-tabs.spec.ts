import { expect, type Page, test } from "@playwright/test";

async function signIn(page: Page) {
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();
}

async function openLongReviewItem(page: Page) {
  await signIn(page);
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
        {
          id: "33333333-3333-4333-8333-333333333333",
          name: "Spec",
          artifact: "Spec",
          position: 2,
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
  const long = Array.from(
    { length: 120 },
    (_, index) => `Paragraph ${index + 1} of the long review draft.`,
  ).join("\n\n");
  await submit.getByLabel("Content").fill(long);
  await submit.getByRole("button", { name: "Submit" }).click();
  await expect(submit).toBeHidden();
  await expect(
    page.getByRole("button", { name: "Approve and move to Spec" }),
  ).toBeVisible();
}

test("switches phone tabs, restores Back, and keeps scroll", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await openLongReviewItem(page);

  await expect(page.getByRole("tab", { name: "Document" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(
    page.getByText("Paragraph 120 of the long review draft."),
  ).toBeVisible();
  await page.evaluate("window.scrollTo(0, 600)");
  await expect.poll(async () => page.evaluate("window.scrollY")).toBe(600);

  await page.getByRole("tab", { name: "Conversation" }).click();
  await expect(page).toHaveURL(/tab=conversation/);
  await expect(
    page.getByRole("heading", { name: /Conversation/ }),
  ).toBeVisible();

  await page.getByRole("tab", { name: "Details" }).click();
  await expect(page).toHaveURL(/tab=details/);
  await expect(page.getByRole("region", { name: "Facts" })).toBeVisible();

  await page.goBack();
  await expect(page.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await page.goBack();
  await expect(page.getByRole("tab", { name: "Document" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect.poll(async () => page.evaluate("window.scrollY")).toBe(600);
});

test("restores Conversation scroll after browser Back", async ({ page }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 390, height: 800 });
  await openLongReviewItem(page);
  await page.getByRole("tab", { name: "Conversation" }).click();
  await expect(page).toHaveURL(/tab=conversation/);
  const composer = page
    .locator("[data-slot='phone-bottom-bar']")
    .getByLabel("Message");
  const send = page
    .locator("[data-slot='phone-bottom-bar']")
    .getByRole("button", { name: "Send" });
  for (let index = 1; index <= 8; index += 1) {
    const text = `Conversation note ${index}. ${"Long line of review context. ".repeat(10)}`;
    await composer.fill(text);
    await expect(composer).toHaveValue(text);
    await expect(send).toBeEnabled();
    await send.click();
    await expect(
      page.getByText(`Conversation note ${index}.`, { exact: false }),
    ).toBeVisible();
    await expect(composer).toHaveValue("");
  }
  await expect(page.getByText("Conversation note 8.")).toBeVisible();
  await page.evaluate("window.scrollTo(0, 700)");
  await expect.poll(async () => page.evaluate("window.scrollY")).toBe(700);
  const saved = Number(await page.evaluate("window.scrollY"));

  await page.goBack();
  await expect(page.getByRole("tab", { name: "Document" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await page.getByRole("tab", { name: "Conversation" }).click();
  await expect(page.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect
    .poll(async () => Number(await page.evaluate("window.scrollY")))
    .toBeGreaterThan(0);
  const restored = Number(await page.evaluate("window.scrollY"));
  expect(Math.abs(restored - saved)).toBeLessThan(40);
});

test("expands the short step and keeps the bottom bar from covering content", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await openLongReviewItem(page);

  const short = page.getByRole("button", {
    name: "Change proposal, 1 of 2, Awaiting review",
  });
  await expect(short).toHaveAttribute("aria-expanded", "false");
  await expect(short).toContainText("1 of 2");
  await short.click();
  await expect(short).toHaveAttribute("aria-expanded", "true");
  await expect(
    page.getByRole("button", { name: "Spec", exact: true }),
  ).toBeVisible();

  const bar = page.locator("[data-slot='phone-bottom-bar']");
  await expect(bar).toBeVisible();
  await page.evaluate("window.scrollTo(0, document.body.scrollHeight)");
  const last = page.getByText("Paragraph 120 of the long review draft.");
  await expect(last).toBeVisible();
  const lastBox = await last.boundingBox();
  const barBox = await bar.boundingBox();
  if (!lastBox || !barBox) throw new Error("missing box");
  expect(lastBox.y + lastBox.height).toBeLessThanOrEqual(barBox.y + 1);
});

test("opens Conversation from the approve reason and puts the comment box in the bar", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openLongReviewItem(page);

  await page.getByRole("tab", { name: "Conversation" }).click();
  const composer = page
    .locator("[data-slot='phone-bottom-bar']")
    .getByLabel("Message");
  await expect(composer).toBeVisible();
  await composer.fill("Need a number");
  await page
    .locator("[data-slot='phone-bottom-bar']")
    .getByRole("button", { name: "Needs an answer" })
    .click();
  await page
    .locator("[data-slot='phone-bottom-bar']")
    .getByRole("button", { name: "Send" })
    .click();
  await expect(
    page.getByRole("tab", { name: "Conversation (1)" }),
  ).toBeVisible();

  await page.getByRole("tab", { name: "Document" }).click();
  const reason = page.getByRole("button", {
    name: "Answer 1 question to approve",
  });
  await expect(reason).toBeVisible();
  await reason.click();
  await expect(
    page.getByRole("tab", { name: "Conversation (1)" }),
  ).toHaveAttribute("aria-selected", "true");
  await expect(
    page.locator("[data-slot='phone-bottom-bar']").getByLabel("Message"),
  ).toBeVisible();
});

test("opens the Conversation tab from conversation=open at 800px", async ({
  page,
}) => {
  await page.setViewportSize({ width: 800, height: 900 });
  await signIn(page);
  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();
  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page.getByRole("tab", { name: "Document" })).toBeVisible();
  await page.evaluate(
    "history.pushState(history.state, '', location.pathname + '?conversation=open'); dispatchEvent(new PopStateEvent('popstate'));",
  );
  await expect(page.getByRole("tab", { name: "Conversation" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(
    page.getByRole("heading", { name: "Conversation - Inbox" }),
  ).toBeVisible();
  await expect(page.getByRole("dialog", { name: "Conversation" })).toHaveCount(
    0,
  );
});
