import { Link } from "@tanstack/react-router";
import {
  Columns3Icon,
  ListIcon,
  SettingsIcon,
  WaypointsIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import { Logo } from "@/components/logo";
import { UserMenu } from "@/components/user-menu";
import type { User } from "@/lib/api/types";

const links = [
  { to: "/line", label: "Line", icon: WaypointsIcon },
  { to: "/board", label: "Board", icon: Columns3Icon },
  { to: "/items", label: "Items", icon: ListIcon },
  { to: "/settings", label: "Settings", icon: SettingsIcon },
] as const;

export function AppShell({
  user,
  children,
}: {
  user: User;
  children: ReactNode;
}) {
  return (
    <div className="flex min-h-svh flex-col md:grid md:grid-cols-[15rem_minmax(0,1fr)] md:grid-rows-[3.5rem_minmax(0,1fr)]">
      <aside className="border-b border-sidebar-border bg-sidebar text-sidebar-foreground md:col-start-1 md:row-span-2 md:row-start-1 md:border-r md:border-b-0">
        <div className="flex items-center px-4 py-4 md:px-5 md:py-5">
          <Logo />
        </div>
        <nav
          aria-label="Primary"
          className="flex gap-1 overflow-x-auto px-3 pb-3 md:flex-col md:px-3"
        >
          {links.map((link) => {
            const Icon = link.icon;
            return (
              <Link
                key={link.to}
                to={link.to}
                className="flex items-center gap-2 rounded-md px-2.5 py-2 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sidebar-ring"
                activeProps={{
                  className:
                    "bg-sidebar-accent font-medium text-sidebar-accent-foreground",
                }}
                inactiveProps={{
                  className:
                    "text-sidebar-foreground/75 hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                }}
              >
                <Icon className="size-4 shrink-0" />
                {link.label}
              </Link>
            );
          })}
        </nav>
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
