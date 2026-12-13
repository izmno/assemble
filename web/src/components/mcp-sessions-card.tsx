import { AlertDialog } from "radix-ui";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { ApiError } from "@/lib/api/errors";
import { useEndMcpSession, useMcpSessions } from "@/lib/api/mcp-sessions";
import type { McpSession } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { formatRelativeTime } from "@/lib/relative-time";

const overlay = "fixed inset-0 z-40 bg-foreground/20";
const frame =
  "fixed top-1/2 left-1/2 z-50 w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 text-popover-foreground shadow-lg ring-1 ring-foreground/10";

type DisconnectTarget = { id: string; name: string };

function shownName(clientName: string) {
  const trimmed = clientName.trim();
  return trimmed.length > 0 ? trimmed : "Unknown client";
}

function shownVersion(clientVersion: string | null) {
  if (clientVersion === null) return null;
  const trimmed = clientVersion.trim();
  return trimmed.length > 0 ? trimmed : null;
}

function useRelativeClock() {
  const [, setTick] = useState(0);
  useEffect(() => {
    const id = window.setInterval(() => setTick((tick) => tick + 1), 30_000);
    return () => window.clearInterval(id);
  }, []);
}

export function McpSessionsCard() {
  const query = useMcpSessions();
  const titleRef = useRef<HTMLDivElement>(null);
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const restoreId = useRef<string | null>(null);
  const [target, setTarget] = useState<DisconnectTarget | null>(null);
  useRelativeClock();
  const loaded = query.data !== undefined;
  const unauthorized =
    query.isError &&
    query.error instanceof ApiError &&
    query.error.status === 401;

  return (
    <Card>
      <CardHeader>
        <CardTitle ref={titleRef} tabIndex={-1} role="heading" aria-level={2}>
          MCP sessions
        </CardTitle>
        <CardDescription>
          AI tools connected to your account. Names are reported by the tool and
          are not verified.
        </CardDescription>
        {loaded ? (
          <p className="text-sm text-muted-foreground">
            {`Updated ${formatRelativeTime(new Date(query.dataUpdatedAt).toISOString())}`}
          </p>
        ) : null}
      </CardHeader>
      <CardContent>
        {query.isPending ? (
          <LoadingRows />
        ) : query.isError && query.data === undefined ? (
          unauthorized ? null : (
            <LoadError onRetry={() => void query.refetch()} />
          )
        ) : query.data && query.data.length > 0 ? (
          <ul aria-label="MCP sessions" className="m-0 list-none p-0">
            {query.data.map((session) => (
              <SessionRow
                key={session.id}
                session={session}
                buttonRef={(node) => {
                  if (node) buttons.current.set(session.id, node);
                  else buttons.current.delete(session.id);
                }}
                onDisconnect={() => {
                  restoreId.current = session.id;
                  setTarget({
                    id: session.id,
                    name: shownName(session.clientName),
                  });
                }}
              />
            ))}
          </ul>
        ) : (
          <EmptySessions />
        )}
      </CardContent>
      <DisconnectDialog
        target={target}
        onOpenChange={(open) => {
          if (!open) setTarget(null);
        }}
        onClosed={(removed) => {
          if (removed) {
            titleRef.current?.focus();
            return;
          }
          const id = restoreId.current;
          if (id) buttons.current.get(id)?.focus();
        }}
      />
    </Card>
  );
}

function LoadingRows() {
  return (
    <>
      <div aria-hidden="true" className="flex flex-col gap-3">
        <div className="h-12 animate-pulse rounded-md bg-muted" />
        <div className="h-12 animate-pulse rounded-md bg-muted" />
      </div>
      <p role="status" className="sr-only">
        Loading MCP sessions
      </p>
    </>
  );
}

function LoadError({ onRetry }: { onRetry: () => void }) {
  return (
    <div role="alert" className="flex flex-col items-start gap-3">
      <p>Could not load MCP sessions.</p>
      <Button type="button" variant="outline" onClick={onRetry}>
        Retry
      </Button>
    </div>
  );
}

function EmptySessions() {
  return (
    <>
      <p>No MCP sessions yet.</p>
      <p className="mt-1 text-muted-foreground">
        When an AI tool connects to Assemble's MCP server and you approve it, it
        will show up here.
      </p>
    </>
  );
}

function SessionRow({
  session,
  onDisconnect,
  buttonRef,
}: {
  session: McpSession;
  onDisconnect: () => void;
  buttonRef: (node: HTMLButtonElement | null) => void;
}) {
  const name = shownName(session.clientName);
  const version = shownVersion(session.clientVersion);
  const active = session.status === "active";
  return (
    <li className="flex flex-col gap-3 border-b border-border py-3 last:border-b-0 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <p>
          <span title="Reported by the tool">{name}</span>
          {version ? (
            <span className="ml-2 text-muted-foreground">{version}</span>
          ) : null}
        </p>
        <p className="mt-1 text-muted-foreground">
          <time
            dateTime={session.connectedAt}
            title={new Date(session.connectedAt).toLocaleString()}
          >
            {`Connected ${formatLastSaved(session.connectedAt)}`}
          </time>
          <span aria-hidden="true"> · </span>
          <time
            dateTime={session.lastActivityAt}
            title={new Date(session.lastActivityAt).toLocaleString()}
          >
            {`last activity ${formatRelativeTime(session.lastActivityAt)}`}
          </time>
        </p>
      </div>
      <div className="flex items-center gap-3 sm:shrink-0">
        <span className="inline-flex items-center gap-2">
          <span
            aria-hidden="true"
            className={`size-2 rounded-full ${active ? "bg-emerald-600" : "bg-muted-foreground/40"}`}
          />
          {active ? "Active" : "Idle"}
        </span>
        <Button
          ref={buttonRef}
          type="button"
          variant="outline"
          aria-label={`Disconnect ${name}`}
          onClick={onDisconnect}
        >
          Disconnect
        </Button>
      </div>
    </li>
  );
}

function DisconnectDialog({
  target,
  onOpenChange,
  onClosed,
}: {
  target: DisconnectTarget | null;
  onOpenChange: (open: boolean) => void;
  onClosed: (removed: boolean) => void;
}) {
  const end = useEndMcpSession();
  const removed = useRef(false);
  const id = target?.id ?? "";
  const seen = useRef(id);
  if (seen.current !== id) {
    seen.current = id;
    if (id) removed.current = false;
  }

  function finish(toTitle: boolean) {
    removed.current = toTitle;
    onOpenChange(false);
  }

  function fail(error: unknown) {
    if (error instanceof ApiError && error.status === 401) return;
    if (error instanceof ApiError && error.status === 404) {
      toast.info("Already disconnected");
      finish(true);
      return;
    }
    toast.error("Could not disconnect. Try again.");
    finish(false);
  }

  return (
    <AlertDialog.Root
      open={target !== null}
      onOpenChange={(next) => {
        if (!next && end.isPending) return;
        onOpenChange(next);
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Overlay className={overlay} />
        <AlertDialog.Content
          className={frame}
          onEscapeKeyDown={(event) => {
            if (end.isPending) event.preventDefault();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            const toTitle = removed.current;
            removed.current = false;
            onClosed(toTitle);
          }}
        >
          {target ? (
            <>
              <AlertDialog.Title className="text-base font-medium">
                {`Disconnect ${target.name}?`}
              </AlertDialog.Title>
              <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
                It loses access right away and must be approved again before it
                can reconnect.
              </AlertDialog.Description>
              <div className="mt-4 flex justify-end gap-2">
                <AlertDialog.Cancel asChild>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={end.isPending}
                  >
                    Cancel
                  </Button>
                </AlertDialog.Cancel>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={end.isPending}
                  onClick={() => {
                    end.mutate(target.id, {
                      onSuccess: () => {
                        toast.success(`Disconnected ${target.name}`);
                        finish(true);
                      },
                      onError: fail,
                    });
                  }}
                >
                  {end.isPending ? "Disconnecting…" : "Disconnect"}
                </Button>
              </div>
            </>
          ) : null}
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
