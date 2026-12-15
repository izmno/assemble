import { cn } from "cn";
import { useId } from "react";
import { MarkdownView } from "@/components/markdown-view";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { Message } from "@/lib/api/types";
import { formatDate } from "@/lib/format";
import { formatRelativeTime } from "@/lib/relative-time";

function roleLabel(role: Message["role"]): string {
  if (role === "builder") return "Builder";
  if (role === "inspector") return "Inspector";
  return "Human";
}

export function ConversationMessage({
  message,
  readOnly,
  answering,
  answerText,
  answerError,
  pending,
  onAnswer,
  onAnswerText,
  onCancelAnswer,
  onSendAnswer,
  onRetryAnswer,
}: {
  message: Message;
  readOnly: boolean;
  answering: boolean;
  answerText: string;
  answerError: string | null;
  pending: boolean;
  onAnswer: () => void;
  onAnswerText: (value: string) => void;
  onCancelAnswer: () => void;
  onSendAnswer: () => void;
  onRetryAnswer: () => void;
}) {
  const answerId = useId();
  const open = message.kind === "question" && !message.resolved;
  const blank = answerText.trim() === "";

  return (
    <article
      className={cn(
        "flex flex-col gap-2",
        open && "rounded-lg border border-accent px-3 py-3",
      )}
    >
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm">
        <span className="font-medium">{roleLabel(message.role)}</span>
        {message.author ? <span>{message.author}</span> : null}
        <time
          dateTime={message.createdAt}
          title={formatDate(message.createdAt)}
          className="text-muted-foreground"
        >
          {formatRelativeTime(message.createdAt)}
        </time>
        {message.kind === "question" ? (
          <span>{message.resolved ? "Resolved" : "Open question"}</span>
        ) : null}
        {message.kind === "answer" ? <span>Answer</span> : null}
      </div>
      <MarkdownView source={message.body} />
      {open && !readOnly ? (
        <div>
          <Button type="button" variant="outline" onClick={onAnswer}>
            Answer
          </Button>
        </div>
      ) : null}
      {answering ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (blank || pending) return;
            onSendAnswer();
          }}
        >
          <Label htmlFor={answerId}>Answer</Label>
          <Textarea
            id={answerId}
            value={answerText}
            onChange={(event) => onAnswerText(event.target.value)}
          />
          {answerError ? (
            <div role="alert" className="flex flex-col items-start gap-2">
              <p className="text-sm text-destructive">{answerError}</p>
              <Button type="button" variant="outline" onClick={onRetryAnswer}>
                Retry
              </Button>
            </div>
          ) : null}
          <div className="flex gap-2">
            <Button type="submit" disabled={blank || pending}>
              Send answer
            </Button>
            <Button type="button" variant="outline" onClick={onCancelAnswer}>
              Cancel
            </Button>
          </div>
        </form>
      ) : null}
    </article>
  );
}
