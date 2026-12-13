import { useQueryClient } from "@tanstack/react-query";
import { XIcon } from "lucide-react";
import {
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  type RefObject,
  useEffect,
  useId,
  useImperativeHandle,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";
import { ConfigHistory } from "@/components/config-history";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api/errors";
import {
  getStationConfig,
  stationConfigHistoryKey,
  stationConfigKey,
  updateStationConfig,
  useStationConfig,
} from "@/lib/api/stations";
import type { Station, StationConfig } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";

const guidelinesLimit = 20000;
const instructionsLimit = 10000;

type SendBack = StationConfig["sendBack"];

type FormState = {
  guidelines: string;
  builderInstructions: string;
  inspectorEnabled: boolean;
  inspectorInstructions: string;
  blocksApproval: boolean;
  sendBack: SendBack;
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
};

type Banner = {
  kind: "load" | "save" | "reload";
  message: string;
};

type ConfigTab = "settings" | "history";

type ConfirmKind = null | "discard" | "replace";

export type ConfigureHandle = {
  confirmIfDirty: (next: () => void) => boolean;
};

export function ConfigureStationPanel({
  station,
  onClose,
  ref,
}: {
  station: Station;
  onClose: () => void;
  ref?: Ref<ConfigureHandle>;
}) {
  const queryClient = useQueryClient();
  const query = useStationConfig(station.id);
  const titleId = useId();
  const confirmId = useId();
  const dialogRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const keepRef = useRef<HTMLButtonElement>(null);
  const pending = useRef<(() => void) | null>(null);
  const settingsTabRef = useRef<HTMLButtonElement>(null);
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

  useImperativeHandle(
    ref,
    () => ({
      confirmIfDirty(next) {
        if (!dirty) return false;
        pending.current = next;
        setConfirm("discard");
        return true;
      },
    }),
    [dirty],
  );

  useEffect(() => {
    if (!query.data || query.dataUpdatedAt === 0) return;
    setDraft((current) => {
      if (current?.id === station.id) return current;
      const form = toForm(query.data);
      return {
        id: station.id,
        form,
        baseline: form,
        revision: query.data.revision,
        updatedAt: query.data.updatedAt,
      };
    });
  }, [query.data, query.dataUpdatedAt, station.id]);

  useEffect(() => {
    if (confirm) {
      keepRef.current?.focus();
      return;
    }
    closeRef.current?.focus();
  }, [confirm]);

  useEffect(() => {
    if (settingsFocus === 0) return;
    const frame = requestAnimationFrame(() => {
      settingsTabRef.current?.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, [settingsFocus]);

  function requestClose() {
    if (dirty) {
      pending.current = null;
      setConfirm("discard");
      return;
    }
    onClose();
  }

  function acceptDiscard() {
    setConfirm(null);
    const next = pending.current;
    pending.current = null;
    if (next) next();
    else onClose();
  }

  function keepEditing() {
    pending.current = null;
    setConfirm(null);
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
        return { ...current, form: toForm(config) };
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
      const form = toForm(next);
      setDraft({
        id: station.id,
        form,
        baseline: form,
        revision: next.revision,
        updatedAt: next.updatedAt,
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
    setSaving(true);
    setBanner(null);
    setLimitErrors({});
    const form = ready.form;
    try {
      const saved = await updateStationConfig(station.id, {
        guidelines: form.guidelines,
        builder: { instructions: form.builderInstructions },
        inspector: {
          enabled: form.inspectorEnabled,
          instructions: form.inspectorInstructions,
          blocksApproval: form.blocksApproval,
        },
        sendBack: form.sendBack,
        revision: ready.revision,
      });
      const next = toForm(saved);
      setDraft({
        id: station.id,
        form: next,
        baseline: next,
        revision: saved.revision,
        updatedAt: saved.updatedAt,
      });
      queryClient.setQueryData(stationConfigKey(station.id), saved);
      void queryClient.invalidateQueries({
        queryKey: stationConfigHistoryKey(station.id),
      });
      setConflict(false);
      toast.success("Configuration saved");
    } catch (error) {
      if (
        error instanceof ApiError &&
        error.status === 409 &&
        error.code === "revision_conflict"
      ) {
        setConflict(true);
        return;
      }
      if (error instanceof ApiError && error.status === 400) {
        const limits = fieldLimitErrors(form);
        if (limits.guidelines || limits.builder || limits.inspector) {
          setLimitErrors(limits);
          return;
        }
      }
      setBanner({ kind: "save", message: "The server cannot be reached." });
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

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      if (confirm) {
        keepEditing();
        return;
      }
      requestClose();
      return;
    }
    if (event.key === "Tab") trapTab(event, dialogRef.current);
  }

  const loadFailed = query.isError && !ready;

  return (
    <div className="fixed inset-0 z-50">
      <button
        type="button"
        aria-hidden="true"
        tabIndex={-1}
        className="absolute inset-0 hidden cursor-default bg-foreground/20 sm:block"
        onClick={requestClose}
      />
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="absolute inset-0 flex w-full flex-col bg-popover text-popover-foreground outline-none sm:left-auto sm:w-96 sm:border-l sm:shadow-xl"
        onKeyDown={onKeyDown}
      >
        <div className="flex items-start justify-between gap-3 border-b px-4 py-3">
          <h2 id={titleId} className="text-base font-medium">
            Configure: {station.name}
          </h2>
          <Button
            ref={closeRef}
            type="button"
            variant="ghost"
            size="icon"
            aria-label="Close"
            onClick={requestClose}
          >
            <XIcon />
          </Button>
        </div>
        {conflict ? (
          <div
            role="alert"
            className="mx-4 mt-4 flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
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
            className="mx-4 mt-4 flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm"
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
          <div className="flex flex-1 flex-col gap-3 px-4 py-4">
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
            className="flex flex-1 flex-col gap-3 px-4 py-4"
          >
            <p className="text-sm text-muted-foreground">
              Loading configuration…
            </p>
            <div className="h-24 animate-pulse rounded-lg bg-muted" />
            <div className="h-24 animate-pulse rounded-lg bg-muted" />
            <div className="h-16 animate-pulse rounded-lg bg-muted" />
          </div>
        ) : (
          <ConfigTabs tab={tab} onSelect={setTab} settingsRef={settingsTabRef}>
            {tab === "history" ? (
              <ConfigHistory
                stationId={station.id}
                busy={saving}
                onLoad={loadRevision}
              />
            ) : (
              <form
                className="flex min-h-0 flex-1 flex-col"
                onSubmit={(event) => void save(event)}
              >
                <div className="flex flex-1 flex-col gap-6 overflow-y-auto px-4 py-4">
                  <TextSection
                    heading="Guidelines"
                    label="Guidelines"
                    value={ready.form.guidelines}
                    max={guidelinesLimit}
                    placeholder="Describe how this artifact must be written"
                    error={limitErrors.guidelines}
                    onChange={(guidelines) => updateForm({ guidelines })}
                  />
                  <TextSection
                    heading="Builder agent"
                    label="Instructions"
                    value={ready.form.builderInstructions}
                    max={instructionsLimit}
                    placeholder="Tell the builder how to draft this artifact"
                    error={limitErrors.builder}
                    onChange={(builderInstructions) =>
                      updateForm({ builderInstructions })
                    }
                  />
                  <InspectorSection
                    form={ready.form}
                    error={limitErrors.inspector}
                    onChange={updateForm}
                  />
                  <SendBackSection
                    value={ready.form.sendBack}
                    onChange={(sendBack) => updateForm({ sendBack })}
                  />
                </div>
                <div className="flex items-center justify-between gap-3 border-t px-4 py-3">
                  <p className="text-sm text-muted-foreground">
                    {ready.updatedAt
                      ? `Last saved ${formatLastSaved(ready.updatedAt)}`
                      : "Not saved yet"}
                  </p>
                  <div className="flex gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      disabled={!dirty || saving}
                      onClick={discardEdits}
                    >
                      Discard
                    </Button>
                    <Button type="submit" disabled={!dirty || saving}>
                      {saving ? "Saving…" : "Save"}
                    </Button>
                  </div>
                </div>
              </form>
            )}
          </ConfigTabs>
        )}
        {confirm ? (
          <div className="absolute inset-0 z-10 flex items-center justify-center bg-foreground/20 p-4">
            <div
              role="alertdialog"
              aria-modal="true"
              aria-labelledby={confirmId}
              className="w-full max-w-sm rounded-xl bg-popover p-4 shadow-lg ring-1 ring-foreground/10"
            >
              <h3 id={confirmId} className="text-base font-medium">
                {confirm === "replace"
                  ? "Replace your unsaved changes?"
                  : "Discard your changes?"}
              </h3>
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
                  {confirm === "replace"
                    ? "Replace changes"
                    : "Discard changes"}
                </Button>
              </div>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function ConfigTabs({
  tab,
  onSelect,
  settingsRef,
  children,
}: {
  tab: ConfigTab;
  onSelect: (next: ConfigTab) => void;
  settingsRef: RefObject<HTMLButtonElement | null>;
  children: ReactNode;
}) {
  const settingsTabId = useId();
  const historyTabId = useId();
  const panelId = useId();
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

  const selectedId = tab === "settings" ? settingsTabId : historyTabId;
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div
        role="tablist"
        aria-label="Configuration"
        className="flex shrink-0 gap-4 border-b px-4"
        onKeyDown={onKeyDown}
      >
        <button
          ref={settingsRef}
          type="button"
          role="tab"
          id={settingsTabId}
          aria-selected={tab === "settings"}
          aria-controls={panelId}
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
          id={historyTabId}
          aria-selected={tab === "history"}
          aria-controls={panelId}
          tabIndex={tab === "history" ? 0 : -1}
          className={tabClass(tab === "history")}
          onClick={() => onSelect("history")}
        >
          History
        </button>
      </div>
      <div
        role="tabpanel"
        id={panelId}
        aria-labelledby={selectedId}
        className="flex min-h-0 flex-1 flex-col"
      >
        {children}
      </div>
    </div>
  );
}

function tabClass(selected: boolean): string {
  return selected
    ? "border-b-2 border-foreground px-1 py-2 text-sm font-medium"
    : "border-b-2 border-transparent px-1 py-2 text-sm text-muted-foreground";
}

function TextSection({
  heading,
  label,
  value,
  max,
  placeholder,
  error,
  disabled = false,
  onChange,
}: {
  heading?: string;
  label: string;
  value: string;
  max: number;
  placeholder: string;
  error?: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  const headingId = useId();
  const fieldId = useId();
  const counterId = useId();
  const errorId = useId();
  const describedBy = error ? `${counterId} ${errorId}` : counterId;
  const labelIsHeading = heading === label;
  return (
    <section
      aria-labelledby={heading && !labelIsHeading ? headingId : undefined}
      className="flex flex-col gap-2"
    >
      {heading && !labelIsHeading ? (
        <h3 id={headingId} className="text-sm font-medium">
          {heading}
        </h3>
      ) : null}
      {labelIsHeading ? (
        <h3 className="text-sm font-medium">
          <label htmlFor={fieldId}>{label}</label>
        </h3>
      ) : (
        <label htmlFor={fieldId} className="text-sm text-muted-foreground">
          {label}
        </label>
      )}
      <textarea
        id={fieldId}
        value={value}
        rows={heading === "Guidelines" ? 6 : 4}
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
    </section>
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
  const headingId = useId();
  const radioName = useId();
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-3">
      <h3 id={headingId} className="text-sm font-medium">
        Inspector agent
      </h3>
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
    </section>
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
    <section className="flex flex-col gap-2">
      <label htmlFor={fieldId} className="text-sm font-medium">
        When a human sends work back from this station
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
    </section>
  );
}

function toForm(config: StationConfig): FormState {
  return {
    guidelines: config.guidelines,
    builderInstructions: config.builder.instructions,
    inspectorEnabled: config.inspector.enabled,
    inspectorInstructions: config.inspector.instructions,
    blocksApproval: config.inspector.blocksApproval,
    sendBack: config.sendBack,
  };
}

function sameForm(a: FormState, b: FormState): boolean {
  return (
    a.guidelines === b.guidelines &&
    a.builderInstructions === b.builderInstructions &&
    a.inspectorEnabled === b.inspectorEnabled &&
    a.inspectorInstructions === b.inspectorInstructions &&
    a.blocksApproval === b.blocksApproval &&
    a.sendBack === b.sendBack
  );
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

function trapTab(
  event: KeyboardEvent<HTMLDivElement>,
  root: HTMLElement | null,
) {
  if (!root) return;
  const items = [
    ...root.querySelectorAll<HTMLElement>("button, textarea, input, select"),
  ].filter((el) => !isControlDisabled(el));
  if (items.length === 0) return;
  const first = items[0];
  const last = items[items.length - 1];
  const active = root.ownerDocument.activeElement;
  if (event.shiftKey && active === first) {
    event.preventDefault();
    last?.focus();
  } else if (!event.shiftKey && active === last) {
    event.preventDefault();
    first?.focus();
  }
}

function isControlDisabled(el: HTMLElement): boolean {
  if (el.closest("fieldset:disabled")) return true;
  return "disabled" in el && Boolean((el as HTMLButtonElement).disabled);
}
