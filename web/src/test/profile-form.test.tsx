import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw/http";
import { describe, expect, it } from "vitest";
import { db } from "@/mocks/db";
import { server } from "@/mocks/node";
import { renderApp } from "./render-app";

describe("profile form", () => {
  it("updates the display name and rolls it into the shell", async () => {
    db.authenticated = true;
    const user = userEvent.setup();
    renderApp("/settings");

    const input = await screen.findByLabelText("Display name");
    expect(input).toHaveValue("Ada Lovelace");
    expect(screen.getByText("ada@assemble.dev")).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "Grace Hopper");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Display name updated")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Grace Hopper account menu/ }),
    ).toBeInTheDocument();
  });

  it("shows the new name before the request finishes", async () => {
    db.authenticated = true;
    let release = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.patch("/api/me", async ({ request }) => {
        const body = (await request.json()) as { displayName?: unknown };
        await gate;
        if (typeof body.displayName === "string") {
          db.user = { ...db.user, displayName: body.displayName };
        }
        return HttpResponse.json(db.user);
      }),
    );
    const user = userEvent.setup();
    renderApp("/settings");

    const input = await screen.findByLabelText("Display name");
    await user.clear(input);
    await user.type(input, "Grace Hopper");
    const pending = user.click(screen.getByRole("button", { name: "Save" }));
    expect(
      await screen.findByRole("button", { name: /Grace Hopper account menu/ }),
    ).toBeInTheDocument();
    release();
    await pending;
    expect(await screen.findByText("Display name updated")).toBeInTheDocument();
  });

  it("rejects an empty display name without calling the API", async () => {
    db.authenticated = true;
    let patches = 0;
    server.use(
      http.patch("/api/me", () => {
        patches += 1;
        return HttpResponse.json(db.user);
      }),
    );
    const user = userEvent.setup();
    renderApp("/settings");

    const input = await screen.findByLabelText("Display name");
    await user.clear(input);
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Display name is required",
    );
    expect(patches).toBe(0);
  });

  it("rolls back and toasts when the API rejects the name", async () => {
    db.authenticated = true;
    server.use(
      http.patch("/api/me", () =>
        HttpResponse.json(
          {
            error: { code: "invalid", message: "Display name is not allowed" },
          },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderApp("/settings");

    const input = await screen.findByLabelText("Display name");
    await user.clear(input);
    await user.type(input, "Grace Hopper");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(
      await screen.findByText("Display name is not allowed"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Ada Lovelace account menu/ }),
    ).toBeInTheDocument();
  });
});
