import { useCallback, useId, useRef, useState, type JSX, type ReactNode } from "react";
import { SaveStatus, type SaveState } from "../../ui/SaveStatus";
import styles from "./SettingsPane.module.css";

export interface RowProps {
  readonly label: string;
  readonly help?: ReactNode;
  readonly errors: readonly (string | undefined)[];
  /** The control goes under the text, full width. */
  readonly wide?: boolean;
  /** The id of the control, so the label names it (a real `<label for>`). Leave it out for a row with several controls or a list: the label is then plain text naming the group. */
  readonly controlId?: string;
  /**
   * The control is a MUI select, whose `id` lands on a `div`, which no `<label for>` can name. The label is then a span
   * the select names itself by (`labelId` = `${controlId}-label`), and a click on it focuses the select.
   */
  readonly combobox?: boolean;
  /** The save status of an autosaved control (SaveStatus), shown after the control. */
  readonly status?: ReactNode;
  readonly children: ReactNode;
}

/** One setting: its label and help text, with the control, its save status and any error beside them. */
export const Row = ({ label, help, errors, wide = false, controlId, combobox = false, status, children }: RowProps): JSX.Element => {
  const generated = useId();
  const labelId = controlId === undefined ? generated : `${controlId}-label`;
  const shown = errors.filter((e) => e !== undefined);
  return (
    <div
      className={wide ? styles.wideRow : styles.row}
      role="group"
      {...(controlId === undefined ? { "aria-labelledby": labelId } : {})}
    >
      <div className={wide ? styles.wideText : styles.text}>
        {controlId === undefined || combobox ? (
          <span
            id={labelId}
            className={styles.label}
            onClick={combobox && controlId !== undefined ? () => document.getElementById(controlId)?.focus() : undefined}
          >
            {label}
          </span>
        ) : (
          <label id={labelId} htmlFor={controlId} className={styles.label}>
            {label}
          </label>
        )}
        {help !== undefined && <span className={styles.help}>{help}</span>}
      </div>
      <div className={styles.control}>
        {children}
        {status}
        {shown.length > 0 && (
          <span className={styles.error} role="alert">
            {shown[0]}
          </span>
        )}
      </div>
    </div>
  );
};

/** The save of one field: its state, and the save to run again on Retry. */
export interface RowSaves {
  /** The SaveStatus of a field's control; a failure shows Retry. */
  readonly status: (key: string) => ReactNode;
  /** Runs a save for a field. Resolves true when it saved; a rejected save resolves false (and shows the failure). */
  readonly run: (key: string, save: () => PromiseLike<void>) => Promise<boolean>;
}

/** Tracks the save of each autosaved control in a group, one state per key. */
export const useRowSaves = (): RowSaves => {
  const [states, setStates] = useState<Readonly<Record<string, SaveState>>>({});
  const lastSave = useRef<Record<string, () => PromiseLike<void>>>({});

  const run = useCallback(async (key: string, save: () => PromiseLike<void>): Promise<boolean> => {
    lastSave.current[key] = save;
    setStates((current) => ({ ...current, [key]: "saving" }));
    try {
      await save();
      setStates((current) => ({ ...current, [key]: "saved" }));
      return true;
    } catch {
      setStates((current) => ({ ...current, [key]: "error" }));
      return false;
    }
  }, []);

  const status = (key: string): ReactNode => (
    <SaveStatus
      state={states[key] ?? "idle"}
      onRetry={() => {
        const save = lastSave.current[key];
        if (save !== undefined) {
          void run(key, save);
        }
      }}
    />
  );

  return { status, run };
};

/**
 * Turns a settled thunk result into a throw when it was rejected, so a save run by useRowSaves
 * reports the failure. The message is ws's text when there is one.
 */
export const unwrapSave = (result: {
  readonly type: string;
  readonly payload?: unknown;
  readonly error?: { readonly message?: string };
}): void => {
  if (!result.type.endsWith("/rejected")) {
    return;
  }
  const payload = result.payload as { readonly message?: unknown } | undefined;
  const message = typeof payload?.message === "string" ? payload.message : result.error?.message;
  throw new Error(message ?? "Couldn't save.");
};
