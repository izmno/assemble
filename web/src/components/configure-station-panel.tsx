import { useQueryClient } from "@tanstack/react-query";
import { Link, useBlocker } from "@tanstack/react-router";
import {
  type FormEvent,
  type KeyboardEvent,
  type RefObject,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";
import {
  ChangeAgentDialog,
  sharedWorkerNotice,
} from "@/components/change-agent-dialog";
import { ConfigHistory } from "@/components/config-history";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { WorkerRename } from "@/components/worker-rename-form";
import { agentsQueryKey, useAgents } from "@/lib/api/agents";
import { ApiError } from "@/lib/api/errors";
import { useLines } from "@/lib/api/lines";
import {
  allStationsQueryKey,
  getStationConfig,
  replaceStationInLists,
  stationConfigHistoryKey,
  stationConfigKey,
  stationsQueryKey,
  type UpdateStationInput,
  updateStation,
  updateStationConfig,
  useAllStations,
  useStationConfig,
} from "@/lib/api/stations";
import type { Line, Station, StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { linePageSearchFor } from "@/lib/line-page";

const guidelinesLimit = 20000;
const instructionsLimit = 10000;
const artifactLimit = 64;
const wipErrorText = "Use a whole number from 1 to 99, or leave it empty.";
const artifactErrorText = "Use 1 to 64 characters.";
const historyNotice = "Artifact name and WIP limit are not in the history.";

type SendBack = StationConfig["sendBack"];

type FormState = {
  guidelines: string;
  builderInstructions: string;
  inspectorEnabled: boolean;
  inspectorInstructions: string;
  blocksApproval: boolean;
  sendBack: SendBack;
  artifact: string;
  wipLimit: string;
};

type Draft = {
  id: string;
  form: FormState;
  baseline: FormState;
  revision: number;
  updatedAt: string | null;
};

type FieldErrors = {
  guidelines?: string;
  builder?: string;
  inspector?: string;
  artifact?: string;
  wip?: string;
};

type Banner = {
  kind: "load" | "save" | "reload";
  message: string;
};

type ConfigTab = "settings" | "history";

type ConfirmKind = null | "discard" | "replace";

export function ConfigureStationPage({
  station,
  takes,
  lineName = null,
  lineId,
  lineCount = 1,
}: {
  station: Station;
  takes: string;
  lineName?: string | null;
  lineId?: string;
  lineCount?: number;
}) {
  const queryClient = useQueryClient();
  const query = useStationConfig(station.id);
  const stations = useAllStations();
  const lines = useLines();
  const lineSearch = linePageSearchFor(lineId, lineCount);
  useAgents();
  const [agentOpen, setAgentOpen] = useState(false);
  const confirmId = useId();
  const keepRef = useRef<HTMLButtonElement>(null);
  const pending = useRef<(() => void) | null>(null);
  const settingsTabRef = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  const dirtyRef = useRef(false);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [tab, setTab] = useState<ConfigTab>("settings");
  const [settingsFocus, setSettingsFocus] = useState(0);
  const [confirm, setConfirm] = useState<ConfirmKind>(null);
  const [conflict, setConflict] = useState(false);
  const [banner, setBanner] = useState<Banner | null>(null);
  const [limitErrors, setLimitErrors] = useState<FieldErrors>({});
  const [saving, setSaving] = useState(false);

  const ready = draft?.id === station.id ? draft : null;
  const dirty = ready ? !sameForm(ready.form, ready.baseline) : false;
  dirtyRef.current = dirty;

  const blocker = useBlocker({
    shouldBlockFn: () => dirtyRef.current,
    enableBeforeUnload: false,
    withResolver: true,
  });

  useEffect(() => {
    if (!query.data || query.dataUpdatedAt === 0) return;
    setDraft((current) => {
      const form = toForm(query.data, station);
      if (!current || current.id !== station.id) {
        return {
          id: station.id,
          form,
          baseline: form,
          revision: query.data.revision,
          updatedAt: query.data.updatedAt,
        };
      }
      if (!sameForm(current.form, current.baseline)) return current;
      if (query.data.revision < current.revision) return current;
      if (
        sameForm(current.form, form) &&
        current.revision === query.data.revision &&
        current.updatedAt === query.data.updatedAt
      ) {
        return current;
      }
      return {
        ...current,
        form,
        baseline: form,
        revision: query.data.revision,
        updatedAt: query.data.updatedAt,
      };
    });
  }, [query.data, query.dataUpdatedAt, station]);

  useEffect(() => {
    function onBeforeUnload(event: BeforeUnloadEvent) {
      if (!dirtyRef.current) return;
      event.preventDefault();
    }
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, []);

  useEffect(() => {
    if (blocker.status !== "blocked" && !confirm) return;
    keepRef.current?.focus();
  }, [blocker.status, confirm]);

  useEffect(() => {
    if (settingsFocus === 0) return;
    const frame = requestAnimationFrame(() => {
      settingsTabRef.current?.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, [settingsFocus]);

  function keepEditing() {
    pending.current = null;
    setConfirm(null);
    if (blocker.status === "blocked") blocker.reset();
  }

  function acceptDiscard() {
    setConfirm(null);
    const next = pending.current;
    pending.current = null;
    if (blocker.status === "blocked") {
      dirtyRef.current = false;
      blocker.proceed();
      return;
    }
    next?.();
  }

  function discardEdits() {
    setDraft((current) => {
      if (!current || current.id !== station.id) return current;
      return { ...current, form: current.baseline };
    });
    setLimitErrors({});
  }

  function updateForm(patch: Partial<FormState>) {
    setDraft((current) => {
      if (!current || current.id !== station.id) return current;
      return { ...current, form: { ...current.form, ...patch } };
    });
    setLimitErrors({});
  }

  function loadRevision(config: StationConfig) {
    const apply = () => {
      setDraft((current) => {
        if (!current || current.id !== station.id) return current;
        return {
          ...current,
          form: {
            ...toForm(config, station),
            artifact: current.form.artifact,
            wipLimit: current.form.wipLimit,
          },
        };
      });
      setLimitErrors({});
      setTab("settings");
      setSettingsFocus((current) => current + 1);
      toast.success(
        `Revision ${config.revision} loaded. Review it, then save.`,
      );
    };
    if (dirty) {
      pending.current = apply;
      setConfirm("replace");
      return;
    }
    apply();
  }

  async function reload() {
    setBanner(null);
    try {
      const next = await queryClient.fetchQuery({
        queryKey: stationConfigKey(station.id),
        queryFn: () => getStationConfig(station.id),
      });
      const loaded = toForm(next, station);
      setDraft((current) => {
        const artifact = current?.form.artifact ?? loaded.artifact;
        const wipLimit = current?.form.wipLimit ?? loaded.wipLimit;
        const artifactBaseline = current?.baseline.artifact ?? loaded.artifact;
        const wipBaseline = current?.baseline.wipLimit ?? loaded.wipLimit;
        return {
          id: station.id,
          form: { ...loaded, artifact, wipLimit },
          baseline: {
            ...loaded,
            artifact: artifactBaseline,
            wipLimit: wipBaseline,
          },
          revision: next.revision,
          updatedAt: next.updatedAt,
        };
      });
      setConflict(false);
      setLimitErrors({});
    } catch {
      setBanner({
        kind: "reload",
        message: "The server cannot be reached.",
      });
    }
  }

  async function save(event?: FormEvent) {
    event?.preventDefault();
    if (!ready || saving) return;
    const form = ready.form;
    const artifact = readArtifact(form.artifact);
    const wipLimit = readWip(form.wipLimit);
    const nextErrors: FieldErrors = {};
    if (artifact === undefined) nextErrors.artifact = artifactErrorText;
    if (wipLimit === undefined) nextErrors.wip = wipErrorText;
    if (nextErrors.artifact || nextErrors.wip) {
      setLimitErrors(nextErrors);
      setBanner(null);
      return;
    }

    const baselineArtifact = ready.baseline.artifact.trim();
    const baselineWip = readWip(ready.baseline.wipLimit) ?? null;
    const stationPatch: UpdateStationInput = {};
    if (artifact !== baselineArtifact) stationPatch.artifact = artifact;
    if (wipLimit !== baselineWip) stationPatch.wipLimit = wipLimit;
    const stationChanged = Object.keys(stationPatch).length > 0;
    const configChanged = !sameConfig(form, ready.baseline);

    if (!stationChanged && !configChanged) {
      setDraft((current) => {
        if (!current || current.id !== station.id) return current;
        return {
          ...current,
          form: {
            ...current.form,
            artifact: current.baseline.artifact,
            wipLimit: current.baseline.wipLimit,
          },
        };
      });
      setLimitErrors({});
      return;
    }

    setSaving(true);
    setBanner(null);
    setLimitErrors({});
    setConflict(false);

    let savedStation: Station | null = null;
    let savedConfig: StationConfig | null = null;
    let stationError: unknown = null;
    let configError: unknown = null;

    const stationTask = stationChanged
      ? updateStation(station.id, stationPatch)
          .then((saved) => {
            savedStation = saved;
          })
          .catch((error: unknown) => {
            stationError = error;
          })
      : Promise.resolve();
    const configTask = configChanged
      ? updateStationConfig(station.id, {
          guidelines: form.guidelines,
          builder: { instructions: form.builderInstructions },
          inspector: {
            enabled: form.inspectorEnabled,
            instructions: form.inspectorInstructions,
            blocksApproval: form.blocksApproval,
          },
          sendBack: form.sendBack,
          revision: ready.revision,
        })
          .then((saved) => {
            savedConfig = saved;
          })
          .catch((error: unknown) => {
            configError = error;
          })
      : Promise.resolve();

    try {
      await Promise.all([stationTask, configTask]);

      if (savedStation) {
        const details = stationDetails(savedStation);
        replaceStationInLists(queryClient, savedStation);
        setDraft((current) => {
          if (!current || current.id !== station.id) return current;
          return {
            ...current,
            form: { ...current.form, ...details },
            baseline: { ...current.baseline, ...details },
          };
        });
      }

      if (savedConfig) {
        const next = toForm(savedConfig, savedStation ?? station);
        queryClient.setQueryData(stationConfigKey(station.id), savedConfig);
        void queryClient.invalidateQueries({
          queryKey: stationConfigHistoryKey(station.id),
        });
        setDraft((current) => {
          if (!current || current.id !== station.id) return current;
          return {
            ...current,
            form: {
              ...next,
              artifact: current.form.artifact,
              wipLimit: current.form.wipLimit,
            },
            baseline: {
              ...next,
              artifact: current.baseline.artifact,
              wipLimit: current.baseline.wipLimit,
            },
            revision: savedConfig?.revision ?? current.revision,
            updatedAt: savedConfig?.updatedAt ?? current.updatedAt,
          };
        });
        void queryClient.invalidateQueries({
          queryKey: stationsQueryKey,
          exact: true,
        });
        void queryClient.invalidateQueries({
          queryKey: allStationsQueryKey,
        });
        await queryClient.invalidateQueries({ queryKey: agentsQueryKey });
      }

      const stationFailed = stationChanged && stationError !== null;
      const configFailed = configChanged && configError !== null;
      const conflict =
        configError instanceof ApiError &&
        configError.status === 409 &&
        configError.code === "revision_conflict";

      if (conflict) {
        setConflict(true);
        if (stationFailed) {
          setBanner({
            kind: "save",
            message: "Could not save station details.",
          });
        }
        return;
      }

      if (stationFailed || configFailed) {
        if (stationChanged && configChanged) {
          const parts = [
            stationFailed ? "station details" : null,
            configFailed ? "configuration" : null,
          ].filter((part): part is string => part !== null);
          setBanner({
            kind: "save",
            message: `Could not save ${parts.join(" and ")}.`,
          });
          return;
        }
        if (
          configFailed &&
          configError instanceof ApiError &&
          configError.status === 400
        ) {
          const limits = fieldLimitErrors(form);
          if (limits.guidelines || limits.builder || limits.inspector) {
            setLimitErrors(limits);
            return;
          }
          if (
            (station.worker ?? null) === null &&
            form.builderInstructions !== ""
          ) {
            setBanner({
              kind: "save",
              message: "No more agents can be added. Choose an existing one.",
            });
            return;
          }
        }
        if (stationFailed && !configChanged) {
          setBanner({
            kind: "save",
            message: "Could not save station details.",
          });
          return;
        }
        setBanner({ kind: "save", message: "The server cannot be reached." });
        return;
      }

      if (configChanged) toast.success("Configuration saved");
      else toast.success("Station saved");
    } finally {
      setSaving(false);
    }
  }

  function retry() {
    if (banner?.kind === "load") {
      setBanner(null);
      void query.refetch();
      return;
    }
    if (banner?.kind === "reload") {
      void reload();
      return;
    }
    void save();
  }

  const loadFailed = query.isError && !ready;
  const showLeavePrompt = confirm !== null || blocker.status === "blocked";
  const leavePrompt =
    confirm === "replace"
      ? "Replace your unsaved changes?"
      : "Discard your changes?";
  const leaveAction =
    confirm === "replace" ? "Replace changes" : "Discard changes";

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
          <Link
            to="/line"
            search={lineSearch}
            className="underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            Line
          </Link>
          <span aria-hidden="true"> / </span>
          <span>{station.name}</span>
        </nav>
        {ready ? (
          <p className="text-sm text-muted-foreground">
            {ready.updatedAt
              ? `Last saved ${formatLastSaved(ready.updatedAt)}`
              : "Not saved yet"}
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          {lineName ? (
            <Link
              to="/line"
              search={lineSearch}
              className="w-fit text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            >
              {lineName}
            </Link>
          ) : null}
          <div className="flex min-w-0 flex-wrap items-center gap-4">
            <h1 className="text-2xl font-medium tracking-tight">
              {station.name}
            </h1>
            {ready ? (
              <ConfigTabs
                tab={tab}
                onSelect={setTab}
                settingsRef={settingsTabRef}
                panelId={panelId}
              />
            ) : null}
          </div>
        </div>
        {ready ? (
          <div className="flex gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={!dirty || saving}
              onClick={discardEdits}
            >
              Discard
            </Button>
            <Button
              type="button"
              disabled={!dirty || saving}
              onClick={() => void save()}
            >
              {saving ? "Saving…" : "Save"}
            </Button>
          </div>
        ) : null}
      </div>
      {conflict ? (
        <div
          role="alert"
          className="flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p>
            This station was changed by someone else. Reload to see their
            version.
          </p>
          <div>
            <Button
              type="button"
              variant="outline"
              onClick={() => void reload()}
            >
              Reload
            </Button>
          </div>
        </div>
      ) : null}
      {banner ? (
        <div
          role="alert"
          className="flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p>{banner.message}</p>
          <div>
            <Button type="button" variant="outline" onClick={retry}>
              Retry
            </Button>
          </div>
        </div>
      ) : null}
      {loadFailed ? (
        <div className="flex flex-col gap-3">
          {!banner ? (
            <div role="alert" className="flex flex-col gap-2 text-sm">
              <p>The server cannot be reached.</p>
              <div>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => void query.refetch()}
                >
                  Retry
                </Button>
              </div>
            </div>
          ) : null}
        </div>
      ) : !ready ? (
        <div
          role="status"
          aria-label="Loading configuration"
          className="flex flex-col gap-3"
        >
          <p className="text-sm text-muted-foreground">
            Loading configuration…
          </p>
          <div className="h-24 animate-pulse rounded-lg bg-muted" />
          <div className="h-24 animate-pulse rounded-lg bg-muted" />
          <div className="h-16 animate-pulse rounded-lg bg-muted" />
        </div>
      ) : (
        <div
          role="tabpanel"
          id={panelId}
          aria-labelledby={
            tab === "settings" ? "station-settings-tab" : "station-history-tab"
          }
        >
          {tab === "history" ? (
            <div className="flex flex-col">
              <p className="px-4 pt-4 text-sm text-muted-foreground">
                {historyNotice}
              </p>
              <ConfigHistory
                stationId={station.id}
                busy={saving}
                onLoad={loadRevision}
              />
            </div>
          ) : (
            <form
              className="grid grid-cols-1 gap-6 md:grid-cols-3"
              onSubmit={(event) => void save(event)}
            >
              <section
                aria-labelledby="station-worker"
                className="flex min-w-0 flex-col gap-3"
              >
                <h2 id="station-worker" className="text-base font-medium">
                  1 Worker
                </h2>
                <p className="text-sm">Takes: {takes}</p>
                <StationField
                  label="Items at the same time (WIP limit)"
                  value={ready.form.wipLimit}
                  error={limitErrors.wip}
                  inputMode="numeric"
                  onChange={(wipLimit) => updateForm({ wipLimit })}
                />
                <AgentBlock
                  station={station}
                  stations={stations.data?.stations ?? []}
                  lines={lines.data?.lines ?? []}
                  dirty={dirty}
                  onChange={() => setAgentOpen(true)}
                />
                <TextSection
                  label="Instructions"
                  value={ready.form.builderInstructions}
                  max={instructionsLimit}
                  placeholder="Tell the builder how to draft this artifact"
                  error={limitErrors.builder}
                  onChange={(builderInstructions) =>
                    updateForm({ builderInstructions })
                  }
                />
              </section>
              <section
                aria-labelledby="station-output"
                className="flex min-w-0 flex-col gap-3"
              >
                <h2 id="station-output" className="text-base font-medium">
                  2 Output
                </h2>
                <StationField
                  label="Artifact name"
                  value={ready.form.artifact}
                  error={limitErrors.artifact}
                  onChange={(artifact) => updateForm({ artifact })}
                />
                <TextSection
                  label="Guidelines"
                  value={ready.form.guidelines}
                  max={guidelinesLimit}
                  placeholder="Describe how this artifact must be written"
                  error={limitErrors.guidelines}
                  onChange={(guidelines) => updateForm({ guidelines })}
                />
              </section>
              <section
                aria-labelledby="station-review"
                className="flex min-w-0 flex-col gap-3"
              >
                <h2 id="station-review" className="text-base font-medium">
                  3 Review
                </h2>
                <InspectorSection
                  form={ready.form}
                  error={limitErrors.inspector}
                  onChange={updateForm}
                />
                <SendBackSection
                  value={ready.form.sendBack}
                  onChange={(sendBack) => updateForm({ sendBack })}
                />
              </section>
            </form>
          )}
        </div>
      )}
      <ChangeAgentDialog
        station={station}
        instructions={ready?.form.builderInstructions ?? ""}
        open={agentOpen}
        onOpenChange={setAgentOpen}
      />
      {showLeavePrompt ? (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-foreground/20 p-4">
          <div
            role="alertdialog"
            aria-modal="true"
            aria-labelledby={confirmId}
            className="w-full max-w-sm rounded-xl bg-popover p-4 shadow-lg ring-1 ring-foreground/10"
          >
            <h2 id={confirmId} className="text-base font-medium">
              {leavePrompt}
            </h2>
            <div className="mt-4 flex justify-end gap-2">
              <Button
                ref={keepRef}
                type="button"
                variant="outline"
                onClick={keepEditing}
              >
                Keep editing
              </Button>
              <Button type="button" onClick={acceptDiscard}>
                {leaveAction}
              </Button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}

function AgentBlock({
  station,
  stations,
  lines,
  dirty,
  onChange,
}: {
  station: Station;
  stations: Station[];
  lines: Line[];
  dirty: boolean;
  onChange: () => void;
}) {
  const notice = sharedWorkerNotice(station, stations, lines);
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium">Agent</p>
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-sm">{station.worker?.name ?? "No agent yet"}</p>
        <Button
          type="button"
          variant="outline"
          disabled={dirty}
          onClick={onChange}
        >
          Change agent
        </Button>
        <WorkerRename station={station} stations={stations} lines={lines} />
      </div>
      {notice ? (
        <p className="text-sm text-muted-foreground">{notice}</p>
      ) : null}
      {dirty ? (
        <p className="text-sm text-muted-foreground">
          Save or discard your changes first.
        </p>
      ) : null}
    </div>
  );
}

function ConfigTabs({
  tab,
  onSelect,
  settingsRef,
  panelId,
}: {
  tab: ConfigTab;
  onSelect: (next: ConfigTab) => void;
  settingsRef: RefObject<HTMLButtonElement | null>;
  panelId: string;
}) {
  const historyRef = useRef<HTMLButtonElement>(null);

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const tabs: ConfigTab[] = ["settings", "history"];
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
    const node =
      selected === "settings" ? settingsRef.current : historyRef.current;
    node?.focus();
  }

  return (
    <div
      role="tablist"
      aria-label="Configuration"
      className="flex shrink-0 gap-4"
      onKeyDown={onKeyDown}
    >
      <button
        ref={settingsRef}
        type="button"
        role="tab"
        id="station-settings-tab"
        aria-controls={panelId}
        aria-selected={tab === "settings"}
        tabIndex={tab === "settings" ? 0 : -1}
        className={tabClass(tab === "settings")}
        onClick={() => onSelect("settings")}
      >
        Settings
      </button>
      <button
        ref={historyRef}
        type="button"
        role="tab"
        id="station-history-tab"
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

function StationField({
  label,
  value,
  error,
  inputMode,
  onChange,
}: {
  label: string;
  value: string;
  error?: string;
  inputMode?: "numeric";
  onChange: (value: string) => void;
}) {
  const fieldId = useId();
  const errorId = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={fieldId}>{label}</Label>
      <Input
        id={fieldId}
        value={value}
        autoComplete="off"
        inputMode={inputMode}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errorId : undefined}
        onChange={(event) => onChange(event.target.value)}
      />
      {error ? (
        <p id={errorId} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  );
}

function TextSection({
  label,
  value,
  max,
  placeholder,
  error,
  disabled = false,
  onChange,
}: {
  label: string;
  value: string;
  max: number;
  placeholder: string;
  error?: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  const fieldId = useId();
  const counterId = useId();
  const errorId = useId();
  const describedBy = error ? `${counterId} ${errorId}` : counterId;
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={fieldId} className="text-sm text-muted-foreground">
        {label}
      </label>
      <textarea
        id={fieldId}
        value={value}
        rows={label === "Guidelines" ? 6 : 4}
        disabled={disabled}
        placeholder={placeholder}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        className="w-full resize-y rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:bg-input/50 disabled:opacity-50 aria-invalid:border-destructive"
        onChange={(event) => onChange(event.target.value)}
      />
      <p id={counterId} className="text-right text-xs text-muted-foreground">
        {codePointCount(value)} / {max}
      </p>
      {error ? (
        <p id={errorId} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  );
}

function InspectorSection({
  form,
  error,
  onChange,
}: {
  form: FormState;
  error?: string;
  onChange: (patch: Partial<FormState>) => void;
}) {
  const radioName = useId();
  return (
    <div className="flex flex-col gap-3">
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          className="size-4 accent-primary"
          checked={form.inspectorEnabled}
          onChange={(event) =>
            onChange({ inspectorEnabled: event.target.checked })
          }
        />
        Inspect this artifact
      </label>
      <TextSection
        label="Instructions"
        value={form.inspectorInstructions}
        max={instructionsLimit}
        placeholder="Tell the inspector what to check"
        error={error}
        disabled={!form.inspectorEnabled}
        onChange={(inspectorInstructions) =>
          onChange({ inspectorInstructions })
        }
      />
      <fieldset
        disabled={!form.inspectorEnabled}
        className="flex flex-col gap-2 disabled:opacity-50"
      >
        <legend className="sr-only">What inspector findings do</legend>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name={radioName}
            className="size-4 accent-primary"
            checked={!form.blocksApproval}
            onChange={() => onChange({ blocksApproval: false })}
          />
          Findings inform only
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name={radioName}
            className="size-4 accent-primary"
            checked={form.blocksApproval}
            onChange={() => onChange({ blocksApproval: true })}
          />
          Findings block approval
        </label>
      </fieldset>
    </div>
  );
}

function SendBackSection({
  value,
  onChange,
}: {
  value: SendBack;
  onChange: (value: SendBack) => void;
}) {
  const fieldId = useId();
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={fieldId} className="text-sm font-medium">
        When a human sends work back
      </label>
      <select
        id={fieldId}
        value={value}
        className="h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
        onChange={(event) => onChange(event.target.value as SendBack)}
      >
        <option value="any_earlier">Any earlier station</option>
        <option value="previous_only">Previous station only</option>
        <option value="none">No send-back</option>
      </select>
    </div>
  );
}

function toForm(config: StationConfig, station: Station): FormState {
  return {
    guidelines: config.guidelines,
    builderInstructions: config.builder.instructions,
    inspectorEnabled: config.inspector.enabled,
    inspectorInstructions: config.inspector.instructions,
    blocksApproval: config.inspector.blocksApproval,
    sendBack: config.sendBack,
    ...stationDetails(station),
  };
}

function stationDetails(station: Station): {
  artifact: string;
  wipLimit: string;
} {
  return {
    artifact: station.artifact,
    wipLimit: station.wipLimit == null ? "" : String(station.wipLimit),
  };
}

function sameConfig(a: FormState, b: FormState): boolean {
  return (
    a.guidelines === b.guidelines &&
    a.builderInstructions === b.builderInstructions &&
    a.inspectorEnabled === b.inspectorEnabled &&
    a.inspectorInstructions === b.inspectorInstructions &&
    a.blocksApproval === b.blocksApproval &&
    a.sendBack === b.sendBack
  );
}

function sameForm(a: FormState, b: FormState): boolean {
  return (
    sameConfig(a, b) && a.artifact === b.artifact && a.wipLimit === b.wipLimit
  );
}

function readArtifact(value: string): string | undefined {
  const trimmed = value.trim();
  const length = Array.from(trimmed).length;
  if (length < 1 || length > artifactLimit) return undefined;
  return trimmed;
}

function readWip(value: string): number | null | undefined {
  const trimmed = value.trim();
  if (trimmed === "") return null;
  if (!/^[0-9]+$/.test(trimmed)) return undefined;
  const limit = Number(trimmed);
  if (limit < 1 || limit > 99) return undefined;
  return limit;
}

function fieldLimitErrors(form: FormState): FieldErrors {
  const errors: FieldErrors = {};
  if (codePointCount(form.guidelines) > guidelinesLimit) {
    errors.guidelines = "At most 20,000 characters";
  }
  if (codePointCount(form.builderInstructions) > instructionsLimit) {
    errors.builder = "At most 10,000 characters";
  }
  if (codePointCount(form.inspectorInstructions) > instructionsLimit) {
    errors.inspector = "At most 10,000 characters";
  }
  return errors;
}

function codePointCount(value: string): number {
  return Array.from(value).length;
}
