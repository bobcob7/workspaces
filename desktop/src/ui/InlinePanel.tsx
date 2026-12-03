import { useId, type FormEvent, type JSX, type KeyboardEvent, type ReactNode } from "react";
import { Alert, Button } from "@mui/material";
import styles from "./Inline.module.css";

export interface InlinePanelProps {
  readonly open: boolean;
  readonly title: string;
  readonly submitLabel: string;
  readonly onSubmit: () => Promise<void> | void;
  readonly onCancel: () => void;
  readonly busy?: boolean;
  /** Keeps the submit button disabled while the form can't be submitted as it stands (a field error). */
  readonly submitDisabled?: boolean;
  readonly error?: string | null;
  readonly children: ReactNode;
}

// A short form (up to three fields) that opens under its trigger. Enter in a field submits; Esc cancels unless busy.
export const InlinePanel = ({
  open,
  title,
  submitLabel,
  onSubmit,
  onCancel,
  busy = false,
  submitDisabled = false,
  error,
  children,
}: InlinePanelProps): JSX.Element | null => {
  const titleId = useId();
  if (!open) return null;

  const handleSubmit = (e: FormEvent<HTMLFormElement>): void => {
    e.preventDefault();
    if (busy) return;
    void onSubmit();
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLFormElement>): void => {
    if (e.key !== "Escape" || busy) return;
    e.preventDefault();
    onCancel();
  };

  return (
    <form className={styles.panel} aria-labelledby={titleId} onSubmit={handleSubmit} onKeyDown={handleKeyDown}>
      <h3 id={titleId} className={styles.title}>
        {title}
      </h3>
      {children}
      {error ? <Alert severity="error">{error}</Alert> : null}
      <div className={styles.footer}>
        <Button variant="text" onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" variant="contained" loading={busy} disabled={submitDisabled}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
};
