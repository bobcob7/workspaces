import { Alert, Button, Checkbox, FormControlLabel, TextField } from "@mui/material";
import { useId, useRef, useState, type FormEvent, type JSX } from "react";
import type { AppError } from "../../api";
import { Drawer } from "../../ui/Drawer";
import { useAppDispatch, useAppSelector } from "../../store";
import { createAgent, createErrorCleared } from "../agents/agentsSlice";
import { lastChoiceSet } from "../environments/environmentsSlice";
import { AttachmentBar } from "../artifacts/AttachButton";
import { insertAtSelection, useAttachments } from "../artifacts/useAttachments";
import { dialogClosed } from "../ui/uiSlice";
import { DraftCancel } from "./DraftCancel";
import { EnvironmentField, useEnvironmentPick } from "./EnvironmentField";
import { RepoSpecsField } from "./RepoSpecsField";
import { RunnerModelFields, type Runner, type RunnerModelValues } from "./RunnerModelFields";
import { ScopeField, useScopePick } from "./ScopeField";
import { useRunnerSettings } from "./useRunnerSettings";
import { usePrefilledSpecs } from "./usePrefilledSpecs";
import styles from "./NewDialog.module.css";

export { models, permissionModes } from "./RunnerModelFields";

const emptyRunner: RunnerModelValues = { runner: "claude", model: "", endpoint: "", permissionMode: "" };

/** The runner's name in "Required for …", shown when a runner that needs a task has none. */
const runnerLabel: Record<Runner, string> = {
  claude: "Claude Code",
  ws: "the ws runner",
  "claude-headless": "Claude headless",
};

const errorHint = (error: AppError): string | null => {
  if (error.code === "environment_unknown") {
    return "An environment in the scope was removed or never enrolled; reopen New agent to refresh the list.";
  }
  if (error.code === "usage" && error.message.includes("grants a scope")) {
    return "ws refuses a scope from inside a workspace; start the desktop app outside one.";
  }
  if (error.code !== "claude_untrusted") {
    return null;
  }
  const directory = typeof error.details?.["directory"] === "string" ? error.details["directory"] : null;
  return directory === null
    ? "Trust the workspace root once in Claude Code, then try again."
    : `Trust it once: cd "${directory}" && claude, accept the prompt, and exit.`;
};

export const NewAgentDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const formId = useId();
  const open = useAppSelector((s) => s.ui.dialog === "agent");
  const creating = useAppSelector((s) => s.agents.creating);
  const error = useAppSelector((s) => s.agents.createError);
  const [name, setName] = useState("");
  const [specs, setSpecs] = useState<readonly string[]>([]);
  const [prompt, setPrompt] = useState("");
  const [runnerFields, setRunnerFields] = useState<RunnerModelValues>(emptyRunner);
  const [offline, setOffline] = useState(false);
  const [triedSubmit, setTriedSubmit] = useState(false);
  const promptRef = useRef<HTMLTextAreaElement | null>(null);
  const attachments = useAttachments(
    (reference, selection) => setPrompt((current) => insertAtSelection(current, selection, reference)),
    () => promptRef.current,
  );
  const runnerSettings = useRunnerSettings(open);
  const pick = useEnvironmentPick();
  const scope = useScopePick(open, pick.environment);
  const promptRequired = runnerFields.runner === "ws" || runnerFields.runner === "claude-headless";
  const promptMissing = promptRequired && prompt.trim() === "";
  const promptNeeded = `Required for ${runnerLabel[runnerFields.runner]}`;
  const dirty = name !== "" || prompt !== "" || specs.length > 0;
  usePrefilledSpecs(open, setSpecs);
  // The drawer stays mounted, so the draft survives an accidental close; only a discard (or a started agent) clears it.
  const clearDraft = (): void => {
    setName("");
    setSpecs([]);
    setPrompt("");
    setTriedSubmit(false);
  };
  const close = (): void => {
    clearDraft();
    dispatch(dialogClosed());
    dispatch(createErrorCleared());
  };
  const changeRunner = (change: Partial<RunnerModelValues>): void => {
    setRunnerFields((current) => ({ ...current, ...change }));
  };
  const submit = async (event: FormEvent): Promise<void> => {
    event.preventDefault();
    if (scope.pending) {
      return;
    }
    if (promptMissing) {
      setTriedSubmit(true);
      promptRef.current?.focus();
      return;
    }
    const { runner, model, endpoint, permissionMode } = runnerFields;
    const remote = pick.environment === "local" ? {} : { environment: pick.environment };
    const granted = scope.visible ? { envScope: scope.selected } : {};
    const result = await dispatch(
      createAgent({ name, specs, prompt, model, permissionMode, offline, runner, endpoint, ...remote, ...granted }),
    );
    if (createAgent.fulfilled.match(result)) {
      dispatch(lastChoiceSet(pick.environment));
      clearDraft();
    }
  };
  const hint = error === null ? null : errorHint(error);
  const start = (
    <Button
      type="submit"
      form={formId}
      variant="contained"
      loading={creating}
      disabled={pick.claudeMissing || scope.pending || scope.tooMany || attachments.busy}
    >
      Start agent
    </Button>
  );
  const footer = (
    <>
      <DraftCancel dirty={dirty} disabled={creating} onLeave={close} />
      {start}
    </>
  );
  return (
    <Drawer
      open={open}
      title="New agent"
      onClose={close}
      dirty={dirty}
      busy={creating}
      footer={footer}
      primary={start}
    >
      <form id={formId} className={styles.form} onSubmit={(e) => void submit(e)}>
        <div className={styles.content}>
        <TextField
          label="Name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Fix login"
          helperText="Shown in the list, and can be changed later; the workspace id is made from it. Leave empty for a generated id."
          autoFocus
        />
        <EnvironmentField pick={pick} />
        <ScopeField pick={scope} />
        {pick.claudeMissing && <Alert severity="warning">claude isn't installed on {pick.environment}.</Alert>}
        <RepoSpecsField value={specs} onChange={setSpecs} />
        <TextField
          label="Task"
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          inputRef={promptRef}
          onPaste={attachments.onPaste}
          onDrop={attachments.onDrop}
          onDragOver={attachments.onDragOver}
          multiline
          minRows={4}
          error={promptMissing && triedSubmit}
          placeholder={
            promptRequired
              ? "What should the agent do?"
              : "What should the agent do? Leave empty to start it needing input."
          }
          helperText={promptMissing && triedSubmit ? promptNeeded : undefined}
        />
        <AttachmentBar text={prompt} onTextChange={setPrompt} attachments={attachments} />
        <RunnerModelFields {...runnerFields} settings={runnerSettings} allowHeadless onChange={changeRunner} />
        <FormControlLabel
          control={<Checkbox checked={offline} onChange={(e) => setOffline(e.target.checked)} />}
          label="Offline: use the cache as it is, without fetching"
        />
        {error !== null && (
          <Alert severity="error">
            {error.message}
            {hint !== null && <div className={styles.hint}>{hint}</div>}
          </Alert>
        )}
        </div>
      </form>
    </Drawer>
  );
};
