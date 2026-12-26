import { Link } from "@tanstack/react-router";
import {
  ClipboardCheckIcon,
  Columns3Icon,
  FolderKanbanIcon,
  ListIcon,
  SettingsIcon,
  WaypointsIcon,
} from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { Logo } from "@/components/logo";
import { ReviewBar } from "@/components/review-bar";
import { useReviewView } from "@/components/review-session";
import { UserMenu } from "@/components/user-menu";
import { useWaitingItems } from "@/lib/api/items";
import type { User } from "@/lib/api/types";
import { useVersion } from "@/lib/api/version";
import { reviewNavLabel } from "@/lib/review-queue";

const links = [
  { to: "/review", label: "Review", icon: ClipboardCheckIcon },
  { to: "/line", label: "Line", icon: WaypointsIcon },
  { to: "/board", label: "Board", icon: Columns3Icon },
  { to: "/items", label: "Items", icon: ListIcon },
  { to: "/projects", label: "Projects", icon: FolderKanbanIcon },
  { to: "/settings", label: "Settings", icon: SettingsIcon },
] as const;

export function AppShell({
  user,
  children,
}: {
  user: User;
  children: ReactNode;
}) {
  const version = useVersion().data;
  // Start the waiting-list request after the current page has begun its own
  // loads, so the nav count does not crowd those requests out.
  const [countReady, setCountReady] = useState(false);
  useEffect(() => {
    setCountReady(true);
  }, []);
  const waiting = useWaitingItems({ enabled: countReady });
  const review = useReviewView();
  const reviewLabel = reviewNavLabel(
    waiting.isSuccess ? waiting.data.length : undefined,
  );
  if (review?.inReviewView) {
    return (
      <div className="flex min-h-svh flex-col">
        <ReviewBar />
        <main id="main" className="flex-1 px-5 py-8 md:px-8">
          {children}
        </main>
      </div>
    );
  }
  return (
    <div className="flex min-h-svh flex-col md:grid md:grid-cols-[15rem_minmax(0,1fr)] md:grid-rows-[3.5rem_minmax(0,1fr)]">
      <aside className="flex flex-col border-b border-sidebar-border bg-sidebar text-sidebar-foreground md:col-start-1 md:row-span-2 md:row-start-1 md:border-r md:border-b-0">
        <div className="flex items-center px-4 py-4 md:px-5 md:py-5">
          <Logo />
        </div>
        <div className="flex items-center md:min-h-0 md:flex-1 md:flex-col md:items-stretch">
          <nav
            aria-label="Primary"
            className="flex min-w-0 flex-1 gap-1 overflow-x-auto px-3 pb-3 max-md:gap-0 max-md:px-1 md:flex-none md:flex-col md:px-3"
          >
            {links.map((link) => {
              const Icon = link.icon;
              return (
                <Link
                  key={link.to}
                  to={link.to}
                  className="flex shrink-0 items-center gap-2 rounded-md px-2.5 py-2 text-sm whitespace-nowrap focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sidebar-ring max-md:px-1.5"
                  activeProps={{
                    className:
                      "bg-sidebar-accent font-medium text-sidebar-accent-foreground",
                  }}
                  inactiveProps={{
                    className:
                      "text-sidebar-foreground/75 hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                  }}
                >
                  <Icon className="size-4 shrink-0 max-md:hidden" />
                  {link.to === "/review" ? reviewLabel : link.label}
                </Link>
              );
            })}
          </nav>
          {version ? (
            <p className="shrink-0 px-3 pb-3 text-xs text-sidebar-foreground/75 max-md:px-2 md:mt-auto md:px-5 md:pb-5">
              Assemble {version}
            </p>
          ) : null}
        </div>
      </aside>
      <header className="flex h-14 items-center justify-end border-b px-4 md:col-start-2 md:row-start-1">
        <UserMenu user={user} />
      </header>
      <main
        id="main"
        className="flex-1 px-5 py-8 md:col-start-2 md:row-start-2 md:px-8"
      >
        {children}
      </main>
    </div>
  );
}
