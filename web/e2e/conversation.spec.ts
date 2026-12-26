import { expect, test } from "@playwright/test";

test("posts, answers, and keeps a draft across layouts", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  await expect(page).toHaveURL(/\/items\/[0-9a-f-]+$/);

  const conversation = page.getByRole("complementary", {
    name: "Conversation",
  });
  await expect(
    conversation.getByRole("heading", { name: "Conversation - Inbox" }),
  ).toBeVisible();

  await conversation.getByLabel("Message").fill("Looks good");
  await conversation.getByRole("button", { name: "Send" }).click();
  await expect(conversation.getByText("Looks good")).toBeVisible();

  await conversation.getByRole("button", { name: "Needs an answer" }).click();
  await conversation.getByLabel("Message").fill("What is the limit?");
  await conversation.getByRole("button", { name: "Send" }).click();
  await expect(
    conversation.getByPlaceholder("Write an answer..."),
  ).toBeVisible();
  await expect(conversation.getByText("1 open question")).toBeVisible();

  await conversation.getByLabel("Answer").fill("Ten tries");
  await conversation
    .getByRole("button", { name: "Answer", exact: true })
    .click();
  await expect(conversation.getByText("Answered")).toBeVisible();
  await expect(conversation.getByText("Ten tries")).toBeVisible();
  await expect(conversation.getByText("1 open question")).toHaveCount(0);

  await conversation.getByLabel("Message").fill("draft text");

  await page.setViewportSize({ width: 800, height: 900 });
  await expect(
    page.getByRole("button", { name: "Conversation", exact: true }),
  ).toBeVisible();
  await expect(conversation.getByLabel("Message")).toHaveValue("draft text");

  await page.setViewportSize({ width: 390, height: 844 });
  const bar = page.getByRole("button", { name: "Conversation", exact: true });
  await expect(bar).toBeVisible();
  await bar.click();
  const sheet = page.getByRole("dialog", { name: "Conversation" });
  await expect(sheet).toBeVisible();
  const composer = sheet.getByLabel("Message");
  await expect(composer).toHaveValue("draft text");
  const box = await composer.boundingBox();
  expect(box).not.toBeNull();
  const viewport = page.viewportSize();
  if (!box || !viewport) throw new Error("missing composer box");
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height + 1);

  await page.keyboard.press("Escape");
  await expect(sheet).toBeHidden();
});

test("grows the writing box with the text and caps it at 8 lines", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/board");
  await page.getByRole("link", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Board" })).toBeVisible();

  await page.getByRole("button", { name: "Add item" }).click();
  const add = page.getByRole("dialog", { name: "Add item" });
  await add.getByLabel("Title").fill("Rate-limit login");
  await add.getByRole("button", { name: "Add item" }).click();
  await expect(add).toBeHidden();

  await page.getByRole("link", { name: /Rate-limit login/ }).click();
  const conversation = page.getByRole("complementary", {
    name: "Conversation",
  });
  const field = conversation.getByLabel("Message");
  await expect(field).toBeVisible();

  const metrics = async () =>
    field.evaluate((node) => {
      const style = node.ownerDocument.defaultView?.getComputedStyle(node);
      if (!style) throw new Error("missing computed style");
      const line = Number.parseFloat(style.lineHeight);
      const pad =
        Number.parseFloat(style.paddingTop) +
        Number.parseFloat(style.paddingBottom);
      return {
        height: node.getBoundingClientRect().height,
        one: line + pad,
        eight: line * 8 + pad,
        scrollHeight: node.scrollHeight,
        clientHeight: node.clientHeight,
        overflowY: style.overflowY,
      };
    });

  const empty = await metrics();
  expect(empty.height).toBeGreaterThanOrEqual(empty.one - 1);
  expect(empty.height).toBeLessThanOrEqual(empty.one + 2);
  await expect(
    conversation.getByRole("button", { name: "Send" }),
  ).toBeDisabled();

  await field.fill("one\ntwo\nthree\nfour\nfive\nsix\nseven\neight");
  const eight = await metrics();
  expect(eight.height).toBeGreaterThanOrEqual(eight.eight - 2);
  expect(eight.height).toBeLessThanOrEqual(eight.eight + 2);

  await field.fill("one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten");
  const ten = await metrics();
  expect(ten.height).toBeGreaterThanOrEqual(ten.eight - 2);
  expect(ten.height).toBeLessThanOrEqual(ten.eight + 2);
  expect(ten.scrollHeight).toBeGreaterThan(ten.clientHeight);
  expect(["auto", "scroll"]).toContain(ten.overflowY);
});
