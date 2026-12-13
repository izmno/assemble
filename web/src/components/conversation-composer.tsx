import { type KeyboardEvent, useId } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

export type ComposerKind = "comment" | "question";

export function ConversationComposer({
  kind,
  text,
  pending,
  error,
  onKindChange,
  onTextChange,
  onSend,
  onRetry,
}: {
  kind: ComposerKind;
  text: string;
  pending: boolean;
  error: string | null;
  onKindChange: (kind: ComposerKind) => void;
  onTextChange: (value: string) => void;
  onSend: () => void;
  onRetry: () => void;
}) {
  const messageId = useId();
  const radioName = useId();
  const blank = text.trim() === "";

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key !== "Enter" || (!event.ctrlKey && !event.metaKey)) return;
    event.preventDefault();
    onSend();
  }

  return (
    <form
      className="flex shrink-0 flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        onSend();
      }}
    >
      <fieldset className="flex flex-wrap gap-4">
        <legend className="sr-only">Message type</legend>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name={radioName}
            value="comment"
            checked={kind === "comment"}
            onChange={() => onKindChange("comment")}
          />
          Comment
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name={radioName}
            value="question"
            checked={kind === "question"}
            onChange={() => onKindChange("question")}
          />
          Question
        </label>
      </fieldset>
      <div className="flex flex-col gap-2">
        <Label htmlFor={messageId}>Message</Label>
        <Textarea
          id={messageId}
          value={text}
          placeholder={
            kind === "question" ? "Ask a question..." : "Write a comment..."
          }
          onChange={(event) => onTextChange(event.target.value)}
          onKeyDown={onKeyDown}
        />
      </div>
      {error ? (
        <div role="alert" className="flex flex-col items-start gap-2">
          <p className="text-sm text-destructive">{error}</p>
          <Button type="button" variant="outline" onClick={onRetry}>
            Retry
          </Button>
        </div>
      ) : null}
      <div>
        <Button type="submit" disabled={blank || pending}>
          Send
        </Button>
      </div>
    </form>
  );
}
