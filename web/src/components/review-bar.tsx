import { ChevronLeftIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { useState } from "react";
import { itemHeadingText } from "@/components/item-number";
import { useReviewView } from "@/components/review-session";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { resultLabel } from "@/lib/review-session";
import { usePhoneScreen } from "@/lib/use-phone-screen";

export function ReviewBar() {
  const view = useReviewView();
  const phone = usePhoneScreen();
  const [listOpen, setListOpen] = useState(false);
  if (!view?.inReviewView || !view.session) {
    return null;
  }
  if (!view.onEndPage && view.position == null) {
    return null;
  }
  const total = view.session.entries.length;
  const position = view.position;
  const handled = view.entry != null && view.entry.result !== "open";
  const positionLabel = view.onEndPage
    ? "Review finished"
    : phone
      ? `${position} of ${total}`
      : `Reviewing ${position} of ${total}`;
  const forwardLabel = handled ? "Next" : "Skip";
  const previousDisabled =
    !view.onEndPage && (position == null || position <= 1);

  const list = (
    <ul className="flex max-h-[70dvh] flex-col gap-1 overflow-y-auto p-2">
      {view.session.entries.map((entry, index) => (
        <li key={entry.itemId}>
          <button
            type="button"
            className="flex w-full flex-col items-start gap-0.5 rounded-lg px-3 py-2 text-left hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            onClick={() => {
              setListOpen(false);
              void view.openPosition(index + 1);
            }}
          >
            <span className="font-medium">
              {itemHeadingText(entry.number, entry.title)}
            </span>
            <span className="text-sm text-muted-foreground">
              {resultLabel(entry)}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );

  return (
    <>
      <nav
        aria-label="Review"
        className="flex min-h-14 items-center gap-2 bg-sidebar px-3 py-2 text-sidebar-foreground md:px-5"
      >
        {phone ? (
          <Button
            ref={view.exitButtonRef}
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Exit review"
            className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
            onClick={() => view.requestLeave("exit")}
          >
            <XIcon aria-hidden="true" />
          </Button>
        ) : (
          <Button
            ref={view.exitButtonRef}
            type="button"
            variant="ghost"
            className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
            onClick={() => view.requestLeave("exit")}
          >
            Exit review
          </Button>
        )}
        <button
          type="button"
          aria-live="polite"
          className="min-w-0 flex-1 truncate text-center text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sidebar-ring"
          onClick={() => setListOpen(true)}
        >
          {positionLabel}
        </button>
        {phone ? (
          <>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label="Previous"
              disabled={previousDisabled}
              className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
              onClick={() => void view.previous()}
            >
              <ChevronLeftIcon aria-hidden="true" />
            </Button>
            {view.onEndPage ? null : (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={forwardLabel}
                className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
                onClick={() => void (handled ? view.next() : view.skip())}
              >
                <ChevronRightIcon aria-hidden="true" />
              </Button>
            )}
          </>
        ) : (
          <>
            <Button
              type="button"
              variant="ghost"
              disabled={previousDisabled}
              className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
              onClick={() => void view.previous()}
            >
              Previous
            </Button>
            {view.onEndPage ? null : (
              <Button
                type="button"
                variant="ghost"
                className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
                onClick={() => void (handled ? view.next() : view.skip())}
              >
                {forwardLabel}
              </Button>
            )}
          </>
        )}
      </nav>
      {phone ? (
        <Sheet open={listOpen} onOpenChange={setListOpen}>
          <SheetContent aria-label="Review list">
            <SheetTitle className="px-4 pt-4">Review list</SheetTitle>
            {list}
          </SheetContent>
        </Sheet>
      ) : (
        <Dialog open={listOpen} onOpenChange={setListOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Review list</DialogTitle>
              <DialogDescription className="sr-only">
                Items in this review.
              </DialogDescription>
            </DialogHeader>
            {list}
          </DialogContent>
        </Dialog>
      )}
      <Dialog
        open={view.leaveOpen}
        onOpenChange={(open) => {
          if (!open) view.cancelLeave();
        }}
      >
        <DialogContent
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            view.exitButtonRef.current?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>Leave review?</DialogTitle>
            <DialogDescription>Unsent text will be dropped.</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={view.cancelLeave}>
              Stay
            </Button>
            <Button type="button" onClick={view.confirmLeave}>
              Leave review
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
