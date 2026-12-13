import { AlertDialog, Dialog } from "radix-ui";
import { type FormEvent, type ReactNode, useRef, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  useApiKeys,
  useCreateApiKey,
  useDeleteApiKey,
} from "@/lib/api/api-keys";
import { ApiError } from "@/lib/api/errors";
import type { ApiKey } from "@/lib/api/types";
import { formatDate } from "@/lib/format";
import { formatRelativeTime } from "@/lib/relative-time";

const limitMessage = "You have 10 of 10 keys. Delete one to create another.";
const nameMessage = "Name must be 1 to 64 characters.";
const copyFailedMessage = "Copy failed. Select the key and copy it yourself.";
const overlay = "fixed inset-0 z-40 bg-foreground/20";
const frame =
  "fixed top-1/2 left-1/2 z-50 w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 text-popover-foreground shadow-lg ring-1 ring-foreground/10";
const cell = "block sm:table-cell sm:py-2 sm:pr-3";

function errorText(error: unknown, fallback: string) {
  return error instanceof Error && error.message ? error.message : fallback;
}

function Alert({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} role="alert" className="text-sm text-destructive">
      {children}
    </p>
  );
}

export function ApiKeysCard() {
  const keys = useApiKeys();
  const createButton = useRef<HTMLButtonElement>(null);
  const deleteButtons = useRef(new Map<string, HTMLButtonElement>());
  const restoreDelete = useRef<string | null>(null);
  const revealing = useRef(false);
  const [createOpen, setCreateOpen] = useState(false);
  // The secret lives only here, while the show-once dialog is open.
  const [secret, setSecret] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<ApiKey | null>(null);
  const list = keys.data ?? [];
  const atLimit = list.length >= 10;
  const focusCreate = () => createButton.current?.focus();

  return (
    <Card>
      <CardHeader>
        <CardTitle>API keys</CardTitle>
        <CardDescription>
          Keys let scripts and tools use the Assemble API as you. Treat them
          like passwords.
        </CardDescription>
        <CardAction>
          <Button
            ref={createButton}
            type="button"
            disabled={atLimit}
            onClick={() => setCreateOpen(true)}
          >
            Create key
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        {keys.isPending ? (
          <p role="status">Loading API keys…</p>
        ) : keys.isError ? (
          <div role="alert" className="flex flex-col items-start gap-3">
            <p>{errorText(keys.error, "Could not load your API keys.")}</p>
            <Button
              type="button"
              variant="outline"
              onClick={() => void keys.refetch()}
            >
              Retry
            </Button>
          </div>
        ) : list.length === 0 ? (
          <p>You have no API keys yet.</p>
        ) : (
          <KeyTable
            keys={list}
            onDelete={(apiKey) => {
              restoreDelete.current = apiKey.id;
              setDeleting(apiKey);
            }}
            buttonRef={(id, node) => {
              if (node) deleteButtons.current.set(id, node);
              else deleteButtons.current.delete(id);
            }}
          />
        )}
        {!keys.isPending && !keys.isError && atLimit ? (
          <p className="mt-3 text-sm text-muted-foreground">{limitMessage}</p>
        ) : null}
      </CardContent>
      <CreateKeyDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(value) => {
          revealing.current = true;
          setSecret(value);
          setCreateOpen(false);
        }}
        onCloseAutoFocus={(event) => {
          if (!revealing.current) return;
          event.preventDefault();
          queueMicrotask(() => {
            revealing.current = false;
          });
        }}
      />
      <ShowKeyDialog
        secret={secret}
        onDone={() => setSecret(null)}
        restoreFocus={focusCreate}
      />
      <DeleteKeyDialog
        apiKey={deleting}
        onOpenChange={(open) => {
          if (!open) setDeleting(null);
        }}
        onFinished={focusCreate}
        onRestoreFocus={() => {
          const id = restoreDelete.current;
          if (id) deleteButtons.current.get(id)?.focus();
        }}
      />
    </Card>
  );
}

function KeyTable({
  keys,
  onDelete,
  buttonRef,
}: {
  keys: ApiKey[];
  onDelete: (apiKey: ApiKey) => void;
  buttonRef: (id: string, node: HTMLButtonElement | null) => void;
}) {
  return (
    <table aria-label="API keys" className="block w-full sm:table">
      <thead className="hidden sm:table-header-group">
        <tr className="text-left text-muted-foreground">
          <th className="pb-2 font-medium">Name</th>
          <th className="pb-2 font-medium">Key</th>
          <th className="pb-2 font-medium">Created</th>
          <th className="pb-2 font-medium">Last used</th>
          <th className="sr-only">Actions</th>
        </tr>
      </thead>
      <tbody className="block sm:table-row-group">
        {keys.map((apiKey) => (
          <tr
            key={apiKey.id}
            className="block border-b border-border py-3 last:border-b-0 sm:table-row sm:border-0"
          >
            <td className={cell}>{apiKey.name}</td>
            <td className={`${cell} font-mono`}>{apiKey.prefix}...</td>
            <td className={cell}>
              <time dateTime={apiKey.createdAt}>
                {formatDate(apiKey.createdAt)}
              </time>
            </td>
            <td className={cell}>
              {apiKey.lastUsedAt
                ? formatRelativeTime(apiKey.lastUsedAt)
                : "Never"}
            </td>
            <td className={`${cell} sm:text-right`}>
              <Button
                ref={(node) => buttonRef(apiKey.id, node)}
                type="button"
                variant="outline"
                aria-label={`Delete ${apiKey.name}`}
                onClick={() => onDelete(apiKey)}
              >
                Delete
              </Button>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function CreateKeyDialog({
  open,
  onOpenChange,
  onCreated,
  onCloseAutoFocus,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (secret: string) => void;
  onCloseAutoFocus: (event: Event) => void;
}) {
  const create = useCreateApiKey();
  const [name, setName] = useState("");
  const [nameError, setNameError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    setName("");
    setNameError(null);
    setFormError(null);
  }

  function fail(error: unknown) {
    if (error instanceof ApiError && error.status === 401) return;
    if (error instanceof ApiError && error.status === 400) {
      setNameError(error.message);
      return;
    }
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.code === "limit_reached"
    ) {
      setFormError(limitMessage);
      return;
    }
    setFormError(errorText(error, "Could not create the API key."));
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = name.trim();
    if ([...trimmed].length < 1 || [...trimmed].length > 64) {
      setNameError(nameMessage);
      setFormError(null);
      return;
    }
    setNameError(null);
    setFormError(null);
    create.mutate(trimmed, {
      onSuccess: (created) => {
        const value = created.secret;
        create.reset();
        onCreated(value);
      },
      onError: fail,
    });
  }

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className={overlay} />
        <Dialog.Content className={frame} onCloseAutoFocus={onCloseAutoFocus}>
          <Dialog.Title className="text-base font-medium">
            Create API key
          </Dialog.Title>
          <Dialog.Description className="mt-2 text-sm text-muted-foreground">
            Give the key a name so you can find it again, for example the tool
            that uses it.
          </Dialog.Description>
          <form className="mt-4 flex flex-col gap-3" onSubmit={submit}>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="api-key-name">Name</Label>
              <Input
                id="api-key-name"
                value={name}
                autoComplete="off"
                aria-invalid={nameError ? true : undefined}
                aria-describedby={nameError ? "api-key-name-error" : undefined}
                onChange={(event) => setName(event.target.value)}
              />
              {nameError ? (
                <Alert id="api-key-name-error">{nameError}</Alert>
              ) : null}
            </div>
            {formError ? <Alert>{formError}</Alert> : null}
            <div className="mt-2 flex justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={create.isPending}>
                {create.isPending ? "Creating…" : "Create key"}
              </Button>
            </div>
          </form>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function ShowKeyDialog({
  secret,
  onDone,
  restoreFocus,
}: {
  secret: string | null;
  onDone: () => void;
  restoreFocus: () => void;
}) {
  const copyButton = useRef<HTMLButtonElement>(null);
  const [copied, setCopied] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);

  function finish() {
    setCopied(false);
    setCopyFailed(false);
    onDone();
  }

  async function copy() {
    if (!secret) return;
    try {
      await navigator.clipboard.writeText(secret);
      setCopied(true);
      setCopyFailed(false);
    } catch {
      setCopied(false);
      setCopyFailed(true);
    }
  }

  return (
    <Dialog.Root
      open={secret !== null}
      onOpenChange={(next) => {
        if (!next) finish();
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className={overlay} />
        <Dialog.Content
          className={frame}
          onEscapeKeyDown={(event) => event.preventDefault()}
          onPointerDownOutside={(event) => event.preventDefault()}
          onInteractOutside={(event) => event.preventDefault()}
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            copyButton.current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            restoreFocus();
          }}
        >
          <Dialog.Title className="text-base font-medium">
            Your new API key
          </Dialog.Title>
          <Dialog.Description asChild>
            <div
              role="note"
              className="mt-3 flex gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
            >
              <span aria-hidden="true" className="font-medium">
                !
              </span>
              <p>
                Copy this key now. For your safety it will not be shown again.
                Anyone with this key can use Assemble as you.
              </p>
            </div>
          </Dialog.Description>
          <div className="mt-3 flex items-start gap-2">
            <code className="min-w-0 flex-1 overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-sm break-all select-all">
              {secret}
            </code>
            <Button ref={copyButton} type="button" onClick={() => void copy()}>
              {copied ? "Copied" : "Copy"}
            </Button>
          </div>
          {copyFailed ? <Alert>{copyFailedMessage}</Alert> : null}
          <div className="mt-4 flex justify-end">
            <Button type="button" onClick={finish}>
              Done
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function DeleteKeyDialog({
  apiKey,
  onOpenChange,
  onFinished,
  onRestoreFocus,
}: {
  apiKey: ApiKey | null;
  onOpenChange: (open: boolean) => void;
  onFinished: () => void;
  onRestoreFocus: () => void;
}) {
  const remove = useDeleteApiKey();
  const finished = useRef(false);
  const id = apiKey?.id ?? "";
  const [seen, setSeen] = useState(id);
  const [message, setMessage] = useState<string | null>(null);
  if (seen !== id) {
    setSeen(id);
    setMessage(null);
  }

  function closeDone() {
    finished.current = true;
    onOpenChange(false);
  }

  function fail(error: unknown) {
    if (error instanceof ApiError && error.status === 401) return;
    if (error instanceof ApiError && error.status === 404) {
      toast.error("This API key no longer exists.");
      closeDone();
      return;
    }
    setMessage(errorText(error, "Could not delete the API key."));
  }

  return (
    <AlertDialog.Root
      open={apiKey !== null}
      onOpenChange={(next) => {
        if (!next) onOpenChange(false);
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Overlay className={overlay} />
        <AlertDialog.Content
          className={frame}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (finished.current) {
              finished.current = false;
              onFinished();
              return;
            }
            onRestoreFocus();
          }}
        >
          {apiKey ? (
            <>
              <AlertDialog.Title className="text-base font-medium">
                {`Delete API key "${apiKey.name}"?`}
              </AlertDialog.Title>
              <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
                Anything that uses this key stops working immediately. This
                cannot be undone.
              </AlertDialog.Description>
              {message ? <Alert>{message}</Alert> : null}
              <div className="mt-4 flex justify-end gap-2">
                <AlertDialog.Cancel asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </AlertDialog.Cancel>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={remove.isPending}
                  onClick={() => {
                    setMessage(null);
                    remove.mutate(apiKey.id, {
                      onSuccess: () => {
                        toast.success("API key deleted");
                        closeDone();
                      },
                      onError: fail,
                    });
                  }}
                >
                  Delete key
                </Button>
              </div>
            </>
          ) : null}
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
