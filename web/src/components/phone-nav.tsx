import { Link, useRouterState } from "@tanstack/react-router";
import { MenuIcon, XIcon } from "lucide-react";
import { Dialog as DialogPrimitive } from "radix-ui";
import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { Logo } from "@/components/logo";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import { useLogout } from "@/lib/api/me";
import type { User } from "@/lib/api/types";
import { initials } from "@/lib/initials";
import { navLinks } from "@/lib/nav-links";
import { reviewMenuCount, reviewNavLabel } from "@/lib/review-queue";

export function PhoneNav({
  user,
  waitingCount,
  version,
}: {
  user: User;
  waitingCount: number | undefined;
  version: string | null | undefined;
}) {
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  });
  const onReviewPage = pathname === "/review";
  const [open, setOpen] = useState(false);
  const menuButtonRef = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);
  const menuId = useId();
  const reviewLabel = reviewNavLabel(waitingCount);
  const menuCount = reviewMenuCount(waitingCount);

  useEffect(() => {
    if (pathname) setOpen(false);
  }, [pathname]);

  useLayoutEffect(() => {
    if (wasOpen.current && !open) {
      menuButtonRef.current?.focus();
    }
    wasOpen.current = open;
  }, [open]);

  return (
    <>
      <header
        data-slot="phone-top-bar"
        className={`flex h-14 items-center gap-2 border-b border-sidebar-border bg-sidebar px-3 text-sidebar-foreground transition-none ${
          open ? "invisible" : ""
        }`}
      >
        <Logo className="min-w-0 shrink" />
        <div className="ml-auto flex shrink-0 items-center gap-1">
          {onReviewPage ? null : (
            <Link
              to="/review"
              className="inline-flex h-8 items-center rounded-md px-2 text-sm whitespace-nowrap focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sidebar-ring"
            >
              {reviewLabel}
            </Link>
          )}
          <Button
            ref={menuButtonRef}
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Menu"
            aria-expanded={open}
            aria-haspopup="dialog"
            aria-controls={menuId}
            className="text-sidebar-foreground transition-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
            onClick={() => setOpen(true)}
          >
            <MenuIcon aria-hidden="true" />
          </Button>
        </div>
      </header>
      <DialogPrimitive.Root open={open} onOpenChange={setOpen}>
        <DialogPrimitive.Portal>
          <DialogPrimitive.Overlay
            data-slot="phone-menu-overlay"
            className="fixed inset-0 z-50 bg-black/40"
          />
          <DialogPrimitive.Content
            id={menuId}
            data-slot="phone-menu"
            aria-describedby={undefined}
            className="fixed inset-y-0 right-0 z-50 flex h-dvh w-[min(20rem,calc(100%-3rem))] flex-col overflow-y-auto bg-sidebar text-sidebar-foreground ring-1 ring-foreground/10"
            onCloseAutoFocus={(event) => {
              event.preventDefault();
              menuButtonRef.current?.focus();
            }}
          >
            <DialogPrimitive.Title className="sr-only">
              Menu
            </DialogPrimitive.Title>
            <div className="flex h-14 shrink-0 items-center justify-between px-3">
              <Logo />
              <DialogPrimitive.Close asChild>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  aria-label="Close"
                  className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
                >
                  <XIcon aria-hidden="true" />
                </Button>
              </DialogPrimitive.Close>
            </div>
            <nav aria-label="Primary" className="flex flex-col px-2">
              {navLinks.map((link) => {
                const current =
                  pathname === link.to || pathname.startsWith(`${link.to}/`);
                return (
                  <Link
                    key={link.to}
                    to={link.to}
                    aria-current={current ? "page" : undefined}
                    className={`flex h-12 items-center justify-between gap-3 rounded-md px-3 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sidebar-ring ${
                      current
                        ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground"
                        : "text-sidebar-foreground/75 hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
                    }`}
                    onClick={() => setOpen(false)}
                  >
                    <span>{link.label}</span>
                    {link.to === "/review" && menuCount ? (
                      <>
                        {" "}
                        <span>{menuCount}</span>
                      </>
                    ) : null}
                  </Link>
                );
              })}
            </nav>
            <PhoneMenuAccount user={user} />
            {version ? (
              <p
                data-slot="phone-menu-version"
                className="mt-auto px-5 py-4 text-xs text-sidebar-foreground/75"
              >
                {version}
              </p>
            ) : null}
          </DialogPrimitive.Content>
        </DialogPrimitive.Portal>
      </DialogPrimitive.Root>
    </>
  );
}

function PhoneMenuAccount({ user }: { user: User }) {
  const logout = useLogout();

  return (
    <div className="mt-2 border-t border-sidebar-border px-3 py-3">
      <div className="flex items-center gap-2 px-2 py-1">
        <Avatar size="sm">
          {user.avatarUrl ? <AvatarImage src={user.avatarUrl} alt="" /> : null}
          <AvatarFallback>{initials(user.displayName)}</AvatarFallback>
        </Avatar>
        <div className="min-w-0">
          <p className="truncate text-sm font-medium">{user.displayName}</p>
          <p className="truncate text-xs text-sidebar-foreground/75">
            {user.email}
          </p>
        </div>
      </div>
      <Button
        type="button"
        variant="ghost"
        disabled={logout.isPending}
        className="mt-1 h-12 w-full justify-start px-3 text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
        onClick={() => {
          logout.mutate(undefined, {
            onError: (error) => {
              if (error instanceof ApiError && error.status === 401) return;
              toast.error(
                error instanceof Error ? error.message : "Could not log out",
              );
            },
          });
        }}
      >
        {logout.isPending ? "Signing out…" : "Log out"}
      </Button>
    </div>
  );
}
