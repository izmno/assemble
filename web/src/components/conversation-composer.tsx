import { cn } from "cn";
import { ArrowUpIcon } from "lucide-react";
import {
  type KeyboardEvent,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { MarkdownView } from "@/components/markdown-view";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";

export type ComposerKind = "comment" | "question";

const MAX_LINES = 8;

export function composerFieldRows(value: string): number {
  if (value === "") return 1;
  return Math.min(MAX_LINES, Math.max(1, value.split("\n").length));
}

function fitComposerField(node: HTMLTextAreaElement) {
  node.style.height = "auto";
  const style = getComputedStyle(node);
  const lineHeight = Number.parseFloat(style.lineHeight);
  const padding =
    Number.parseFloat(style.paddingTop) +
    Number.parseFloat(style.paddingBottom);
  const maxHeight =
    Number.isFinite(lineHeight) && lineHeight > 0
      ? lineHeight * MAX_LINES + (Number.isFinite(padding) ? padding : 0)
      : node.scrollHeight;
  const next = node.scrollHeight;
  if (next <= 0) return;
  node.style.height = `${Math.min(next, maxHeight)}px`;
  node.style.overflowY = next > maxHeight ? "auto" : "hidden";
}

function GrowingComposerField({
  id,
  value,
  placeholder,
  onChange,
  onKeyDown,
}: {
  id: string;
  value: string;
  placeholder: string;
  onChange: (value: string) => void;
  onKeyDown: (event: KeyboardEvent<HTMLTextAreaElement>) => void;
}) {
  const field = useRef<HTMLTextAreaElement>(null);
  const rows = composerFieldRows(value);

  useLayoutEffect(() => {
    const node = field.current;
    if (!node) return;
    fitComposerField(node);
  });

  return (
    <textarea
      ref={field}
      id={id}
      rows={rows}
      value={value}
      placeholder={placeholder}
      aria-label="Message"
      className="max-h-[calc(8lh+1rem)] min-h-[calc(1lh+1rem)] w-full resize-none overflow-hidden bg-transparent px-2.5 py-2 text-base leading-6 outline-none placeholder:text-muted-foreground field-sizing-content md:text-sm"
      onChange={(event) => onChange(event.target.value)}
      onKeyDown={onKeyDown}
    />
  );
}

export function ConversationComposer({
  kind,
  text,
  pending,
  error,
  onKindChange,
  onTextChange,
  onSend,
}: {
  kind: ComposerKind;
  text: string;
  pending: boolean;
  error: string | null;
  onKindChange: (kind: ComposerKind) => void;
  onTextChange: (value: string) => void;
  onSend: () => void;
}) {
  const messageId = useId();
  const [preview, setPreview] = useState(false);
  const blank = text.trim() === "";
  const asking = kind === "question";

  function send() {
    if (blank || pending) return;
    onSend();
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key !== "Enter" || (!event.ctrlKey && !event.metaKey)) return;
    event.preventDefault();
    send();
  }

  return (
    <form
      className="flex shrink-0 flex-col gap-2"
      onSubmit={(event) => {
        event.preventDefault();
        send();
      }}
    >
      <div
        data-slot="composer-box"
        className="rounded-lg border border-input bg-transparent focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50 dark:bg-input/30"
      >
        {preview ? null : (
          <Label htmlFor={messageId} className="sr-only">
            Message
          </Label>
        )}
        {preview ? (
          <div
            data-slot="composer-preview"
            className="max-h-[calc(8lh+1rem)] min-h-[calc(1lh+1rem)] overflow-y-auto px-2.5 py-2"
          >
            {text === "" ? (
              <p className="text-sm text-muted-foreground">
                Nothing to preview
              </p>
            ) : (
              <MarkdownView source={text} />
            )}
          </div>
        ) : (
          <GrowingComposerField
            id={messageId}
            value={text}
            placeholder={asking ? "Ask a question..." : "Write a comment..."}
            onChange={onTextChange}
            onKeyDown={onKeyDown}
          />
        )}
        <div className="flex items-center gap-2 px-2 pb-2">
          <button
            type="button"
            aria-pressed={asking}
            className={cn(
              "rounded-md px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
              asking
                ? "bg-muted font-medium"
                : "text-muted-foreground hover:bg-muted hover:text-foreground",
            )}
            onClick={() => onKindChange(asking ? "comment" : "question")}
          >
            Needs an answer
          </button>
          <button
            type="button"
            className="rounded-md px-2 py-1 text-sm text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            onClick={() => setPreview((current) => !current)}
          >
            {preview ? "Write" : "Preview"}
          </button>
          <Button
            type="submit"
            size="icon"
            aria-label="Send"
            disabled={blank || pending}
            className="ml-auto rounded-full"
          >
            <ArrowUpIcon aria-hidden="true" />
          </Button>
        </div>
      </div>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
    </form>
  );
}
