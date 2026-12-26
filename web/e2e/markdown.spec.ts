import { expect, type Page, test } from "@playwright/test";

const itemId = "11111111-1111-4111-8111-111111111111";
const stationId = "22222222-2222-4222-8222-222222222222";
const created = "2026-01-15T09:00:00.000Z";

const columns = Array.from({ length: 12 }, (_, index) => `C${index + 1}`);
const wide = [
  `| ${columns.join(" | ")} |`,
  `| ${columns.map(() => "---").join(" | ")} |`,
  `| ${columns.map(() => "wide-cell-value").join(" | ")} |`,
].join("\n");
const content = [
  "## Scope",
  "",
  "- a",
  "",
  "| A | B |",
  "|---|---|",
  "| 1 | 2 |",
  "",
  wide,
].join("\n");

const eightColumns = Array.from({ length: 8 }, (_, index) => `C${index + 1}`);
const eightWide = [
  `| ${eightColumns.join(" | ")} |`,
  `| ${eightColumns.map(() => "---").join(" | ")} |`,
  `| ${eightColumns.map((name) => `${name}-wide-cell-value`).join(" | ")} |`,
].join("\n");

async function mockArtifact(page: Page, markdown: string) {
  await page.addInitScript(
    ({ itemId: id, stationId: station, createdAt, content: body }) => {
      const original = globalThis.fetch.bind(globalThis);
      const user = {
        id: "7c9e6679-7425-40de-944b-e07fc1f90ae7",
        email: "ada@example.com",
        displayName: "Ada Lovelace",
        avatarUrl: null,
        createdAt,
      };
      const json = (payload: unknown, status = 200) =>
        Response.json(payload, { status });

      globalThis.fetch = async (
        input: Parameters<typeof fetch>[0],
        init?: Parameters<typeof fetch>[1],
      ) => {
        const raw =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : input.url;
        let url: URL;
        try {
          url = new URL(raw);
        } catch {
          return original(input, init);
        }
        if (!url.pathname.startsWith("/api/")) return original(input, init);
        if (url.pathname === "/api/me") return json(user);
        if (url.pathname === "/api/stations") {
          return json({
            stations: [
              {
                id: station,
                name: "Input",
                artifact: "Input",
                position: 1,
                wipLimit: null,
                createdAt,
              },
            ],
          });
        }
        if (url.pathname === `/api/items/${id}`) {
          return json({
            id,
            title: "Rate-limit login",
            description: [
              "# Description title",
              "",
              "| Field | Content |",
              "| --- | --- |",
              "| Component | web |",
            ].join("\n"),
            source: null,
            createdBy: "Ada Lovelace",
            createdAt,
            stationId: station,
            status: "in_progress",
            statusChangedAt: createdAt,
            claim: null,
          });
        }
        if (url.pathname === `/api/items/${id}/artifacts`) {
          return json({
            artifacts: [
              {
                version: 1,
                stationId: station,
                type: "text",
                status: "current",
                note: null,
                createdBy: "Ada Lovelace",
                createdAt,
              },
            ],
          });
        }
        if (url.pathname === `/api/items/${id}/artifacts/1`) {
          return json({
            version: 1,
            stationId: station,
            type: "text",
            status: "current",
            content: body,
            note: null,
            createdBy: "Ada Lovelace",
            createdAt,
            inspections: [],
          });
        }
        if (url.pathname === `/api/items/${id}/messages`) {
          return json({
            messages: [
              {
                id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
                stationId: station,
                kind: "comment",
                role: "human",
                author: "Ada Lovelace",
                body: [
                  "| Field | Content |",
                  "| --- | --- |",
                  "| Note | wrapped message cell text that should wrap |",
                ].join("\n"),
                replyTo: null,
                resolved: false,
                createdAt,
              },
            ],
          });
        }
        if (url.pathname === `/api/items/${id}/send-backs`) {
          return json({ sendBacks: [] });
        }
        return json(
          { error: { code: "not_found", message: "not found" } },
          404,
        );
      };
    },
    { itemId, stationId, createdAt: created, content: markdown },
  );
}

async function chWidth(page: Page, selector: string, count: number) {
  return page
    .locator(selector)
    .first()
    .evaluate((node, chars) => {
      const view = node.ownerDocument.defaultView;
      if (!view) throw new Error("missing view");
      const probe = node.ownerDocument.createElement("span");
      probe.textContent = "0".repeat(chars);
      probe.style.font = view.getComputedStyle(node).font;
      probe.style.position = "absolute";
      probe.style.visibility = "hidden";
      node.ownerDocument.body.append(probe);
      const width = probe.getBoundingClientRect().width;
      probe.remove();
      return width;
    }, count);
}

test("renders an artifact table inside the pane", async ({ page }) => {
  await mockArtifact(page, content);
  await page.goto(`/items/${itemId}`);
  const artifact = page.getByRole("region", { name: "Artifact" });
  await expect(
    artifact.getByRole("heading", { level: 2, name: "Scope" }),
  ).toBeVisible();
  await expect(
    artifact.getByRole("listitem").filter({ hasText: /^a$/ }),
  ).toBeVisible();
  const table = artifact.getByRole("table").filter({
    has: page.getByRole("columnheader", { name: "A" }),
  });
  await expect(table.getByRole("columnheader", { name: "B" })).toBeVisible();
  await expect(table.getByRole("cell", { name: "1" })).toBeVisible();
  await expect(table.getByRole("cell", { name: "2" })).toBeVisible();
  const rowLines = await table.evaluate((node) => {
    const view = node.ownerDocument.defaultView;
    const headerRow = node.querySelector("thead tr");
    const lastBodyRow = node.querySelector("tbody tr:last-child");
    return {
      headerBottom: headerRow
        ? (view?.getComputedStyle(headerRow).borderBottomWidth ?? "")
        : "",
      lastBodyBottom: lastBodyRow
        ? (view?.getComputedStyle(lastBodyRow).borderBottomWidth ?? "")
        : "",
    };
  });
  expect(rowLines.headerBottom).toBe("1px");
  expect(rowLines.lastBodyBottom).toBe("0px");

  const wideTable = artifact.getByRole("table").filter({
    has: page.getByRole("columnheader", { name: "C12" }),
  });
  const metrics = await wideTable.evaluate((node) => {
    const scroller = node.parentElement;
    const doc = node.ownerDocument;
    const pageNode = doc.scrollingElement ?? doc.documentElement;
    return {
      overflowX: scroller
        ? (doc.defaultView?.getComputedStyle(scroller).overflowX ?? "")
        : "",
      tableScrolls: scroller
        ? scroller.scrollWidth > scroller.clientWidth
        : false,
      pageScrolls: pageNode.scrollWidth > pageNode.clientWidth,
    };
  });
  expect(metrics.overflowX).toBe("auto");
  expect(metrics.tableScrolls).toBe(true);
  expect(metrics.pageScrolls).toBe(false);
});

test("DOC-01 DOC-02 DOC-06 document headings and line length", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await mockArtifact(
    page,
    [
      "# Title",
      "",
      "## Section",
      "",
      "### Detail",
      "",
      "A paragraph that should stay within a readable line length.",
    ].join("\n"),
  );
  await page.goto(`/items/${itemId}`);
  const documentPane = page.getByRole("region", { name: "Document" });
  const h1 = documentPane.getByRole("heading", { level: 1, name: "Title" });
  const h2 = documentPane.getByRole("heading", { level: 2, name: "Section" });
  const h3 = documentPane.getByRole("heading", { level: 3, name: "Detail" });
  await expect(h1).toBeVisible();
  const sizes = await Promise.all(
    [h1, h2, h3].map((heading) =>
      heading.evaluate((node) =>
        Number.parseFloat(
          node.ownerDocument.defaultView?.getComputedStyle(node).fontSize ??
            "0",
        ),
      ),
    ),
  );
  expect(sizes[0]).toBeGreaterThan(sizes[1] ?? 0);
  expect(sizes[1]).toBeGreaterThan(sizes[2] ?? 0);

  const paragraph = documentPane.getByText(
    "A paragraph that should stay within a readable line length.",
  );
  const ninety = await chWidth(page, "[data-markdown='document'] p", 90);
  const wideWidth = await paragraph.evaluate(
    (node) => node.getBoundingClientRect().width,
  );
  expect(wideWidth).toBeLessThanOrEqual(ninety + 1);

  await page.setViewportSize({ width: 390, height: 800 });
  const narrow = await paragraph.evaluate((node) => {
    const markdown = node.closest("[data-markdown='document']");
    return {
      text: node.getBoundingClientRect().width,
      available: markdown?.getBoundingClientRect().width ?? 0,
    };
  });
  expect(narrow.text).toBeGreaterThan(narrow.available - 2);
  expect(narrow.text).toBeLessThanOrEqual(narrow.available + 1);
});

test("DOC-04 eight-column table on a narrow screen scrolls sideways", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await mockArtifact(page, eightWide);
  await page.goto(`/items/${itemId}`);
  const table = page
    .getByRole("region", { name: "Document" })
    .getByRole("table");
  await expect(table.getByRole("columnheader", { name: "C8" })).toBeVisible();
  const twelve = await chWidth(page, "[data-markdown='document'] th", 12);
  const metrics = await table.evaluate((node, minWidth) => {
    const headers = [...node.querySelectorAll("th")];
    const scroller = node.parentElement;
    return {
      minHeader: Math.min(
        ...headers.map((header) => header.getBoundingClientRect().width),
      ),
      wraps: headers.every((header) => {
        const style = node.ownerDocument.defaultView?.getComputedStyle(header);
        return style?.whiteSpace !== "nowrap";
      }),
      tableScrolls: scroller
        ? scroller.scrollWidth > scroller.clientWidth
        : false,
      minWidth,
    };
  }, twelve);
  expect(metrics.minHeader).toBeGreaterThanOrEqual(twelve - 1);
  expect(metrics.wraps).toBe(true);
  expect(metrics.tableScrolls).toBe(true);
});

test("DOC-05 long label keeps the value column readable at 390px", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await mockArtifact(
    page,
    [
      "| Field | Content |",
      "| --- | --- |",
      "| Very long label that should wrap instead of squeezing | Kept readable |",
    ].join("\n"),
  );
  await page.goto(`/items/${itemId}`);
  const list = page
    .getByRole("region", { name: "Document" })
    .locator("[data-label-table]");
  await expect(list).toBeVisible();
  const metrics = await list.evaluate((node) => {
    const row = node.querySelector(":scope > div");
    const label = row?.querySelector("dt");
    const value = row?.querySelector("dd");
    return {
      container: node.getBoundingClientRect().width,
      label: label?.getBoundingClientRect().width ?? 0,
      value: value?.getBoundingClientRect().width ?? 0,
    };
  });
  expect(metrics.value).toBeGreaterThanOrEqual(metrics.container / 2);
  expect(metrics.label).toBeLessThanOrEqual(metrics.container * 0.45);
  expect(metrics.value).toBeGreaterThan(40);
});

test("DOC-05 DOC-07 DOC-08 label tables, descriptions, messages, and code", async ({
  page,
}) => {
  await mockArtifact(
    page,
    [
      "| Field | Content |",
      "| --- | --- |",
      "| Component | web |",
      "",
      "```",
      "wide-code-block-that-should-scroll-sideways-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
      "```",
    ].join("\n"),
  );
  await page.goto(`/items/${itemId}`);
  const documentPane = page.getByRole("region", { name: "Document" });
  await expect(documentPane.locator("[data-label-table]")).toBeVisible();
  await expect(documentPane.getByRole("table")).toHaveCount(0);
  await expect(
    documentPane.locator("dt", { hasText: "Component" }),
  ).toBeVisible();
  await expect(documentPane.locator("dd", { hasText: "web" })).toBeVisible();

  const code = documentPane.locator("pre");
  await expect(code).toBeVisible();
  const codeScroll = await code.evaluate((node) => {
    const style = node.ownerDocument.defaultView?.getComputedStyle(node);
    return {
      overflowX: style?.overflowX ?? "",
      scrolls: node.scrollWidth > node.clientWidth,
    };
  });
  expect(codeScroll.overflowX).toBe("auto");
  expect(codeScroll.scrolls).toBe(true);

  await expect(
    page
      .getByRole("complementary", { name: "Conversation" })
      .getByRole("table")
      .getByRole("cell", {
        name: "wrapped message cell text that should wrap",
      }),
  ).toBeVisible();

  await page.getByRole("tab", { name: "Details" }).click();
  const descriptionHeading = page.getByRole("heading", {
    level: 1,
    name: "Description title",
  });
  await expect(descriptionHeading).toBeVisible();
  const descriptionTable = page
    .getByRole("region", { name: "Side column" })
    .getByRole("table");
  await expect(
    descriptionTable.getByRole("columnheader", { name: "Field" }),
  ).toBeVisible();
});
