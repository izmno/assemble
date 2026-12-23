import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

function versionLabel(text: string) {
  return screen.queryByText(text);
}

describe("version label", () => {
  it("shows Assemble and the version from GET /api/version", async () => {
    db.authenticated = true;
    renderApp("/line");

    expect(await screen.findByText("Assemble v0.1.5")).toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
  });

  it("shows the version string exactly as returned", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/version", () =>
        HttpResponse.json({ version: "main-dff6f48adcb3" }),
      ),
    );
    renderApp("/line");

    expect(
      await screen.findByText("Assemble main-dff6f48adcb3"),
    ).toBeInTheDocument();
    expect(versionLabel("Assemble vmain-dff6f48adcb3")).not.toBeInTheDocument();
  });

  it("shows a version without a leading v unchanged", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/version", () => HttpResponse.json({ version: "dev" })),
    );
    renderApp("/line");

    expect(await screen.findByText("Assemble dev")).toBeInTheDocument();
    expect(versionLabel("Assemble vdev")).not.toBeInTheDocument();
  });

  it("shows a devel version unchanged", async () => {
    db.authenticated = true;
    server.use(
      http.get("/api/version", () => HttpResponse.json({ version: "(devel)" })),
    );
    renderApp("/line");

    expect(await screen.findByText("Assemble (devel)")).toBeInTheDocument();
  });

  it("reads GET /api/version once across page changes", async () => {
    db.authenticated = true;
    let reads = 0;
    server.use(
      http.get("/api/version", () => {
        reads += 1;
        return HttpResponse.json({ version: "v0.1.5" });
      }),
    );
    const user = userEvent.setup();
    renderApp("/line");

    expect(await screen.findByText("Assemble v0.1.5")).toBeInTheDocument();
    expect(reads).toBe(1);

    await user.click(screen.getByRole("link", { name: "Settings" }));
    expect(
      await screen.findByRole("heading", { name: "Settings" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Assemble v0.1.5")).toBeInTheDocument();
    expect(reads).toBe(1);
  });

  it("hides the label while GET /api/version is pending", async () => {
    db.authenticated = true;
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get("/api/version", async () => {
        await gate;
        return HttpResponse.json({ version: "v0.1.5" });
      }),
    );
    renderApp("/line");

    expect(
      await screen.findByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    const sidebar = screen.getByRole("complementary");
    expect(sidebar).not.toHaveTextContent(/Assemble .+/);
    expect(versionLabel("Assemble v0.1.5")).not.toBeInTheDocument();

    release();
    expect(await screen.findByText("Assemble v0.1.5")).toBeInTheDocument();
  });

  it.each([
    ["a network error", () => HttpResponse.error()],
    [
      "401",
      () =>
        HttpResponse.json(
          { error: { code: "unauthenticated", message: "Sign in required" } },
          { status: 401 },
        ),
    ],
    [
      "404",
      () =>
        HttpResponse.json(
          { error: { code: "not_found", message: "not found" } },
          { status: 404 },
        ),
    ],
    [
      "500",
      () =>
        HttpResponse.json(
          { error: { code: "internal", message: "internal error" } },
          { status: 500 },
        ),
    ],
  ] as const)(
    "hides the label on %s and shows no error",
    async (_name, reply) => {
      db.authenticated = true;
      server.use(http.get("/api/version", reply));
      renderApp("/line");

      expect(
        await screen.findByRole("heading", { name: "Line" }),
      ).toBeInTheDocument();
      await waitFor(() => {
        expect(versionLabel("Assemble v0.1.5")).not.toBeInTheDocument();
      });
      expect(screen.getByRole("complementary")).not.toHaveTextContent(
        /Assemble .+/,
      );
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      expect(
        screen.queryByText("Something went wrong"),
      ).not.toBeInTheDocument();
    },
  );

  it("does not call GET /api/version or show the label when signed out", async () => {
    let reads = 0;
    server.use(
      http.get("/api/version", () => {
        reads += 1;
        return HttpResponse.json({ version: "v0.1.5" });
      }),
    );
    renderApp("/sign-in");

    expect(
      await screen.findByRole("heading", { name: "Sign in" }),
    ).toBeInTheDocument();
    expect(versionLabel("Assemble v0.1.5")).not.toBeInTheDocument();
    expect(reads).toBe(0);
  });
});
