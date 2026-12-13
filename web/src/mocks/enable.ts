import { loginHref, sanitizeRedirect } from "@/lib/redirect";
import { db, demoMcpSessions } from "./db";

export async function enableMocking(): Promise<void> {
  if (import.meta.env.VITE_MOCK_API !== "true") return;

  const { worker } = await import("./browser");
  await worker.start({
    onUnhandledFrame: "bypass",
    quiet: true,
    serviceWorker: { url: "/mockServiceWorker.js" },
  });
  db.mcpSessions = demoMcpSessions();

  if (window.location.pathname !== "/auth/login") return;

  const redirect = sanitizeRedirect(
    new URLSearchParams(window.location.search).get("redirect"),
  );
  await fetch(loginHref(redirect), {
    credentials: "include",
    redirect: "manual",
  });
  window.location.replace(redirect);
  await new Promise<void>(() => {});
}
