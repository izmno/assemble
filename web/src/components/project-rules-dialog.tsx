import { useQuery } from "@tanstack/react-query";
import { AlertDialog } from "radix-ui";
import {
  type KeyboardEvent,
  type RefObject,
  useId,
  useRef,
  useState,
} from "react";
import { ProjectRulesHistory } from "@/components/project-rules-history";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api/errors";
import {
  projectRulesQueryOptions,
  usePutProjectRules,
} from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";

type RulesTab = "rules" | "history";

export const projectRulesLimit = 10_000;
export const projectRulesGuidance =
  "Agents get this text with every item of this project, next to the station's guidelines. Where the two differ, these rules win.";
export const projectRulesPlaceholder =
  "For example: repository, components, and limits.";

function codePointCount(value: string): number {
  return Array.from(value).length;
}

function formatCount(value: number): string {
  return value.toLocaleString("en-US");
}

function isStale(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.status === 409 &&
    error.code === "stale_revision"
  );
}

function errorMessage(error: unknown, fallback: string): string {
  if (error instanceof ApiError && error.message) return error.message;
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export function ProjectRulesDialog({
  open,
  project,
  onOpenChange,
}: {
  open: boolean;
  project: Project | null;
  onOpenChange: (open: boolean) => void;
}) {
  const projectId = project?.id ?? "";
  const query = useQuery({
    ...projectRulesQueryOptions(projectId),
    enabled: open && projectId !== "",
  });
  const save = usePutProjectRules(projectId);
  const introId = useId();
  const rulesId = useId();
  const counterId = useId();
  const loadErrorId = useId();
  const saveErrorId = useId();
  const conflictId = useId();
  const discardTitleId = useId();
  const replaceTitleId = useId();
  const panelId = useId();
  const rulesTabRef = useRef<HTMLButtonElement>(null);
  const [text, setText] = useState("");
  const [loadedRules, setLoadedRules] = useState("");
  const [revision, setRevision] = useState(0);
  const [ready, setReady] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [loadRetryError, setLoadRetryError] = useState<string | null>(null);
  const [discardOpen, setDiscardOpen] = useState(false);
  const [replaceOpen, setReplaceOpen] = useState(false);
  const [pendingRules, setPendingRules] = useState<string | null>(null);
  const [tab, setTab] = useState<RulesTab>("rules");
  const resetKey = `${open}:${projectId}`;
  const [seen, setSeen] = useState(resetKey);

  if (seen !== resetKey) {
    setSeen(resetKey);
    setText("");
    setLoadedRules("");
    setRevision(0);
    setReady(false);
    setConflict(false);
    setSaveError(null);
    setLoadRetryError(null);
    setDiscardOpen(false);
    setReplaceOpen(false);
    setPendingRules(null);
    setTab("rules");
  }

  if (open && query.data && !ready && !query.isFetching && query.isSuccess) {
    setReady(true);
    setText(query.data.rules);
    setLoadedRules(query.data.rules);
    setRevision(query.data.revision);
  }

  const count = codePointCount(text);
  const overLimit = count > projectRulesLimit;
  const dirty = ready && text !== loadedRules;
  const loading = open && !ready && (query.isPending || query.isFetching);
  const loadFailed = open && !ready && query.isError && !query.isFetching;
  const saveDisabled =
    !dirty || overLimit || conflict || loading || save.isPending;
  const describedBy = [
    introId,
    ready ? counterId : null,
    loadFailed || loadRetryError ? loadErrorId : null,
    conflict ? conflictId : null,
    saveError ? saveErrorId : null,
  ]
    .filter((id): id is string => id !== null)
    .join(" ");

  function requestClose() {
    if (dirty) {
      setDiscardOpen(true);
      return;
    }
    onOpenChange(false);
  }

  async function loadTheirVersion() {
    setLoadRetryError(null);
    const next = await query.refetch();
    if (next.error || !next.data) {
      setLoadRetryError(errorMessage(next.error, "Could not load the rules."));
      return;
    }
    setText(next.data.rules);
    setLoadedRules(next.data.rules);
    setRevision(next.data.revision);
    setReady(true);
    setConflict(false);
    setSaveError(null);
  }

  function applyRevision(rules: string) {
    setText(rules);
    setTab("rules");
    setSaveError(null);
    setReplaceOpen(false);
    setPendingRules(null);
  }

  function requestLoadRevision(rules: string) {
    if (dirty) {
      setPendingRules(rules);
      setReplaceOpen(true);
      return;
    }
    applyRevision(rules);
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (next) {
            onOpenChange(true);
            return;
          }
          requestClose();
        }}
      >
        <DialogContent
          showClose
          className="top-0 left-0 flex h-dvh w-screen max-w-none translate-x-0 translate-y-0 flex-col rounded-none p-4 sm:top-1/2 sm:left-1/2 sm:h-auto sm:max-h-[min(90dvh,40rem)] sm:w-[min(100%-2rem,40rem)] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-xl sm:p-6"
          onPointerDownOutside={(event) => {
            if (dirty) event.preventDefault();
            requestClose();
          }}
          onEscapeKeyDown={(event) => {
            if (dirty) event.preventDefault();
            requestClose();
          }}
        >
          <DialogHeader>
            <DialogTitle>
              Rules for {project?.name ?? "this project"}
            </DialogTitle>
            <DialogDescription id={introId}>
              {projectRulesGuidance}
            </DialogDescription>
          </DialogHeader>
          {loading ? (
            <p role="status" className="mt-4 text-sm text-muted-foreground">
              Loading rules…
            </p>
          ) : null}
          {loadFailed || loadRetryError ? (
            <div className="mt-4 flex flex-col items-start gap-3">
              <p
                id={loadErrorId}
                role="alert"
                className="text-sm text-destructive"
              >
                {loadRetryError ??
                  errorMessage(query.error, "Could not load the rules.")}
              </p>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setLoadRetryError(null);
                  void query.refetch();
                }}
              >
                Try again
              </Button>
            </div>
          ) : null}
          {ready ? (
            <>
              <div className="mt-4">
                <RulesTabs
                  tab={tab}
                  onSelect={setTab}
                  rulesRef={rulesTabRef}
                  panelId={panelId}
                />
              </div>
              <div
                role="tabpanel"
                id={panelId}
                aria-label={
                  tab === "history" ? "Rules history" : "Rules editor"
                }
                className="mt-4 flex min-h-0 flex-1 flex-col gap-3"
              >
                {tab === "history" ? (
                  <ProjectRulesHistory
                    projectId={projectId}
                    onLoad={requestLoadRevision}
                  />
                ) : (
                  <>
                    {conflict ? (
                      <div
                        id={conflictId}
                        role="alert"
                        className="flex flex-col items-start gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
                      >
                        <p>
                          Someone else saved newer rules in the meantime. Load
                          their version to continue.
                        </p>
                        <Button
                          type="button"
                          variant="outline"
                          onClick={() => void loadTheirVersion()}
                        >
                          Load their version
                        </Button>
                      </div>
                    ) : null}
                    {saveError ? (
                      <p
                        id={saveErrorId}
                        role="alert"
                        className="text-sm text-destructive"
                      >
                        {saveError}
                      </p>
                    ) : null}
                    <div className="flex min-h-0 flex-1 flex-col gap-2">
                      <Label htmlFor={rulesId}>Rules</Label>
                      <Textarea
                        id={rulesId}
                        name="rules"
                        value={text}
                        placeholder={projectRulesPlaceholder}
                        aria-describedby={describedBy}
                        aria-invalid={overLimit ? true : undefined}
                        className="min-h-40 flex-1 resize-none overflow-y-auto sm:min-h-48"
                        onChange={(event) => {
                          setText(event.target.value);
                          setSaveError(null);
                        }}
                      />
                      <p
                        id={counterId}
                        className={
                          overLimit
                            ? "text-sm text-destructive"
                            : "text-sm text-muted-foreground"
                        }
                      >
                        {formatCount(count)} of {formatCount(projectRulesLimit)}{" "}
                        characters
                      </p>
                    </div>
                  </>
                )}
              </div>
            </>
          ) : null}
          <DialogFooter className="mt-auto">
            <Button type="button" variant="outline" onClick={requestClose}>
              Cancel
            </Button>
            <Button
              type="button"
              disabled={saveDisabled}
              onClick={() => {
                if (saveDisabled) return;
                setSaveError(null);
                save.mutate(
                  { rules: text, revision },
                  {
                    onSuccess: () => onOpenChange(false),
                    onError: (error) => {
                      if (isStale(error)) {
                        setConflict(true);
                        return;
                      }
                      setSaveError(
                        errorMessage(error, "Could not save the rules."),
                      );
                    },
                  },
                );
              }}
            >
              Save rules
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <AlertDialog.Root open={discardOpen} onOpenChange={setDiscardOpen}>
        <AlertDialog.Portal>
          <AlertDialog.Overlay className="fixed inset-0 z-[60] bg-foreground/20" />
          <AlertDialog.Content className="fixed top-1/2 left-1/2 z-[60] w-96 max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 shadow-lg ring-1 ring-foreground/10">
            <AlertDialog.Title
              id={discardTitleId}
              className="text-base font-medium"
            >
              Discard unsaved rules?
            </AlertDialog.Title>
            <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
              Your unsaved text will be lost.
            </AlertDialog.Description>
            <div className="mt-4 flex justify-end gap-2">
              <AlertDialog.Cancel asChild>
                <Button type="button" variant="outline">
                  Keep editing
                </Button>
              </AlertDialog.Cancel>
              <Button
                type="button"
                onClick={() => {
                  setDiscardOpen(false);
                  onOpenChange(false);
                }}
              >
                Discard
              </Button>
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>
      <AlertDialog.Root open={replaceOpen} onOpenChange={setReplaceOpen}>
        <AlertDialog.Portal>
          <AlertDialog.Overlay className="fixed inset-0 z-[60] bg-foreground/20" />
          <AlertDialog.Content className="fixed top-1/2 left-1/2 z-[60] w-96 max-w-[calc(100%-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-xl bg-popover p-5 shadow-lg ring-1 ring-foreground/10">
            <AlertDialog.Title
              id={replaceTitleId}
              className="text-base font-medium"
            >
              Replace unsaved rules?
            </AlertDialog.Title>
            <AlertDialog.Description className="mt-2 text-sm text-muted-foreground">
              Your unsaved text will be replaced with this revision.
            </AlertDialog.Description>
            <div className="mt-4 flex justify-end gap-2">
              <AlertDialog.Cancel asChild>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setReplaceOpen(false);
                    setPendingRules(null);
                  }}
                >
                  Keep editing
                </Button>
              </AlertDialog.Cancel>
              <Button
                type="button"
                onClick={() => {
                  if (pendingRules === null) return;
                  applyRevision(pendingRules);
                }}
              >
                Replace
              </Button>
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>
    </>
  );
}

function RulesTabs({
  tab,
  onSelect,
  rulesRef,
  panelId,
}: {
  tab: RulesTab;
  onSelect: (next: RulesTab) => void;
  rulesRef: RefObject<HTMLButtonElement | null>;
  panelId: string;
}) {
  const historyRef = useRef<HTMLButtonElement>(null);

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const tabs: RulesTab[] = ["rules", "history"];
    const index = tab === "history" ? 1 : 0;
    let next = index;
    if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
      next = index === 0 ? 1 : 0;
    } else if (event.key === "Home") {
      next = 0;
    } else if (event.key === "End") {
      next = tabs.length - 1;
    } else return;
    event.preventDefault();
    const selected = tabs[next];
    if (!selected) return;
    onSelect(selected);
    const node = selected === "rules" ? rulesRef.current : historyRef.current;
    node?.focus();
  }

  return (
    <div
      role="tablist"
      aria-label="Project rules"
      className="flex shrink-0 gap-4"
      onKeyDown={onKeyDown}
    >
      <button
        ref={rulesRef}
        type="button"
        role="tab"
        id="project-rules-tab"
        aria-controls={panelId}
        aria-selected={tab === "rules"}
        tabIndex={tab === "rules" ? 0 : -1}
        className={tabClass(tab === "rules")}
        onClick={() => onSelect("rules")}
      >
        Rules
      </button>
      <button
        ref={historyRef}
        type="button"
        role="tab"
        id="project-rules-history-tab"
        aria-controls={panelId}
        aria-selected={tab === "history"}
        tabIndex={tab === "history" ? 0 : -1}
        className={tabClass(tab === "history")}
        onClick={() => onSelect("history")}
      >
        History
      </button>
    </div>
  );
}

function tabClass(selected: boolean): string {
  return selected
    ? "border-b-2 border-foreground px-1 py-2 text-sm font-medium"
    : "border-b-2 border-transparent px-1 py-2 text-sm text-muted-foreground";
}
