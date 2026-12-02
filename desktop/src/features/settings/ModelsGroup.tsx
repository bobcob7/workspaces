import { Alert, Button, CircularProgress, MenuItem, TextField } from "@mui/material";
import { useCallback, useEffect, useState, type JSX } from "react";
import type { AppError, DaemonStatus, EndpointSettings, ModelSettings, RoleSettings, RunnerCheck, RunnerSettings } from "../../api";
import { PaneHeader } from "../../ui/PaneHeader";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { InlinePanel } from "../../ui/InlinePanel";
import { StatusDot, type DotStatus } from "../../ui/StatusDot";
import { useAppDispatch, type AppDispatch } from "../../store";
import {
  checkRunner,
  fetchDaemonStatus,
  fetchRunnerSettings,
  restartDaemon,
  setConfig,
  setEndpointToken,
  unsetConfig,
} from "./settingsSlice";
import styles from "./ModelsGroup.module.css";

/** One config.toml key to set, or to unset when no values are given. */
interface ConfigWrite {
  readonly key: string;
  readonly values: readonly string[];
}

interface Choice {
  readonly value: string;
  readonly label: string;
  readonly disabled?: boolean;
}

const endpointKeys = ["url", "api", "probe", "request_timeout", "idle_timeout"] as const;
type EndpointKey = (typeof endpointKeys)[number];
type EndpointDraft = Readonly<Record<EndpointKey, string>>;

/** The config defaults for a new endpoint (reference.md, `[endpoints.<name>]`). */
const endpointDefaults: EndpointDraft = { url: "", api: "openai", probe: "auto", request_timeout: "10m", idle_timeout: "90s" };

const endpointNamePattern = /^[a-z][a-z0-9-]{0,31}$/;

const apiChoices: readonly Choice[] = [
  { value: "openai", label: "OpenAI-compatible" },
  { value: "ollama", label: "Ollama native (next)", disabled: true },
  { value: "openai-responses", label: "OpenAI Responses (later)", disabled: true },
  { value: "anthropic", label: "Anthropic (later)", disabled: true },
];

const probeChoices: readonly Choice[] = [
  { value: "auto", label: "auto" },
  { value: "ollama", label: "ollama" },
  { value: "none", label: "none" },
];

const reasoningChoices: readonly Choice[] = [
  { value: "", label: "Server default" },
  { value: "none", label: "none" },
  { value: "low", label: "low" },
  { value: "medium", label: "medium" },
  { value: "high", label: "high" },
];

const runnerChoices: readonly Choice[] = [
  { value: "claude", label: "Claude Code" },
  { value: "ws", label: "ws runner" },
];

const builtInRoles: readonly string[] = ["implementer", "reviewer", "verifier"];

const builtInMaxSteps: Readonly<Record<string, number>> = { implementer: 80, reviewer: 40, verifier: 40 };

const originNames: Readonly<Record<string, string>> = {
  app: "this app",
  transient: "a terminal",
  managed: "a service manager",
};

const checkErrorTitles: Readonly<Record<string, string>> = {
  endpoint_unreachable: "The endpoint didn't answer",
  model_not_served: "The endpoint doesn't serve that model",
  model_without_tools: "That model can't call tools",
};

/** The Runner service line: state, who started it, pids and runner count. */
export const daemonSummary = (status: DaemonStatus): string => {
  if (!status.running) {
    return "not running";
  }
  const parts = ["running"];
  if (status.origin !== null) {
    parts.push(`started by ${originNames[status.origin] ?? status.origin}`);
  }
  if (status.pid !== null) {
    parts.push(`pid ${status.pid}`);
  }
  const count = status.runners.length;
  parts.push(`${count} ${count === 1 ? "runner" : "runners"}`);
  return parts.join(" · ");
};

/** A config name for a model id: lowercase letters, digits and dashes, starting with a letter, at most 32 characters. */
export const modelAliasFor = (id: string): string => {
  const dashed = id.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
  const named = /^[a-z]/.test(dashed) ? dashed : `m-${dashed}`;
  return named.slice(0, 32).replace(/-+$/, "");
};

/** The least context a model may be given (reference.md, `[models.<alias>]`). */
const minContextTokens = 16384;

/** What a new model starts with: a context most local servers can be set to. */
const defaultContextTokens = 65536;

/** A passing check, in one line: the models served, the model, its context, and the probe. An endpoint-only check has no model to name. */
export const checkSummary = (check: RunnerCheck): string => {
  const count = check.models.length;
  const head = `✓ ${count} ${count === 1 ? "model" : "models"}`;
  const parts =
    check.model === null || check.context_tokens === null
      ? [head, "no model checked"]
      : [head, check.model, `context ${check.context_tokens}`];
  if (check.probe === "none") {
    parts.push("no probe");
  } else if (check.capabilities?.includes("tools") === true) {
    parts.push("supports tools");
  }
  return parts.join(" · ");
};

/** The config writes that change an endpoint's keys from before to draft; all of them when it is new. */
export const endpointWrites = (name: string, before: EndpointSettings | null, draft: EndpointDraft): readonly ConfigWrite[] =>
  endpointKeys.flatMap((key) =>
    before !== null && before[key] === draft[key] ? [] : [{ key: `endpoints.${name}.${key}`, values: [draft[key]] }],
  );

const draftOf = (endpoint: EndpointSettings | null): EndpointDraft => {
  if (endpoint === null) {
    return endpointDefaults;
  }
  return {
    url: endpoint.url,
    api: endpoint.api,
    probe: endpoint.probe,
    request_timeout: endpoint.request_timeout,
    idle_timeout: endpoint.idle_timeout,
  };
};

/** The role as config.toml has it, or the built-in defaults for a role it doesn't name yet. */
export const roleOf = (roles: readonly RoleSettings[], name: string): RoleSettings =>
  roles.find((role) => role.role === name) ?? {
    role: name,
    runner: "claude",
    model: "",
    max_steps: builtInMaxSteps[name] ?? 60,
    timeout: "",
    max_tokens: 0,
    mcp_servers: [],
  };

/** The built-in roles, then any other role config.toml names. */
const roleNames = (roles: readonly RoleSettings[]): readonly string[] => [
  ...builtInRoles,
  ...roles.map((role) => role.role).filter((name) => !builtInRoles.includes(name)),
];

/** The first failure message of a write, or null when it saved. */
const writeOne = async (dispatch: AppDispatch, write: ConfigWrite): Promise<string | null> => {
  if (write.values.length === 0) {
    const result = await dispatch(unsetConfig(write.key));
    if (unsetConfig.fulfilled.match(result)) {
      return null;
    }
    return result.payload?.message ?? result.error.message ?? "saving the setting failed";
  }
  const result = await dispatch(setConfig({ key: write.key, values: write.values }));
  if (setConfig.fulfilled.match(result)) {
    return null;
  }
  return result.payload?.message ?? result.error.message ?? "saving the setting failed";
};

/** Writes each key in order, stopping at the first failure. */
const writeAll = async (dispatch: AppDispatch, writes: readonly ConfigWrite[]): Promise<string | null> => {
  for (const write of writes) {
    const failure = await writeOne(dispatch, write);
    if (failure !== null) {
      return failure;
    }
  }
  return null;
};

/** Saves an endpoint's token to secrets.env; an empty token removes it. */
const saveToken = async (dispatch: AppDispatch, name: string, token: string): Promise<string | null> => {
  const result = await dispatch(setEndpointToken({ name, token }));
  if (setEndpointToken.fulfilled.match(result)) {
    return null;
  }
  return result.payload?.message ?? result.error.message ?? "saving the token failed";
};

interface CellProps {
  readonly label: string;
  readonly value: string;
  readonly onCommit: (value: string) => void;
  readonly type?: "text" | "number";
  readonly placeholder?: string;
  /** Room for a model id such as qwen/qwen3.5-27b, which the default width clips. */
  readonly wide?: boolean;
}

/** A text or number control that saves when it loses focus, if the text changed. */
const TextCell = ({ label, value, onCommit, type = "text", placeholder, wide = false }: CellProps): JSX.Element => {
  const [draft, setDraft] = useState(value);
  useEffect(() => {
    setDraft(value);
  }, [value]);
  return (
    <TextField
      size="small"
      type={type}
      value={draft}
      placeholder={placeholder}
      className={wide ? `${styles.target} ${styles.wide}` : styles.target}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => {
        if (draft !== value) {
          onCommit(draft);
        }
      }}
      slotProps={{ htmlInput: { "aria-label": label } }}
    />
  );
};

interface SelectCellProps {
  readonly label: string;
  readonly value: string;
  readonly choices: readonly Choice[];
  readonly onCommit: (value: string) => void;
}

const SelectCell = ({ label, value, choices, onCommit }: SelectCellProps): JSX.Element => (
  <TextField
    select
    size="small"
    value={value}
    className={styles.target}
    onChange={(e) => onCommit(e.target.value)}
    slotProps={{ htmlInput: { "aria-label": label }, select: { displayEmpty: true } }}
  >
    {choices.map((choice) => (
      <MenuItem key={choice.value} value={choice.value} disabled={choice.disabled === true}>
        {choice.label}
      </MenuItem>
    ))}
  </TextField>
);

/** The first message of a failed save, shown under its section. */
const SectionError = ({ message }: { readonly message: string | null }): JSX.Element | null =>
  message === null ? null : <Alert severity="error">{message}</Alert>;

interface RunnerServiceProps {
  readonly status: DaemonStatus | null;
  readonly error: string | null;
  readonly onRestart: () => Promise<void>;
  readonly restarting: boolean;
}

const RunnerService = ({ status, error, onRestart, restarting }: RunnerServiceProps): JSX.Element => (
  <section className={styles.section} aria-label="Runner service">
    <h2 className={styles.heading}>Runner service</h2>
    {error !== null && <Alert severity="error">{error}</Alert>}
    {status !== null && (
      <div className={styles.service}>
        <StatusDot status={status.running ? "online" : "offline"} label={status.running ? "Running" : "Not running"} />
        <span className={styles.serviceText}>{daemonSummary(status)}</span>
        {status.running && (
          <Button className={styles.target} variant="outlined" loading={restarting} onClick={() => void onRestart()}>
            Restart daemon
          </Button>
        )}
      </div>
    )}
    {status?.warnings.map((warning) => (
      <p key={warning} className={styles.caption}>
        {warning}
      </p>
    ))}
  </section>
);

/** The message of a failed check, with the title its error code has. */
const checkFailure = (error: AppError): string => {
  const title = checkErrorTitles[error.code];
  return title === undefined ? error.message : `${title}. ${error.message}`;
};

type CheckOutcome = { readonly result: RunnerCheck } | { readonly error: AppError };

const tokenNote = (outcome: CheckOutcome | undefined): string => {
  if (outcome === undefined || "error" in outcome) {
    return "not checked";
  }
  return outcome.result.token_source === null ? "no token" : "token saved";
};

/** The endpoint's health dot and its word: from its last test, or not tested yet. */
const healthOf = (outcome: CheckOutcome | undefined): { readonly status: DotStatus; readonly label: string } => {
  if (outcome === undefined) {
    return { status: "unknown", label: "Not tested" };
  }
  return "error" in outcome ? { status: "offline", label: "Didn't answer" } : { status: "online", label: "Responding" };
};

interface EndpointFieldErrors {
  readonly name?: string;
  readonly url?: string;
}

interface EndpointPanelProps {
  readonly endpoint: EndpointSettings | null;
  readonly onClose: () => void;
  readonly onSaved: () => Promise<void>;
}

/** Adds an endpoint, or edits one, as an inline panel. Each changed key is one ws config set; the token is written only when typed. */
const EndpointPanel = ({ endpoint, onClose, onSaved }: EndpointPanelProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [name, setName] = useState(endpoint?.name ?? "");
  const [draft, setDraft] = useState<EndpointDraft>(draftOf(endpoint));
  const [token, setToken] = useState("");
  const [saving, setSaving] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<EndpointFieldErrors>({});
  const [error, setError] = useState<string | null>(null);
  const update = (key: EndpointKey, value: string): void => setDraft((current) => ({ ...current, [key]: value }));
  const save = async (): Promise<void> => {
    const target = endpoint?.name ?? name.trim();
    const problems: EndpointFieldErrors = {
      name: endpointNamePattern.test(target) ? undefined : "A name is lowercase letters, digits and dashes, starting with a letter",
      url: draft.url.trim() === "" ? "A URL is needed" : undefined,
    };
    setFieldErrors(problems);
    if (problems.name !== undefined || problems.url !== undefined) {
      return;
    }
    setSaving(true);
    setError(null);
    const failure =
      (await writeAll(dispatch, endpointWrites(target, endpoint, { ...draft, url: draft.url.trim() }))) ??
      (token === "" ? null : await saveToken(dispatch, target, token));
    setSaving(false);
    // Earlier writes may have landed, so refresh whether or not the save failed.
    await onSaved();
    if (failure !== null) {
      setError(failure);
      return;
    }
    onClose();
  };
  return (
    <InlinePanel
      open
      title={endpoint === null ? "Add an endpoint" : `Edit ${endpoint.name}`}
      submitLabel="Save"
      busy={saving}
      error={error}
      onSubmit={save}
      onCancel={onClose}
    >
      <TextField
        fullWidth
        label="Name"
        value={endpoint?.name ?? name}
        disabled={endpoint !== null}
        error={fieldErrors.name !== undefined}
        helperText={fieldErrors.name}
        onChange={(e) => setName(e.target.value)}
      />
      <TextField
        fullWidth
        label="URL"
        value={draft.url}
        error={fieldErrors.url !== undefined}
        helperText={fieldErrors.url}
        onChange={(e) => update("url", e.target.value)}
      />
      <TextField select fullWidth label="API" value={draft.api} onChange={(e) => update("api", e.target.value)}>
        {apiChoices.map((choice) => (
          <MenuItem key={choice.value} value={choice.value} disabled={choice.disabled === true}>
            {choice.label}
          </MenuItem>
        ))}
      </TextField>
      <TextField select fullWidth label="Probe" value={draft.probe} onChange={(e) => update("probe", e.target.value)}>
        {probeChoices.map((choice) => (
          <MenuItem key={choice.value} value={choice.value}>
            {choice.label}
          </MenuItem>
        ))}
      </TextField>
      <TextField fullWidth label="Request timeout" value={draft.request_timeout} onChange={(e) => update("request_timeout", e.target.value)} />
      <TextField fullWidth label="Idle timeout" value={draft.idle_timeout} onChange={(e) => update("idle_timeout", e.target.value)} />
      <TextField
        fullWidth
        type="password"
        label="Token"
        autoComplete="off"
        value={token}
        helperText="Write-only: saved to secrets.env and never shown again. Empty keeps the saved token."
        onChange={(e) => setToken(e.target.value)}
      />
    </InlinePanel>
  );
};

type CheckOutcomes = Readonly<Record<string, CheckOutcome>>;

/** The models an endpoint's last passing check says it serves; none when it wasn't tested or failed. */
const servedBy = (outcomes: CheckOutcomes, endpoint: string): readonly string[] => {
  const outcome = outcomes[endpoint];
  return outcome === undefined || "error" in outcome ? [] : outcome.result.models;
};

interface ServedModelsProps {
  readonly endpoint: string;
  readonly served: readonly string[];
  readonly models: readonly ModelSettings[];
  readonly onAddModel: (id: string) => void;
}

/** The models an endpoint serves, each with a shortcut that pre-fills Add model, or the alias that already uses it. */
const ServedModels = ({ endpoint, served, models, onAddModel }: ServedModelsProps): JSX.Element => (
  <ul className={styles.served} aria-label={`Models served by ${endpoint}`}>
    {served.map((id) => {
      const alias = models.find((model) => model.endpoint === endpoint && model.id === id)?.alias;
      return (
        <li key={id} className={styles.servedRow}>
          <span className={styles.mono}>{id}</span>
          {alias === undefined ? (
            <Button className={styles.target} size="small" onClick={() => onAddModel(id)}>
              Add as model
            </Button>
          ) : (
            <span className={styles.muted}>{`added as ${alias}`}</span>
          )}
        </li>
      );
    })}
  </ul>
);

interface CheckResultProps {
  readonly endpoint: string;
  readonly outcome: CheckOutcome;
  readonly models: readonly ModelSettings[];
  readonly onAddModel: (id: string) => void;
}

/** The result of an endpoint's last test connection, shown under its name. */
const CheckResult = ({ endpoint, outcome, models, onAddModel }: CheckResultProps): JSX.Element =>
  "error" in outcome ? (
    <Alert severity="error">{checkFailure(outcome.error)}</Alert>
  ) : (
    <>
      <p className={styles.check}>{checkSummary(outcome.result)}</p>
      <ServedModels endpoint={endpoint} served={outcome.result.models} models={models} onAddModel={onAddModel} />
    </>
  );

/** Where an Add model form starts: the endpoint and model id to pre-fill, when a served model was picked. */
interface ModelDraft {
  readonly endpoint: string;
  readonly id: string;
}

const otherModel = "\u0000other";

type ModelField = "alias" | "endpoint" | "id" | "context";

interface FieldProblem {
  readonly field: ModelField;
  readonly message: string;
}

interface AddModelPanelProps {
  readonly endpoints: readonly EndpointSettings[];
  readonly models: readonly ModelSettings[];
  readonly start: ModelDraft;
  readonly outcomes: CheckOutcomes;
  readonly onTest: (endpoint: string) => Promise<void>;
  readonly onClose: () => void;
  readonly onSaved: () => Promise<void>;
}

/** Adds a model as an inline panel: one ws config set of models.<alias> with its endpoint, id and context, which ws checks together. */
const AddModelPanel = ({ endpoints, models, start, outcomes, onTest, onClose, onSaved }: AddModelPanelProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [alias, setAlias] = useState(start.id === "" ? "" : modelAliasFor(start.id));
  const [endpoint, setEndpoint] = useState(start.endpoint);
  const [id, setId] = useState(start.id);
  const [typing, setTyping] = useState(false);
  const [context, setContext] = useState(String(defaultContextTokens));
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [problem, setProblem] = useState<FieldProblem | null>(null);
  const [error, setError] = useState<string | null>(null);
  const served = servedBy(outcomes, endpoint);
  const choosing = served.length > 0 && !typing && (id === "" || served.includes(id));
  const invalid = (field: ModelField): boolean => problem?.field === field;
  const messageFor = (field: ModelField): string | undefined => (problem?.field === field ? problem.message : undefined);
  const test = async (): Promise<void> => {
    setTesting(true);
    await onTest(endpoint);
    setTesting(false);
  };
  const save = async (): Promise<void> => {
    const contextTokens = Number(context);
    const found = ((): FieldProblem | null => {
      if (!endpointNamePattern.test(alias)) {
        return { field: "alias", message: "An alias is lowercase letters, digits and dashes, starting with a letter" };
      }
      if (models.some((model) => model.alias === alias)) {
        return { field: "alias", message: `A model named ${alias} already exists` };
      }
      if (endpoint === "") {
        return { field: "endpoint", message: "Pick an endpoint" };
      }
      if (id.trim() === "") {
        return { field: "id", message: "A model id is needed" };
      }
      if (!Number.isInteger(contextTokens) || contextTokens < minContextTokens) {
        return { field: "context", message: `Context tokens must be at least ${minContextTokens}` };
      }
      return null;
    })();
    setProblem(found);
    if (found !== null) {
      return;
    }
    setSaving(true);
    setError(null);
    const failure = await writeAll(dispatch, [
      { key: `models.${alias}`, values: [`endpoint=${endpoint}`, `id=${id.trim()}`, `context_tokens=${contextTokens}`] },
    ]);
    setSaving(false);
    if (failure !== null) {
      setError(failure);
      return;
    }
    await onSaved();
    onClose();
  };
  return (
    <InlinePanel
      open
      title="Add a model"
      submitLabel="Save"
      busy={saving}
      error={error}
      onSubmit={save}
      onCancel={onClose}
    >
      <TextField
        fullWidth
        label="Alias"
        value={alias}
        error={invalid("alias")}
        helperText={messageFor("alias")}
        onChange={(e) => setAlias(e.target.value)}
      />
      <TextField
        select
        fullWidth
        label="Endpoint"
        value={endpoint}
        error={invalid("endpoint")}
        helperText={messageFor("endpoint")}
        onChange={(e) => {
          setEndpoint(e.target.value);
          setTyping(false);
          setId("");
        }}
      >
        {endpoints.map((choice) => (
          <MenuItem key={choice.name} value={choice.name}>
            {choice.name}
          </MenuItem>
        ))}
      </TextField>
      {choosing ? (
        <TextField
          select
          fullWidth
          label="Model ID"
          value={id}
          error={invalid("id")}
          helperText={messageFor("id")}
          onChange={(e) => {
            if (e.target.value === otherModel) {
              setTyping(true);
              setId("");
              return;
            }
            setId(e.target.value);
          }}
        >
          {served.map((name) => (
            <MenuItem key={name} value={name}>
              {name}
            </MenuItem>
          ))}
          <MenuItem value={otherModel}>Other…</MenuItem>
        </TextField>
      ) : (
        <TextField
          fullWidth
          label="Model ID"
          value={id}
          error={invalid("id")}
          helperText={messageFor("id") ?? "As the endpoint lists it; on Ollama: qwen3.5:9b"}
          onChange={(e) => setId(e.target.value)}
        />
      )}
      {served.length === 0 && (
        <Button className={styles.target} size="small" disabled={testing || endpoint === ""} onClick={() => void test()}>
          List the models this endpoint serves
        </Button>
      )}
      <TextField
        fullWidth
        type="number"
        label="Context tokens"
        value={context}
        error={invalid("context")}
        helperText={messageFor("context") ?? "The server's context length for this model; at least 16384"}
        onChange={(e) => setContext(e.target.value)}
      />
    </InlinePanel>
  );
};

interface EndpointsSectionProps {
  readonly endpoints: readonly EndpointSettings[];
  readonly models: readonly ModelSettings[];
  readonly outcomes: CheckOutcomes;
  readonly onTest: (endpoint: string) => Promise<void>;
  readonly onAddModel: (endpoint: string, id: string) => void;
  readonly onChanged: () => Promise<void>;
}

const EndpointsSection = ({ endpoints, models, outcomes, onTest, onAddModel, onChanged }: EndpointsSectionProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [editing, setEditing] = useState<{ readonly endpoint: EndpointSettings | null } | null>(null);
  const [removing, setRemoving] = useState<EndpointSettings | null>(null);
  /** Clears the endpoint's config table and its token. A failure is thrown, so the confirm stays open with it. */
  const remove = async (endpoint: EndpointSettings): Promise<void> => {
    const failure =
      (await writeAll(dispatch, [{ key: `endpoints.${endpoint.name}`, values: [] }])) ?? (await saveToken(dispatch, endpoint.name, ""));
    await onChanged();
    if (failure !== null) {
      throw new Error(failure);
    }
  };
  const columns: readonly DataTableColumn<EndpointSettings>[] = [
    {
      key: "name",
      header: "Name",
      render: (endpoint) => {
        const outcome = outcomes[endpoint.name];
        return (
          <>
            <div className={styles.nameLine}>
              <span className={styles.mono}>{endpoint.name}</span>
              <StatusDot {...healthOf(outcome)} showLabel />
            </div>
            {outcome !== undefined && (
              <CheckResult
                endpoint={endpoint.name}
                outcome={outcome}
                models={models}
                onAddModel={(id) => onAddModel(endpoint.name, id)}
              />
            )}
          </>
        );
      },
    },
    { key: "url", header: "URL", render: (endpoint) => <span className={styles.mono}>{endpoint.url}</span> },
    { key: "api", header: "API", render: (endpoint) => endpoint.api },
    { key: "probe", header: "Probe", render: (endpoint) => endpoint.probe },
    {
      key: "timeouts",
      header: "Timeouts",
      render: (endpoint) => <span className={styles.muted}>{`${endpoint.request_timeout} / ${endpoint.idle_timeout}`}</span>,
    },
    { key: "token", header: "Token", render: (endpoint) => <span className={styles.muted}>{tokenNote(outcomes[endpoint.name])}</span> },
    {
      key: "actions",
      header: "Actions",
      render: (endpoint) => (
        <div className={styles.actions}>
          <Button className={styles.target} size="small" onClick={() => void onTest(endpoint.name)}>
            Test connection
          </Button>
          <Button className={styles.target} size="small" onClick={() => setEditing({ endpoint })}>
            Edit…
          </Button>
          <Button className={styles.target} size="small" onClick={() => setRemoving(endpoint)}>
            Remove…
          </Button>
        </div>
      ),
    },
  ];
  const removingUsers = removing === null ? [] : models.filter((model) => model.endpoint === removing.name).map((model) => model.alias);
  return (
    <section className={styles.section} aria-label="Endpoints">
      <h2 className={styles.heading}>Endpoints</h2>
      <div className={styles.scroll}>
        <DataTable
          label="Endpoints table"
          columns={columns}
          rows={endpoints}
          rowKey={(endpoint) => endpoint.name}
          empty={<p className={styles.emptyTitle}>No endpoints yet</p>}
        />
      </div>
      <Button className={`${styles.target} ${styles.add}`} variant="outlined" onClick={() => setEditing({ endpoint: null })}>
        Add endpoint…
      </Button>
      {editing !== null && <EndpointPanel endpoint={editing.endpoint} onClose={() => setEditing(null)} onSaved={onChanged} />}
      {removing !== null && (
        <ConfirmDialog
          open
          title={`Remove ${removing.name}?`}
          confirmLabel="Remove"
          tone="danger"
          onConfirm={() => remove(removing)}
          onClose={() => setRemoving(null)}
        >
          <p>
            {`Removes the endpoint ${removing.name} and its token from secrets.env. ${
              removingUsers.length === 0 ? "No models use it." : `Models that use it, ${removingUsers.join(", ")}, can't reach it after this.`
            }`}
          </p>
        </ConfirmDialog>
      )}
    </section>
  );
};

interface ModelsSectionProps {
  readonly models: readonly ModelSettings[];
  readonly endpoints: readonly EndpointSettings[];
  readonly defaultModel: string;
  readonly outcomes: CheckOutcomes;
  readonly adding: ModelDraft | null;
  readonly onAdd: (start: ModelDraft | null) => void;
  readonly onTest: (endpoint: string) => Promise<void>;
  readonly onChanged: () => Promise<void>;
}

const ModelsSection = ({ models, endpoints, defaultModel, outcomes, adding, onAdd, onTest, onChanged }: ModelsSectionProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [error, setError] = useState<string | null>(null);
  const [removing, setRemoving] = useState<ModelSettings | null>(null);
  const write = async (alias: string, key: string, value: string): Promise<void> => {
    const failure = await writeAll(dispatch, [{ key: `models.${alias}.${key}`, values: [value] }]);
    setError(failure);
    if (failure === null) {
      await onChanged();
    }
  };
  const setDefault = async (alias: string): Promise<void> => {
    const failure = await writeAll(dispatch, [{ key: "runner.model", values: alias === "" ? [] : [alias] }]);
    setError(failure);
    if (failure === null) {
      await onChanged();
    }
  };
  /** ws refuses to remove the default model, so it is cleared first and put back if the removal fails. A failure is thrown, so the confirm stays open with it. */
  const remove = async (model: ModelSettings): Promise<void> => {
    const wasDefault = model.alias === defaultModel;
    let failure = wasDefault ? await writeAll(dispatch, [{ key: "runner.model", values: [] }]) : null;
    failure ??= await writeAll(dispatch, [{ key: `models.${model.alias}`, values: [] }]);
    if (failure !== null && wasDefault) {
      await writeAll(dispatch, [{ key: "runner.model", values: [model.alias] }]);
    }
    await onChanged();
    if (failure !== null) {
      throw new Error(failure);
    }
  };
  const endpointChoices: readonly Choice[] = endpoints.map((endpoint) => ({ value: endpoint.name, label: endpoint.name }));
  const defaultChoices: readonly Choice[] = [{ value: "", label: "None" }, ...models.map((model) => ({ value: model.alias, label: model.alias }))];
  const firstEndpoint = endpoints[0]?.name ?? "";
  const columns: readonly DataTableColumn<ModelSettings>[] = [
    { key: "alias", header: "Alias", render: (model) => <span className={styles.mono}>{model.alias}</span> },
    {
      key: "endpoint",
      header: "Endpoint",
      render: (model) => (
        <SelectCell
          label={`Endpoint for ${model.alias}`}
          value={model.endpoint}
          choices={endpointChoices}
          onCommit={(value) => void write(model.alias, "endpoint", value)}
        />
      ),
    },
    {
      key: "id",
      header: "ID",
      render: (model) => (
        <TextCell label={`ID for ${model.alias}`} wide value={model.id} onCommit={(value) => void write(model.alias, "id", value)} />
      ),
    },
    {
      key: "context",
      header: "Context",
      render: (model) => (
        <TextCell
          label={`Context for ${model.alias}`}
          type="number"
          value={String(model.context_tokens)}
          onCommit={(value) => void write(model.alias, "context_tokens", value)}
        />
      ),
    },
    {
      key: "maxOutput",
      header: "Max output",
      render: (model) => (
        <TextCell
          label={`Max output for ${model.alias}`}
          type="number"
          value={String(model.max_output)}
          onCommit={(value) => void write(model.alias, "max_output", value)}
        />
      ),
    },
    {
      key: "temperature",
      header: "Temperature",
      render: (model) => (
        <TextCell
          label={`Temperature for ${model.alias}`}
          type="number"
          value={String(model.temperature)}
          onCommit={(value) => void write(model.alias, "temperature", value)}
        />
      ),
    },
    {
      key: "reasoning",
      header: "Reasoning",
      render: (model) => (
        <SelectCell
          label={`Reasoning for ${model.alias}`}
          value={model.reasoning}
          choices={reasoningChoices}
          onCommit={(value) => void write(model.alias, "reasoning", value)}
        />
      ),
    },
    {
      key: "actions",
      header: "Actions",
      render: (model) => (
        <Button className={styles.target} size="small" aria-label={`Remove ${model.alias}`} onClick={() => setRemoving(model)}>
          Remove…
        </Button>
      ),
    },
  ];
  return (
    <section className={styles.section} aria-label="Models">
      <h2 className={styles.heading}>Models</h2>
      <SectionError message={error} />
      {models.length === 0 ? (
        <div className={styles.empty}>
          <p className={styles.emptyTitle}>No models yet</p>
          <p className={styles.caption}>
            {endpoints.length === 0
              ? "Add an endpoint first, test it, then add a model from the models it serves."
              : "Test an endpoint above to see the models it serves, then add one. A model is what a ws runner agent runs on; set one as the default model so agents can start without naming one."}
          </p>
        </div>
      ) : (
        <>
          <div className={styles.scroll}>
            <DataTable label="Models table" columns={columns} rows={models} rowKey={(model) => model.alias} />
          </div>
          <div className={styles.defaultModel}>
            <span className={styles.defaultLabel}>Default model</span>
            <SelectCell label="Default model" value={defaultModel} choices={defaultChoices} onCommit={(value) => void setDefault(value)} />
          </div>
          {defaultModel === "" && (
            <p className={styles.caption}>No default model: ws runner agents need a model named until one is set here.</p>
          )}
        </>
      )}
      <Button
        className={`${styles.target} ${styles.add}`}
        variant="outlined"
        disabled={endpoints.length === 0}
        onClick={() => onAdd({ endpoint: firstEndpoint, id: "" })}
      >
        Add model…
      </Button>
      {adding !== null && (
        <AddModelPanel
          endpoints={endpoints}
          models={models}
          start={adding}
          outcomes={outcomes}
          onTest={onTest}
          onClose={() => onAdd(null)}
          onSaved={onChanged}
        />
      )}
      {removing !== null && (
        <ConfirmDialog
          open
          title={`Remove ${removing.alias}?`}
          confirmLabel="Remove"
          tone="danger"
          onConfirm={() => remove(removing)}
          onClose={() => setRemoving(null)}
        >
          <p>
            {`Agents that name ${removing.alias} can't find it after this. ${
              removing.alias === defaultModel
                ? "It is the default model, so the default is cleared first and set back if the removal fails."
                : "It is not the default model, so the default stays as it is."
            }`}
          </p>
        </ConfirmDialog>
      )}
    </section>
  );
};

/** The comma-separated server names typed; none means the empty list. */
export const splitNames = (text: string): readonly string[] =>
  text
    .split(",")
    .map((name) => name.trim())
    .filter((name) => name !== "");

interface RolesSectionProps {
  readonly settings: RunnerSettings;
  readonly onChanged: () => Promise<void>;
}

const RolesSection = ({ settings, onChanged }: RolesSectionProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [error, setError] = useState<string | null>(null);
  const write = async (role: string, key: string, values: readonly string[]): Promise<void> => {
    const failure = await writeAll(dispatch, [{ key: `runner.roles.${role}.${key}`, values }]);
    setError(failure);
    if (failure === null) {
      await onChanged();
    }
  };
  const modelChoices: readonly Choice[] = [
    { value: "", label: settings.runner.model === "" ? "Default (none set)" : `Default (runner.model: ${settings.runner.model})` },
    ...settings.models.map((model) => ({ value: model.alias, label: model.alias })),
  ];
  return (
    <section className={styles.section} aria-label="Model roles">
      <h2 className={styles.heading}>Model roles</h2>
      <SectionError message={error} />
      <div className={styles.scroll}>
        <table className={styles.table} aria-label="Model roles table">
          <thead>
            <tr>
              <th>Role</th>
              <th>Runner</th>
              <th>Model</th>
              <th>MCP servers</th>
              <th>Budget (steps)</th>
            </tr>
          </thead>
          <tbody>
            {roleNames(settings.roles).map((name) => {
              const role = roleOf(settings.roles, name);
              return (
                <tr key={name}>
                  <td className={styles.mono}>{name}</td>
                  <td>
                    <SelectCell
                      label={`Runner for ${name}`}
                      value={role.runner}
                      choices={runnerChoices}
                      onCommit={(value) => void write(name, "runner", [value])}
                    />
                  </td>
                  <td>
                    <SelectCell
                      label={`Model for ${name}`}
                      value={role.model}
                      choices={modelChoices}
                      onCommit={(value) => void write(name, "model", [value])}
                    />
                  </td>
                  <td>
                    <TextCell
                      label={`MCP servers for ${name}`}
                      value={role.mcp_servers.join(", ")}
                      placeholder="none"
                      onCommit={(value) => void write(name, "mcp_servers", splitNames(value))}
                    />
                  </td>
                  <td>
                    <TextCell
                      label={`Budget for ${name}`}
                      type="number"
                      value={String(role.max_steps)}
                      onCommit={(value) => void write(name, "max_steps", [value])}
                    />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
};

/** Settings › Models: the runner service, the endpoints and their tests, the models, and the role routing (ADR 0068, ADR 0071). */
export const ModelsGroup = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const [settings, setSettings] = useState<RunnerSettings | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [status, setStatus] = useState<DaemonStatus | null>(null);
  const [statusError, setStatusError] = useState<string | null>(null);
  const [restarting, setRestarting] = useState(false);
  const [outcomes, setOutcomes] = useState<CheckOutcomes>({});
  const [adding, setAdding] = useState<ModelDraft | null>(null);
  const test = useCallback(
    async (name: string): Promise<void> => {
      const result = await dispatch(checkRunner({ endpoint: name, model: "" }));
      const outcome: CheckOutcome = checkRunner.fulfilled.match(result)
        ? { result: result.payload }
        : { error: result.payload ?? { code: "internal", message: result.error.message ?? "the check failed" } };
      setOutcomes((current) => ({ ...current, [name]: outcome }));
    },
    [dispatch],
  );
  const refreshSettings = useCallback(async (): Promise<void> => {
    const result = await dispatch(fetchRunnerSettings());
    if (fetchRunnerSettings.fulfilled.match(result)) {
      setSettings(result.payload);
      setLoadError(null);
      return;
    }
    setLoadError(result.payload?.message ?? result.error.message ?? "reading the runner settings failed");
  }, [dispatch]);
  const refreshStatus = useCallback(async (): Promise<void> => {
    const result = await dispatch(fetchDaemonStatus());
    if (fetchDaemonStatus.fulfilled.match(result)) {
      setStatus(result.payload);
      setStatusError(null);
      return;
    }
    setStatusError(result.payload?.message ?? result.error.message ?? "reading the runner service failed");
  }, [dispatch]);
  const restart = async (): Promise<void> => {
    setRestarting(true);
    const result = await dispatch(restartDaemon());
    setRestarting(false);
    if (!restartDaemon.fulfilled.match(result)) {
      setStatusError(result.payload?.message ?? result.error.message ?? "restarting the runner service failed");
      return;
    }
    await refreshStatus();
  };
  useEffect(() => {
    void refreshStatus();
    void refreshSettings();
  }, [refreshStatus, refreshSettings]);
  return (
    <section className={styles.group} aria-label="Models">
      <PaneHeader title="Models" actions={[]} />
      <RunnerService status={status} error={statusError} onRestart={restart} restarting={restarting} />
      {loadError !== null && <Alert severity="error">{loadError}</Alert>}
      {settings === null ? (
        loadError === null && <CircularProgress size={20} aria-label="Loading models" />
      ) : (
        <>
          <EndpointsSection
            endpoints={settings.endpoints}
            models={settings.models}
            outcomes={outcomes}
            onTest={test}
            onAddModel={(endpoint, id) => setAdding({ endpoint, id })}
            onChanged={refreshSettings}
          />
          <ModelsSection
            models={settings.models}
            endpoints={settings.endpoints}
            defaultModel={settings.runner.model}
            outcomes={outcomes}
            adding={adding}
            onAdd={setAdding}
            onTest={test}
            onChanged={refreshSettings}
          />
          <RolesSection settings={settings} onChanged={refreshSettings} />
        </>
      )}
    </section>
  );
};
