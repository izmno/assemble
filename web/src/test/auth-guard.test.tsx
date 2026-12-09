import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { db } from "@/mocks/db";
import { renderApp } from "./render-app";

describe("auth guard", () => {
  it("shows the sign-in page when /api/me is unauthorized", async () => {
    renderApp("/");

    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(link).toHaveAttribute(
      "href",
      expect.stringContaining("/auth/login?redirect="),
    );
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/",
    );
    expect(
      screen.queryByRole("navigation", { name: "Primary" }),
    ).not.toBeInTheDocument();
  });

  it("keeps the requested path on the sign-in link", async () => {
    renderApp("/settings");

    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(decodeURIComponent(link.getAttribute("href") ?? "")).toContain(
      "redirect=/settings",
    );
  });

  it("shows the shell when /api/me returns the user", async () => {
    db.authenticated = true;
    renderApp("/");

    expect(
      await screen.findByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Line" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Board" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Settings" })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Sign in" }),
    ).not.toBeInTheDocument();
  });

  it("renders the not-found page inside the shell", async () => {
    db.authenticated = true;
    renderApp("/missing");

    expect(
      await screen.findByRole("heading", { name: "Page not found" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("navigation", { name: "Primary" }),
    ).toBeInTheDocument();
  });
});
