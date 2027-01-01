import { cn } from "cn";
import { useEffect, useId, useRef, useState } from "react";
import { MarkdownField } from "@/components/markdown-view";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  createPdfArtifact,
  createStoredArtifact,
  htmlArtifactTypeId,
  isAbortError,
  useSubmitArtifact,
} from "@/lib/api/artifacts";
import { ApiError } from "@/lib/api/errors";
import type { Item } from "@/lib/api/types";

const markdownLimit = 100_000;
const htmlNotice =
  "Scripts do not run, and only styles and images inside the file are shown.";
const rejectedFileMessage = "Choose an HTML, PDF or Markdown file.";
const notPdfMessage = "This file is not a PDF.";
const defaultPdfLimitBytes = 10_485_760;

type SubmitMode = "write" | "file";
type FileKind = "html" | "markdown" | "pdf";

type SelectedFile =
  | {
      name: string;
      kind: "html" | "markdown";
      size: number;
      text: string;
    }
  | {
      name: string;
      kind: "pdf";
      size: number;
      file: File;
    };

type StoredUpload = {
  artifactId: string;
  artifactVersion: number;
};

export function artifactSubmitReason(
  item: Item,
  allowInbox: boolean,
): string | null {
  if (item.status === "rejected") return "This item is rejected.";
  if (item.stationId == null) {
    if (allowInbox && (item.status == null || item.status === "in_progress")) {
      return null;
    }
    return "This item is in the Inbox.";
  }
  if (item.status === "awaiting_review") return "This item is awaiting review.";
  if (item.status === "done") return "This item is done.";
  return null;
}

export function fileKindFromName(name: string): FileKind | null {
  const lower = name.toLowerCase();
  if (lower.endsWith(".html") || lower.endsWith(".htm")) return "html";
  if (lower.endsWith(".md")) return "markdown";
  if (lower.endsWith(".pdf")) return "pdf";
  return null;
}

export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) {
    const kb = bytes / 1024;
    const rounded = kb >= 10 ? Math.round(kb) : Math.round(kb * 10) / 10;
    return `${rounded} KB`;
  }
  const mb = bytes / (1024 * 1024);
  const rounded = mb >= 10 ? Math.round(mb) : Math.round(mb * 10) / 10;
  return `${rounded} MB`;
}

function characterCount(text: string): number {
  return [...text].length;
}

function submitErrorMessage(error: unknown): string {
  return error instanceof Error
    ? error.message
    : "Could not submit the artifact. Check your connection and try again.";
}

function pdfLimitLabel(bytes: number): string {
  const mib = bytes / (1024 * 1024);
  if (Number.isInteger(mib) && mib > 0) return `${mib} MiB`;
  return `${bytes} bytes`;
}

export function pdfUploadErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 413 || error.code === "too_large") {
      const match = /^limit (\d+) bytes$/.exec(error.message);
      const limit = match ? Number(match[1]) : defaultPdfLimitBytes;
      return `This file is too large. The limit is ${pdfLimitLabel(limit)}.`;
    }
    if (error.status === 400 && error.code === "invalid_request") {
      return notPdfMessage;
    }
  }
  return submitErrorMessage(error);
}

function selectedFileKindLabel(kind: FileKind): string {
  if (kind === "html") return "HTML page";
  if (kind === "pdf") return "PDF";
  return "Markdown";
}

export function SubmitArtifactDialog({
  item,
  hasVersion,
  allowInbox = false,
  buttonLabel,
  hideTrigger = false,
  open: openProp,
  onOpenChange,
}: {
  item: Item;
  hasVersion: boolean;
  allowInbox?: boolean;
  buttonLabel?: string;
  hideTrigger?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const submit = useSubmitArtifact(item.id);
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const open = openProp ?? uncontrolledOpen;
  const [mode, setMode] = useState<SubmitMode>("write");
  const [content, setContent] = useState("");
  const [note, setNote] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [fileError, setFileError] = useState<string | null>(null);
  const [selectedFile, setSelectedFile] = useState<SelectedFile | null>(null);
  const [storedUpload, setStoredUpload] = useState<StoredUpload | null>(null);
  const [readingFile, setReadingFile] = useState(false);
  const [uploading, setUploading] = useState(false);
  const contentId = useId();
  const noteId = useId();
  const reasonId = useId();
  const fileInputId = useId();
  const writeTabId = useId();
  const fileTabId = useId();
  const writePanelId = useId();
  const filePanelId = useId();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const uploadAbortRef = useRef<AbortController | null>(null);
  const attemptRef = useRef(0);
  const submittingRef = useRef(false);
  const reason = artifactSubmitReason(item, allowInbox);
  const title = hasVersion ? "Submit new version" : "Submit artifact";
  const label = buttonLabel ?? title;
  const contentMissing = content.trim() === "";
  const markdownMissing =
    selectedFile?.kind === "markdown" && selectedFile.text.trim() === "";
  const fileMissing = selectedFile == null || markdownMissing;
  const pending = submit.isPending || uploading || readingFile;
  const submitDisabled =
    pending || (mode === "write" ? contentMissing : fileMissing);
  const pdfUploading = uploading && selectedFile?.kind === "pdf";

  function reset() {
    setMode("write");
    setContent("");
    setNote("");
    setFormError(null);
    setFileError(null);
    setSelectedFile(null);
    setStoredUpload(null);
    setReadingFile(false);
    setUploading(false);
    submittingRef.current = false;
    submit.reset();
  }

  function startAttempt() {
    attemptRef.current += 1;
    return attemptRef.current;
  }

  function attemptIsCurrent(attempt: number) {
    return attempt === attemptRef.current;
  }

  function cancelAttempt() {
    attemptRef.current += 1;
    uploadAbortRef.current?.abort();
    uploadAbortRef.current = null;
  }

  function throwIfCancelled(attempt: number, signal?: AbortSignal) {
    if (!attemptIsCurrent(attempt) || signal?.aborted) {
      throw new DOMException("Aborted", "AbortError");
    }
  }

  useEffect(() => {
    if (!open) return;
    // Controlled reopen sets the open prop without calling handleOpenChange(true).
    submittingRef.current = false;
  }, [open]);

  function handleOpenChange(next: boolean) {
    if (!next) {
      cancelAttempt();
      reset();
    }
    if (openProp === undefined) setUncontrolledOpen(next);
    onOpenChange?.(next);
  }

  function clearSelectedFile() {
    setSelectedFile(null);
    setStoredUpload(null);
    setFileError(null);
    if (fileInputRef.current) fileInputRef.current.value = "";
    queueMicrotask(() => fileInputRef.current?.focus());
  }

  async function takeFile(file: File | undefined) {
    if (!file) return;
    const kind = fileKindFromName(file.name);
    if (!kind) {
      setFileError(rejectedFileMessage);
      return;
    }
    setReadingFile(true);
    setFileError(null);
    try {
      if (kind === "pdf") {
        setSelectedFile({
          name: file.name,
          kind,
          size: file.size,
          file,
        });
        setStoredUpload(null);
        setFormError(null);
        return;
      }
      const text = await file.text();
      if (kind === "markdown" && characterCount(text) > markdownLimit) {
        setSelectedFile(null);
        setStoredUpload(null);
        setFileError(
          "This Markdown file is longer than the 100,000-character limit.",
        );
        return;
      }
      setSelectedFile({
        name: file.name,
        kind,
        size: file.size,
        text,
      });
      setStoredUpload(null);
      setFormError(null);
    } catch {
      setFileError("Could not read that file. Choose it again.");
    } finally {
      setReadingFile(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  }

  async function submitSelectedFile(attempt: number) {
    if (!selectedFile) return;
    const trimmedNote = note.trim() === "" ? null : note;
    if (selectedFile.kind === "markdown") {
      throwIfCancelled(attempt);
      await submit.mutateAsync({
        content: selectedFile.text,
        note: trimmedNote,
      });
      return;
    }
    if (selectedFile.kind === "pdf") {
      let stored = storedUpload;
      if (!stored) {
        const controller = new AbortController();
        uploadAbortRef.current = controller;
        setUploading(true);
        try {
          const created = await createPdfArtifact(
            selectedFile.file,
            controller.signal,
          );
          throwIfCancelled(attempt, controller.signal);
          stored = {
            artifactId: created.id,
            artifactVersion: created.version,
          };
          setStoredUpload(stored);
        } catch (error) {
          if (isAbortError(error) || !attemptIsCurrent(attempt)) throw error;
          throw new Error(pdfUploadErrorMessage(error));
        } finally {
          if (uploadAbortRef.current === controller) {
            uploadAbortRef.current = null;
          }
          setUploading(false);
        }
      }
      throwIfCancelled(attempt);
      await submit.mutateAsync({
        artifactId: stored.artifactId,
        artifactVersion: stored.artifactVersion,
        note: trimmedNote,
      });
      return;
    }
    let stored = storedUpload;
    if (!stored) {
      setUploading(true);
      try {
        const typeId = await htmlArtifactTypeId();
        const created = await createStoredArtifact({
          content: selectedFile.text,
          typeId,
        });
        throwIfCancelled(attempt);
        stored = {
          artifactId: created.id,
          artifactVersion: created.version,
        };
        setStoredUpload(stored);
      } finally {
        setUploading(false);
      }
    }
    throwIfCancelled(attempt);
    await submit.mutateAsync({
      artifactId: stored.artifactId,
      artifactVersion: stored.artifactVersion,
      note: trimmedNote,
    });
  }

  const opener = (
    <Button
      type="button"
      disabled={reason !== null}
      aria-describedby={reason ? reasonId : undefined}
      onClick={() => handleOpenChange(true)}
    >
      {label}
    </Button>
  );

  return (
    <>
      {hideTrigger ? null : reason ? (
        <span title={reason} className="inline-flex">
          {opener}
          <span id={reasonId} className="sr-only">
            {reason}
          </span>
        </span>
      ) : (
        opener
      )}
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription className="sr-only">
              Content is required. Note is optional.
            </DialogDescription>
          </DialogHeader>
          <form
            className="mt-4 flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (submitDisabled || submittingRef.current) return;
              const attempt = startAttempt();
              submittingRef.current = true;
              setFormError(null);
              const work =
                mode === "write"
                  ? submit.mutateAsync({
                      content,
                      note: note.trim() === "" ? null : note,
                    })
                  : submitSelectedFile(attempt);
              void work.then(
                () => {
                  if (!attemptIsCurrent(attempt)) return;
                  submittingRef.current = false;
                  handleOpenChange(false);
                },
                (error: unknown) => {
                  if (!attemptIsCurrent(attempt)) return;
                  submittingRef.current = false;
                  if (isAbortError(error)) return;
                  setFormError(submitErrorMessage(error));
                },
              );
            }}
          >
            <div role="tablist" aria-label="Submit mode" className="flex gap-1">
              <ModeTab
                id={writeTabId}
                selected={mode === "write"}
                controls={writePanelId}
                onSelect={() => setMode("write")}
              >
                Write text
              </ModeTab>
              <ModeTab
                id={fileTabId}
                selected={mode === "file"}
                controls={filePanelId}
                onSelect={() => setMode("file")}
              >
                Choose a file
              </ModeTab>
            </div>
            {mode === "write" ? (
              <div
                role="tabpanel"
                id={writePanelId}
                aria-labelledby={writeTabId}
              >
                <MarkdownField
                  id={contentId}
                  name="content"
                  label="Content"
                  required
                  value={content}
                  onChange={setContent}
                />
              </div>
            ) : (
              <div
                role="tabpanel"
                id={filePanelId}
                aria-labelledby={fileTabId}
                className="flex flex-col gap-3"
              >
                <input
                  ref={fileInputRef}
                  id={fileInputId}
                  className="peer sr-only"
                  type="file"
                  accept=".html,.htm,.md,.pdf,text/html,text/markdown,application/pdf"
                  aria-label="Choose a file"
                  onChange={(event) => {
                    void takeFile(event.target.files?.[0]);
                  }}
                />
                {selectedFile ? (
                  <div className="flex flex-col gap-2 rounded-lg border border-input px-3 py-2">
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0">
                        <p className="truncate font-medium">
                          {selectedFile.name}
                        </p>
                        <p className="text-sm text-muted-foreground">
                          {selectedFileKindLabel(selectedFile.kind)}
                          {" · "}
                          {formatFileSize(selectedFile.size)}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="outline"
                        onClick={clearSelectedFile}
                      >
                        Remove
                      </Button>
                    </div>
                    {selectedFile.kind === "html" ? (
                      <p className="text-sm text-muted-foreground">
                        {htmlNotice}
                      </p>
                    ) : null}
                  </div>
                ) : (
                  <label
                    htmlFor={fileInputId}
                    className="flex min-h-24 cursor-pointer flex-col items-center justify-center rounded-lg border border-dashed border-input px-3 py-4 text-center text-sm text-muted-foreground peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ring"
                    onDragOver={(event) => {
                      event.preventDefault();
                    }}
                    onDrop={(event) => {
                      event.preventDefault();
                      void takeFile(event.dataTransfer.files[0]);
                    }}
                  >
                    Drop an HTML, PDF or Markdown file here, or choose a file
                  </label>
                )}
                {fileError ? (
                  <p role="alert" className="text-sm text-destructive">
                    {fileError}
                  </p>
                ) : null}
              </div>
            )}
            <div className="flex flex-col gap-2">
              <Label htmlFor={noteId}>Note</Label>
              <Input
                id={noteId}
                name="note"
                value={note}
                onChange={(event) => setNote(event.target.value)}
              />
            </div>
            {formError ? (
              <p role="alert" className="text-sm text-destructive">
                {formError}
              </p>
            ) : null}
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => handleOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={submitDisabled}>
                {pdfUploading ? "Uploading…" : "Submit"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  );
}

function ModeTab({
  id,
  selected,
  controls,
  onSelect,
  children,
}: {
  id: string;
  selected: boolean;
  controls: string;
  onSelect: () => void;
  children: string;
}) {
  return (
    <button
      type="button"
      role="tab"
      id={id}
      aria-selected={selected}
      aria-controls={controls}
      className={cn(
        "rounded-md px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        selected ? "bg-muted font-medium" : "text-muted-foreground",
      )}
      onClick={onSelect}
    >
      {children}
    </button>
  );
}
