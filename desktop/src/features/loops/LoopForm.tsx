import { Alert, Button, FormControlLabel, FormHelperText, Switch, TextField } from "@mui/material";
import { useEffect, useState, type FormEvent, type JSX } from "react";
import type { AppError, Loop, NewLoop } from "../../api";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { EnvironmentField, useEnvironmentPick } from "../create/EnvironmentField";
import { lastChoiceSet } from "../environments/environmentsSlice";
import { formDirtyChanged } from "./loopsSlice";
import { useAppDispatch } from "../../store";
import { ConfirmRemoteCodeDialog } from "./ConfirmRemoteCodeDialog";
import { RepoSpecsField } from "../create/RepoSpecsField";
import { RunnerModelFields, type RunnerModelValues } from "../create/RunnerModelFields";
import { useRunnerSettings } from "../create/useRunnerSettings";
import { AmountInput } from "./AmountInput";
import {
  emptyValues,
  formErrors,
  isValid,
  loopLabel,
  requestOf,
  slugOf,
  valuesOf,
  type LoopFormErrors,
  type LoopFormValues,
} from "./formValues";
import { periodUnits, timeoutUnits } from "./period";
import styles from "./LoopsPane.module.css";
import { VarsEditor } from "./VarsEditor";

/** The value field each error belongs to, so an error shows once that field is changed. */
const errorFields: Readonly<Record<keyof LoopFormErrors, keyof LoopFormValues>> = {
  title: "title",
  every: "period",
  keep: "keep",
  prompt: "prompt",
  scriptTimeout: "scriptTimeout",
  vars: "vars",
};

const bypassMode = "bypassPermissions";

export interface LoopFormProps {
  /** The loop to edit; absent for a new loop. */
  readonly loop?: Loop;
  readonly error: AppError | null;
  readonly submitting: boolean;
  /** Saves the loop; resolves to the error when it failed, or null when it was saved. */
  readonly onSubmit: (request: NewLoop) => Promise<AppError | null>;
  readonly onCancel: () => void;
}

interface Changes {
  readonly scriptChanged: boolean;
  readonly bypassChanged: boolean;
}

/** What in a remote loop needs the person's confirmation: a new or changed script, or a newly bypassed agent (R3). */
const changesOf = (request: NewLoop, loop: Loop | undefined): Changes => {
  const script = request.script ?? "";
  return {
    scriptChanged: script !== "" && script !== (loop?.script ?? ""),
    bypassChanged: request.permissionMode === bypassMode && request.permissionMode !== (loop?.permissionMode ?? ""),
  };
};

interface Pending extends Changes {
  readonly request: NewLoop;
}

/** The loop form for add and edit: sections for schedule, prompt, repos, agent, gate script, and variables. */
export const LoopForm = (props: LoopFormProps): JSX.Element => {
  const { loop, error, submitting, onSubmit, onCancel } = props;
  const [values, setValues] = useState<LoopFormValues>(() => (loop === undefined ? emptyValues : valuesOf(loop)));
  const [touched, setTouched] = useState<ReadonlySet<keyof LoopFormValues>>(new Set());
  const [submitted, setSubmitted] = useState(false);
  const dispatch = useAppDispatch();
  const basePick = useEnvironmentPick();
  const [chosen, setChosen] = useState<string | null>(null);
  const pick = { ...basePick, choose: (name: string): void => { setChosen(name); basePick.choose(name); } };
  const [pending, setPending] = useState<Pending | null>(null);
  const [initial] = useState(() => (loop === undefined ? emptyValues : valuesOf(loop)));
  const [discarding, setDiscarding] = useState(false);
  const dirty = JSON.stringify(values) !== JSON.stringify(initial);
  useEffect(() => {
    dispatch(formDirtyChanged(dirty));
  }, [dirty, dispatch]);
  useEffect(() => () => {
    dispatch(formDirtyChanged(false));
  }, [dispatch]);
  const runnerSettings = useRunnerSettings(true);
  const environment = loop === undefined ? pick.environment : loop.environment;
  const unavailable = loop === undefined && chosen !== null && chosen !== environment;
  const errors = formErrors(values);
  const hasScript = values.script.trim() !== "";
  const slug = slugOf(values.title);
  const idHelp = loop ? `ID: ${loop.name}; the ID can't be changed` : slug === "" ? undefined : `ID: ${slug}`;
  const patch = <K extends keyof LoopFormValues>(field: K, value: LoopFormValues[K]): void => {
    setValues((current) => ({ ...current, [field]: value }));
    setTouched((current) => new Set(current).add(field));
  };
  const patchAgent = (change: Partial<RunnerModelValues>): void => {
    setValues((current) => ({ ...current, ...change }));
  };
  const messageFor = (field: keyof LoopFormErrors): string | undefined =>
    submitted || touched.has(errorFields[field]) ? errors[field] : undefined;
  const submit = (event: FormEvent): void => {
    event.preventDefault();
    setSubmitted(true);
    if (!isValid(values)) {
      return;
    }
    if (unavailable) {
      return;
    }
    const request = requestOf(values);
    if (environment === "local") {
      void onSubmit(request);
      return;
    }
    const remote: NewLoop = {
      ...request,
      environment,
      ...(loop === undefined ? {} : { previous: { ...requestOf(valuesOf(loop)), environment } }),
    };
    const changes = changesOf(request, loop);
    if (changes.scriptChanged || changes.bypassChanged) {
      setPending({ ...changes, request: remote });
      return;
    }
    void onSubmit(remote);
  };
  // The dialog stays open until the save settles; a failed save keeps it open with the error.
  const confirm = async ({ request }: Pending): Promise<void> => {
    if (loop === undefined) {
      dispatch(lastChoiceSet(environment));
    }
    const failed = await onSubmit({ ...request, confirmed: true });
    if (failed !== null) {
      throw new Error(failed.message);
    }
    setPending(null);
  };
  // Cancel with unsaved edits asks first; Discard leaves without saving.
  const cancel = (): void => {
    if (dirty) {
      setDiscarding(true);
      return;
    }
    onCancel();
  };
  return (
    <form className={styles.form} onSubmit={submit} aria-label={loop ? "Edit loop" : "New loop"} noValidate>
      <h2 className={styles.formTitle}>{loop ? `Edit ${loopLabel(loop)}` : "New loop"}</h2>
      {loop === undefined ? (
        <EnvironmentField pick={pick} />
      ) : (
        loop.environment !== "local" && <p className={styles.muted}>{`Environment: ${loop.environment}`}</p>
      )}
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Schedule</legend>
        <TextField
          label="Name"
          required
          placeholder="Nightly deps bump"
          value={values.title}
          onChange={(e) => patch("title", e.target.value)}
          error={messageFor("title") !== undefined}
          helperText={messageFor("title") ?? idHelp}
          size="small"
          fullWidth
        />
        <AmountInput
          label="Every"
          value={values.period}
          units={periodUnits}
          onChange={(period) => patch("period", period)}
          error={messageFor("every")}
          helperText="5 minutes to 7 days"
        />
        <TextField
          label="Keep runs"
          type="number"
          value={values.keep}
          onChange={(e) => patch("keep", e.target.value)}
          error={messageFor("keep") !== undefined}
          helperText={messageFor("keep") ?? "How many runs' workspaces to keep"}
          slotProps={{ htmlInput: { min: 1, max: 50 } }}
          size="small"
          fullWidth
        />
      </fieldset>
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Prompt</legend>
        <TextField
          label="Prompt"
          required
          multiline
          minRows={6}
          maxRows={16}
          value={values.prompt}
          onChange={(e) => patch("prompt", e.target.value)}
          error={messageFor("prompt") !== undefined}
          helperText={messageFor("prompt") ?? "A Go template: {{.Vars.KEY}}, {{.Stdout}}, {{.Stderr}}, {{.Name}}, {{.Title}}"}
          slotProps={{ htmlInput: { className: styles.mono } }}
          size="small"
          fullWidth
        />
      </fieldset>
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Repos</legend>
        <RepoSpecsField value={values.specs} onChange={(specs) => patch("specs", specs)} />
      </fieldset>
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Agent</legend>
        <RunnerModelFields
          runner={values.runner}
          model={values.model}
          endpoint={values.endpoint}
          permissionMode={values.permissionMode}
          settings={runnerSettings}
          fixedRunner={values.otherRunner}
          onChange={patchAgent}
        />
        <FormControlLabel
          className={styles.switchRow}
          control={<Switch checked={values.hidden} onChange={(e) => patch("hidden", e.target.checked)} />}
          label="Hide runs in Agents"
        />
        <FormHelperText>Blocked runs and runs that need attention are shown anyway</FormHelperText>
      </fieldset>
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Gate script</legend>
        <TextField
          label="Script"
          multiline
          minRows={4}
          maxRows={12}
          value={values.script}
          onChange={(e) => patch("script", e.target.value)}
          helperText="Runs with /bin/sh -c at each run; the run starts only if it exits 0. Its output is {{.Stdout}} and {{.Stderr}} in the prompt"
          slotProps={{ htmlInput: { className: styles.mono } }}
          size="small"
          fullWidth
        />
        {hasScript && (
          <AmountInput
            label="Timeout"
            value={values.scriptTimeout}
            units={timeoutUnits}
            onChange={(timeout) => patch("scriptTimeout", timeout)}
            error={messageFor("scriptTimeout")}
            helperText="1 second to 10 minutes"
          />
        )}
      </fieldset>
      <fieldset className={styles.section}>
        <legend className={styles.legend}>Variables</legend>
        <VarsEditor rows={values.vars} onChange={(vars) => patch("vars", vars)} />
        {messageFor("vars") !== undefined && <FormHelperText error>{messageFor("vars")}</FormHelperText>}
      </fieldset>
      {pending !== null && (
        <ConfirmRemoteCodeDialog
          environment={environment}
          every={pending.request.every}
          script={pending.scriptChanged ? (pending.request.script ?? "") : ""}
          scriptChanged={pending.scriptChanged}
          bypassChanged={pending.bypassChanged}
          onConfirm={() => confirm(pending)}
          onCancel={() => setPending(null)}
        />
      )}
      {unavailable && <Alert severity="warning">{`${chosen} is no longer available; pick an environment to continue`}</Alert>}
      {error !== null && <Alert severity="error">{error.message}</Alert>}
      <div className={styles.formButtons}>
        <Button onClick={cancel}>Cancel</Button>
        <Button type="submit" variant="contained" loading={submitting}>
          Save
        </Button>
      </div>
      <ConfirmDialog
        open={discarding}
        title="Discard changes?"
        confirmLabel="Discard"
        tone="danger"
        onConfirm={onCancel}
        onClose={() => setDiscarding(false)}
      >
        Your edits to this loop won't be saved.
      </ConfirmDialog>
    </form>
  );
};
