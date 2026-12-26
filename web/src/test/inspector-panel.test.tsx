import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { beforeEach, describe, expect, it } from "vitest";
import type { Artifact } from "@/lib/api/types";
import { db, resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";
import { setViewportWidth } from "./viewport";

const itemId = "11111111-1111-4111-8111-111111111111";
const inputId = "22222222-2222-4222-8222-222222222222";
const specId = "33333333-3333-4333-8333-333333333333";
const created = "2026-12-01T00:00:00.000Z";
const moveTo = "Approve and move to Spec";
const changes = "Request changes";
const noteLabel = "What should the builder change?";
const blockingCopy = "Major findings block approval";
const waitingCopy = "Waiting for the inspector. Review opens after it.";
type Finding = Artifact["inspections"][number]["findings"][number];

function finding(severity: Finding["severity"], text: string): Finding {
  return { severity, text };
}

function inspection(
  verdict: "pass" | "findings",
  findings: Finding[] = [],
): Artifact["inspections"][number] {
  return {
    by: "Grace Hopper",
    userId: "55555555-5555-4555-8555-555555555555",
    kind: "agent",
    verdict,
    findings,
    summary: null,
    at: created,
  };
}

function config(enabled: boolean, blocksApproval: boolean) {
  return {
    guidelines: "",
    builder: { instructions: "" },
    inspector: { enabled, instructions: "", blocksApproval },
    sendBack: "any_earlier" as const,
    revision: 1,
    updatedAt: created,
  };
}

// biome-ignore format: the fixture is one record per line
function seed(extra: { status?: string; inspections?: Artifact["inspections"]; older?: Artifact["inspections"]; enabled?: boolean; blocksApproval?: boolean } = {}) {
  db.authenticated = true;
  db.stations = [{ id: inputId, name: "Input", artifact: "Input", position: 1, createdAt: created }, { id: specId, name: "Spec", artifact: "Spec", position: 2, createdAt: created }];
  db.items = [{ id: itemId, title: "Rate-limit login", description: null, source: null, createdAt: created, stationId: inputId, status: extra.status ?? "awaiting_review", statusChangedAt: created }];
  const current = { version: extra.older ? 2 : 1, stationId: inputId, type: "text", status: "current", content: "Draft", note: null, createdBy: "Ada Lovelace", createdAt: created, inspections: extra.inspections ?? [] };
  const older = extra.older ? [{ version: 1, stationId: inputId, type: "text", status: "superseded", content: "Old draft", note: null, createdBy: "Ada Lovelace", createdAt: "2026-11-01T00:00:00.000Z", inspections: extra.older }] : [];
  db.artifacts = { [itemId]: [...older, current] };
  if (extra.enabled !== undefined) {
    db.configs = { [inputId]: config(extra.enabled, extra.blocksApproval ?? false) };
  }
}

function hold() {
  let release = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { gate, release };
}

async function enabledApprove() {
  const button = await screen.findByRole("button", { name: moveTo });
  await waitFor(() => expect(button).toBeEnabled());
  return button;
}

describe("inspector panel", () => {
  beforeEach(() => setViewportWidth(800));

  it("shows a waiting note while the item is inspecting", async () => {
    seed({ status: "inspecting" });
    const view = renderApp(`/items/${itemId}`);
    const version = await screen.findByRole("combobox", { name: "Version" });
    const note = screen.getByText(waitingCopy);
    expect(
      version.compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      screen.getByRole("region", { name: "Document" }).contains(note),
    ).toBe(true);
    expect(screen.getByText("Inspecting")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
    view.unmount();
    resetMockDb();
    seed({
      status: "changes_requested",
      enabled: true,
      blocksApproval: true,
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(screen.queryByText(waitingCopy)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Request changes" }),
    ).not.toBeInTheDocument();
  });

  it("shows a green line when every inspection passed", async () => {
    seed({ inspections: [inspection("pass"), inspection("pass")] });
    renderApp(`/items/${itemId}`);
    const line = await screen.findByText("Inspector: passed");
    expect(line).toHaveClass("text-emerald-600");
    expect(
      screen.queryByRole("heading", { name: /finding/ }),
    ).not.toBeInTheDocument();
    await enabledApprove();
  });

  it("lists findings major first and lets the reader hide them", async () => {
    const user = userEvent.setup();
    seed({
      older: [inspection("findings", [finding("minor", "stale note")])],
      inspections: [
        inspection("findings", [
          finding("minor", "nitpick"),
          finding("major", "broken lock"),
        ]),
        inspection("findings", [
          finding("major", "missing test"),
          finding("minor", "rename the helper"),
        ]),
      ],
    });
    renderApp(`/items/${itemId}`);
    const panel = await screen.findByRole("region", { name: "Inspector" });
    const documentPane = screen.getByRole("region", { name: "Document" });
    expect(documentPane.contains(panel)).toBe(true);
    const artifact = screen.getByRole("combobox", { name: "Version" });
    expect(
      artifact.compareDocumentPosition(panel) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      screen.getByRole("heading", { name: "Inspector: 4 findings" }),
    ).toBeInTheDocument();
    expect(
      within(panel)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual([
      "MAJOR broken lock",
      "MAJOR missing test",
      "MINOR nitpick",
      "MINOR rename the helper",
    ]);
    await user.click(within(panel).getByRole("button", { name: "hide" }));
    expect(screen.queryByText("broken lock")).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inspector: 4 findings" }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "show" }));
    expect(screen.getByText("broken lock")).toBeInTheDocument();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Version" }),
      "1",
    );
    expect(await screen.findByText("Old draft")).toBeInTheDocument();
    expect(screen.queryByText("stale note")).not.toBeInTheDocument();
    expect(screen.getByText("broken lock")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Approve/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Go to version 2." }),
    ).toBeInTheDocument();
  });

  it("disables approve only after a blocking config has loaded", async () => {
    const held = hold();
    server.use(
      http.get("/api/stations/:stationId/config", async () => {
        await held.gate;
        return HttpResponse.json(config(true, true));
      }),
    );
    seed({
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    await enabledApprove();
    expect(screen.queryByText(blockingCopy)).not.toBeInTheDocument();
    held.release();
    const reason = await screen.findByText(blockingCopy);
    const approve = screen.getByRole("button", { name: moveTo });
    expect(approve).toBeDisabled();
    expect(approve).toHaveAttribute("aria-describedby", reason.id);
    expect(screen.getByRole("button", { name: changes })).toBeEnabled();
    expect(
      screen.getByRole("heading", {
        name: "Inspector: 1 finding (blocks approval)",
      }),
    ).toBeInTheDocument();
  });

  it("keeps approve enabled when findings are for information", async () => {
    seed({
      enabled: true,
      blocksApproval: false,
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    expect(await screen.findByText("For information")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Inspector: 1 finding" }),
    ).toBeInTheDocument();
    await enabledApprove();
    expect(screen.queryByText(blockingCopy)).not.toBeInTheDocument();
  });

  it("prefills request changes and does not replace a typed comment", async () => {
    const user = userEvent.setup();
    seed({
      inspections: [
        inspection("findings", [
          finding("minor", "rename the helper"),
          finding("major", "broken lock"),
        ]),
      ],
    });
    const ready = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("button", { name: changes }));
    const dialog = await screen.findByRole("dialog", { name: changes });
    const field = within(dialog).getByLabelText(noteLabel);
    const prefill = "MAJOR: broken lock\nMINOR: rename the helper";
    expect(field).toHaveValue(prefill);
    expect(within(dialog).getByRole("button", { name: changes })).toBeEnabled();
    await user.clear(field);
    expect(
      within(dialog).getByRole("button", { name: changes }),
    ).toBeDisabled();
    await user.type(field, "Ship the limit");
    expect(field).toHaveValue("Ship the limit");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await user.click(screen.getByRole("button", { name: changes }));
    expect(await screen.findByLabelText(noteLabel)).toHaveValue(prefill);
    ready.unmount();
    resetMockDb();
    server.resetHandlers();

    seed();
    const empty = renderApp(`/items/${itemId}`);
    await user.click(await screen.findByRole("button", { name: changes }));
    expect(await screen.findByLabelText(noteLabel)).toHaveValue("");
    empty.unmount();
    resetMockDb();
    server.resetHandlers();

    const held = hold();
    server.use(
      http.get(
        "/api/items/:itemId/artifacts/:version",
        async ({ params, request }) => {
          await held.gate;
          const stationId = new URL(request.url).searchParams.get("stationId");
          const version = Number(params.version);
          const row = (db.artifacts[String(params.itemId)] ?? []).find(
            (artifact) =>
              artifact.stationId === stationId && artifact.version === version,
          );
          if (!row) return new HttpResponse(null, { status: 404 });
          return HttpResponse.json({
            ...row,
            inspections: row.inspections ?? [],
          });
        },
      ),
    );
    seed({
      enabled: true,
      blocksApproval: true,
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    await enabledApprove();
    await user.click(screen.getByRole("button", { name: changes }));
    const draft = await screen.findByLabelText(noteLabel);
    expect(draft).toHaveValue("");
    await user.type(draft, "keep mine");
    held.release();
    expect(await screen.findByText(blockingCopy)).toBeInTheDocument();
    expect(draft).toHaveValue("keep mine");
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: moveTo, hidden: true }),
      ).toBeDisabled();
    });
  });

  it("leaves review unchanged when the station has no inspections", async () => {
    seed();
    const plain = renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    await enabledApprove();
    plain.unmount();
    resetMockDb();
    seed({ enabled: true, blocksApproval: true });
    renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    await enabledApprove();
  });

  it("does not disable approve when the station config fails", async () => {
    server.use(
      http.get(
        "/api/stations/:stationId/config",
        () => new HttpResponse(null, { status: 500 }),
      ),
    );
    seed({
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    expect(
      await screen.findByRole("heading", { name: "Inspector: 1 finding" }),
    ).toBeInTheDocument();
    await enabledApprove();
    expect(screen.queryByText(blockingCopy)).not.toBeInTheDocument();
  });

  it("hides the findings box on a wide screen and keeps the waiting notice", async () => {
    setViewportWidth(1280);
    seed({ status: "inspecting" });
    const waiting = renderApp(`/items/${itemId}`);
    expect(await screen.findByText(waitingCopy)).toBeInTheDocument();
    waiting.unmount();
    resetMockDb();
    seed({
      inspections: [inspection("findings", [finding("major", "broken lock")])],
    });
    renderApp(`/items/${itemId}`);
    await screen.findByRole("combobox", { name: "Version" });
    expect(
      screen.queryByRole("region", { name: "Inspector" }),
    ).not.toBeInTheDocument();
    await enabledApprove();
  });
});
