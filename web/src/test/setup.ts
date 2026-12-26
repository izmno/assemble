import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterAll, afterEach, beforeAll } from "vitest";
import { resetReviewSession } from "@/lib/review-session";
import { resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";

beforeAll(() => {
  server.listen({ onUnhandledFrame: "error" });
});

afterEach(() => {
  cleanup();
  server.resetHandlers();
  resetMockDb();
  resetReviewSession();
  try {
    localStorage.removeItem("assemble.projectFilter");
  } catch {
    // Storage can be blocked in some environments.
  }
});

afterAll(() => {
  server.close();
});

// jsdom has no EventSource. A quiet stand-in keeps the signed-in shell from
// throwing, and from opening a real stream, when a test does not replace it.
class IdleEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  readonly url: string;
  readyState = IdleEventSource.OPEN;
  onopen: ((event: Event) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(url: string | URL) {
    this.url = String(url);
  }

  addEventListener() {
    return undefined;
  }

  removeEventListener() {
    return undefined;
  }

  close() {
    this.readyState = IdleEventSource.CLOSED;
  }
}

globalThis.EventSource = IdleEventSource as unknown as typeof EventSource;

if (typeof window.matchMedia !== "function") {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => undefined,
      removeListener: () => undefined,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      dispatchEvent: () => false,
    }),
  });
}
