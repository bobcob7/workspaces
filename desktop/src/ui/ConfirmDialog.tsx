import { useEffect, useId, useState, type JSX, type ReactNode } from "react";
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle } from "@mui/material";
import styles from "./ConfirmDialog.module.css";

export interface ConfirmDialogProps {
  readonly open: boolean;
  readonly title: string;
  readonly children: ReactNode;
  readonly confirmLabel: string;
  readonly cancelLabel?: string;
  readonly onConfirm: () => Promise<void> | void;
  readonly onClose: () => void;
  readonly tone?: "danger" | "default";
  /** A real variant of the action, such as a checkbox ("Also remove the 3 agents it started"). */
  readonly extra?: ReactNode;
}

function messageOf(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  return "Something went wrong. Try again.";
}

// A small modal that asks before an action that can't be undone. It stays open while onConfirm runs and
// when it fails, and closes only when onConfirm succeeds.
export const ConfirmDialog = ({
  open,
  title,
  children,
  confirmLabel,
  cancelLabel = "Cancel",
  onConfirm,
  onClose,
  tone = "default",
  extra,
}: ConfirmDialogProps): JSX.Element => {
  const titleId = useId();
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // A new opening starts clean: an error from the last attempt does not carry over.
  useEffect(() => {
    if (open) setError(null);
  }, [open]);

  const close = (): void => {
    if (!running) onClose();
  };

  const confirm = async (): Promise<void> => {
    setRunning(true);
    setError(null);
    try {
      await onConfirm();
      setRunning(false);
      onClose();
    } catch (caught) {
      setError(messageOf(caught));
      setRunning(false);
    }
  };

  return (
    <Dialog open={open} onClose={close} maxWidth="xs" aria-labelledby={titleId}>
      <DialogTitle id={titleId}>{title}</DialogTitle>
      <DialogContent>
        {children}
        {extra}
        {error ? <Alert severity="error">{error}</Alert> : null}
      </DialogContent>
      <DialogActions className={styles.actions}>
        <Button autoFocus onClick={close} disabled={running}>
          {cancelLabel}
        </Button>
        <Button
          variant="contained"
          color={tone === "danger" ? "error" : "primary"}
          loading={running}
          disabled={running}
          onClick={() => void confirm()}
        >
          {confirmLabel}
        </Button>
      </DialogActions>
    </Dialog>
  );
};
