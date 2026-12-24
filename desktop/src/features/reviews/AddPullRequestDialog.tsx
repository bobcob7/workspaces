import { Alert, Button, TextField } from "@mui/material";
import { useId, useState, type FormEvent, type JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { Drawer } from "../../ui/Drawer";
import { EnvironmentField, useEnvironmentPick } from "../create/EnvironmentField";
import { groupChosen } from "../settings/settingsSlice";
import { sectionChosen } from "../ui/uiSlice";
import { useEnvironmentBlock } from "./remote";
import { addDialogClosed, addPrByUrl, type AddDialog, type AddUrlRequest } from "./reviewsSlice";
import styles from "./AddPullRequestDialog.module.css";

const AddForm = ({ dialog }: { readonly dialog: AddDialog }): JSX.Element => {
  const dispatch = useAppDispatch();
  const fieldId = useId();
  const errorId = useId();
  const [url, setUrl] = useState("");
  const [empty, setEmpty] = useState(false);
  const pick = useEnvironmentPick();
  const block = useEnvironmentBlock(pick.environment);
  const reason = block !== "" ? block : pick.claudeMissing ? `claude isn't installed on ${pick.environment}` : "";
  const { busy, error } = dialog;
  const submit = (then: AddUrlRequest["then"]): void => {
    if (busy || reason !== "") {
      return;
    }
    setEmpty(url.trim() === "");
    if (url.trim() !== "") {
      void dispatch(addPrByUrl({ url: url.trim(), environment: pick.environment, picked: pick.visible, then }));
    }
  };
  const onSubmit = (event: FormEvent): void => {
    event.preventDefault();
    submit("review");
  };
  const openForges = (): void => {
    dispatch(addDialogClosed());
    dispatch(groupChosen("forges"));
    dispatch(sectionChosen("settings"));
  };
  const describedBy = error === null ? `${fieldId}-helper-text` : `${fieldId}-helper-text ${errorId}`;
  return (
    <form className={styles.form} onSubmit={onSubmit} noValidate>
      <TextField
        id={fieldId}
        label="Pull request URL"
        placeholder="https://github.com/owner/repo/pull/123"
        value={url}
        onChange={(e) => {
          setUrl(e.target.value);
          setEmpty(false);
        }}
        autoFocus
        error={empty || error !== null}
        helperText={empty ? "Paste a pull request URL" : "From GitHub or Forgejo. The host must be listed in Settings › Forges."}
        slotProps={{
          htmlInput: { className: styles.mono, "aria-describedby": describedBy, inputMode: "url" },
          inputLabel: { shrink: true },
        }}
      />
      <EnvironmentField pick={pick} />
      {reason !== "" && <Alert severity="warning">{reason}</Alert>}
      {error !== null && (
        <Alert severity="error" id={errorId}>
          {error.message}
          {/* Under the message, not as the Alert's action: beside it both are squeezed. */}
          {error.code === "host_not_configured" && (
            <div>
              <Button size="small" color="inherit" variant="outlined" className={styles.forges} onClick={openForges}>
                Open Settings › Forges
              </Button>
            </div>
          )}
        </Alert>
      )}
      <div className={styles.actions}>
        <Button onClick={() => dispatch(addDialogClosed())} disabled={busy}>
          Cancel
        </Button>
        <Button onClick={() => submit("options")} disabled={busy || reason !== ""}>
          Review with options…
        </Button>
        <Button type="submit" variant="contained" loading={busy} disabled={reason !== ""}>
          Review
        </Button>
      </div>
    </form>
  );
};

/** Review a pull request: paste its URL, and ws reviews it (ADR 0098). */
export const AddPullRequestDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.reviews.addDialog);
  return (
    <Drawer open={dialog !== null} title="Review a pull request" onClose={() => dispatch(addDialogClosed())} busy={dialog?.busy === true}>
      {dialog !== null && <AddForm dialog={dialog} />}
    </Drawer>
  );
};
