import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, beforeEach } from "vitest";
import { resetPhoneTabScroll } from "@/lib/phone-tab-scroll";
import { resetReviewSession } from "@/lib/review-session";
import { resetMockDb } from "@/mocks/db";
import { server } from "@/mocks/node";
import { setViewportWidth } from "./viewport";

beforeAll(() => {
  server.listen({ onUnhandledFrame: "error" });
});

beforeEach(() => {
  setViewportWidth(1280);
});

afterEach(() => {
  cleanup();
  server.resetHandlers();
  resetMockDb();
  resetPhoneTabScroll();
  resetReviewSession();
  window.scrollTo(0, 0);
  document.documentElement.style.overflow = "";
  try {
    localStorage.removeItem("assemble.projectFilter");
    localStorage.removeItem("assemble.board.line");
    localStorage.removeItem("assemble.line.page");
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

let testScrollY = 0;
Object.defineProperty(window, "scrollY", {
  configurable: true,
  get: () => testScrollY,
});
window.scrollTo = ((...args: unknown[]) => {
  if (typeof args[0] === "number") {
    testScrollY = Number(args[1] ?? 0);
    return;
  }
  const top = (args[0] as { top?: number } | undefined)?.top;
  testScrollY = Number(top ?? 0);
}) as typeof window.scrollTo;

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
