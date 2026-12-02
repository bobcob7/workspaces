import { Alert, Button, TextField } from "@mui/material";
import { useId, useState, type FormEvent, type JSX } from "react";
import { Drawer } from "../../ui/Drawer";
import { useAppDispatch, useAppSelector, useAppStore } from "../../store";
import { randomToken } from "../agents/names";
import { lastChoiceSet } from "../environments/environmentsSlice";
import { openTerminal, shellKey } from "../terminals/terminalsSlice";
import { dialogClosed, lastNotice, sectionChosen, selected } from "../ui/uiSlice";
import { DraftCancel } from "./DraftCancel";
import { EnvironmentField, useEnvironmentPick } from "./EnvironmentField";
import { RepoSpecsField } from "./RepoSpecsField";
import { usePrefilledSpecs } from "./usePrefilledSpecs";
import styles from "./NewDialog.module.css";

export const NewShellDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const store = useAppStore();
  const formId = useId();
  const open = useAppSelector((s) => s.ui.dialog === "shell");
  const [name, setName] = useState("");
  const [specs, setSpecs] = useState<readonly string[]>([]);
  const [starting, setStarting] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const pick = useEnvironmentPick();
  usePrefilledSpecs(open, setSpecs);
  const dirty = name !== "" || specs.length > 0;
  const close = (): void => {
    setName("");
    setSpecs([]);
    setFailure(null);
    dispatch(dialogClosed());
  };
  const submit = async (event: FormEvent): Promise<void> => {
    event.preventDefault();
    if (starting) {
      return;
    }
    // ws picks the workspace id, so the terminal has a key of its own until
    // ws list shows its workspace (shellLinks).
    const key = shellKey(randomToken());
    const trimmed = name.trim();
    setStarting(true);
    setFailure(null);
    // The drawer waits for the shell: a failed start keeps the draft open and says why.
    await dispatch(
      openTerminal({
        key,
        title: trimmed === "" ? "New shell" : trimmed,
        spec:
          pick.environment === "local"
            ? { kind: "shell", name: trimmed, specs }
            : { kind: "shell", name: trimmed, specs, environment: pick.environment },
        openedAt: Date.now(),
      }),
    );
    const state = store.getState();
    if (state.terminals.items.find((t) => t.key === key)?.state === "exited") {
      setStarting(false);
      setFailure(lastNotice(state)?.message ?? "Couldn't start the shell.");
      return;
    }
    dispatch(lastChoiceSet(pick.environment));
    dispatch(selected(key));
    dispatch(sectionChosen("agents"));
    setStarting(false);
    close();
  };
  const start = (
    <Button type="submit" form={formId} variant="contained" loading={starting}>
      Start shell
    </Button>
  );
  const footer = (
    <>
      <DraftCancel dirty={dirty} disabled={starting} onLeave={close} />
      {start}
    </>
  );
  return (
    <Drawer
      open={open}
      title="New shell"
      onClose={close}
      dirty={dirty}
      busy={starting}
      footer={footer}
      primary={start}
    >
      <form id={formId} className={styles.form} onSubmit={(e) => void submit(e)}>
        <div className={styles.content}>
          <TextField
            label="Name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="API bump"
            helperText="Shown in the list, and can be changed later. Leave empty for a generated id."
            autoFocus
          />
          <EnvironmentField pick={pick} />
          <RepoSpecsField value={specs} onChange={setSpecs} />
          <Alert severity="info">
            The workspace lives as long as its shell: exiting the shell, or quitting this app, removes it.
          </Alert>
          {failure !== null && <Alert severity="error">{failure}</Alert>}
        </div>
      </form>
    </Drawer>
  );
};
