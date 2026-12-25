import { Link } from "@tanstack/react-router";

const inboxLink =
  "inline-flex w-fit items-center gap-2 rounded-md text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export function InboxRow({
  waiting,
  takes,
}: {
  waiting: number | null;
  takes: string | null;
}) {
  return (
    <section
      aria-label="Inbox"
      className="flex w-full min-w-0 flex-col gap-2 rounded-xl bg-card p-4 text-card-foreground ring-1 ring-foreground/10"
    >
      <h2 className="text-base font-medium">Inbox</h2>
      {waiting === null ? null : <p className="text-sm">{waiting} waiting</p>}
      {takes ? <p className="text-sm">{takes} takes these.</p> : null}
      <Link
        to="/board"
        search={{ stationId: "inbox", project: "all" }}
        className={inboxLink}
      >
        Open Inbox
      </Link>
    </section>
  );
}
