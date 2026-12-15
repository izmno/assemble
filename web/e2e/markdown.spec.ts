import { expect, test } from "@playwright/test";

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

test("renders an artifact table inside the pane", async ({ page }) => {
  await page.addInitScript(
    ({ itemId: id, stationId: station, createdAt, content: markdown }) => {
      const original = globalThis.fetch.bind(globalThis);
      const user = {
        id: "7c9e6679-7425-40de-944b-e07fc1f90ae7",
        email: "ada@example.com",
        displayName: "Ada Lovelace",
        avatarUrl: null,
        createdAt,
      };
      const json = (body: unknown, status = 200) =>
        Response.json(body, { status });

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
            description: null,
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
            content: markdown,
            note: null,
            createdBy: "Ada Lovelace",
            createdAt,
            inspections: [],
          });
        }
        if (url.pathname === `/api/items/${id}/messages`) {
          return json({ messages: [] });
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
    { itemId, stationId, createdAt: created, content },
  );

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
