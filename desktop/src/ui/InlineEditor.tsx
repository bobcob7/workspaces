import { useEffect, useRef, useState, type JSX, type KeyboardEvent } from "react";
import { TextField } from "@mui/material";
import { SaveStatus, useSaveStatus } from "./SaveStatus";
import styles from "./Inline.module.css";

export interface InlineEditorProps {
  readonly value: string;
  readonly label: string;
  readonly onSave: (value: string) => Promise<void>;
  readonly onCancel?: () => void;
  readonly validate?: (value: string) => string | null;
  readonly multiline?: boolean;
  readonly autoFocus?: boolean;
  /** "password" hides the text while it is typed (a token). Not used with multiline. */
  readonly inputType?: "text" | "password";
}

// A value edited in place. Enter saves (Mod+Enter when multiline), Esc reverts, leaving the field saves. A rejected save
// keeps the field in edit mode with the error text under it.
export const InlineEditor = ({
  value,
  label,
  onSave,
  onCancel,
  validate,
  multiline = false,
  autoFocus = false,
  inputType = "text",
}: InlineEditorProps): JSX.Element => {
  const [draft, setDraftState] = useState(value);
  // Blur and Enter read the ref, so they always see the latest text, even before a render.
  const draftRef = useRef(value);
  const savedRef = useRef<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const status = useSaveStatus();

  const setDraft = (next: string): void => {
    draftRef.current = next;
    setDraftState(next);
  };

  useEffect(() => {
    setDraft(value);
  }, [value]);

  const commit = async (): Promise<void> => {
    if (status.state === "saving") return;
    const next = draftRef.current;
    const problem = validate?.(next) ?? null;
    if (problem) {
      setError(problem);
      return;
    }
    // Nothing changed, or this text was already saved: leaving the field does not save again.
    if (next === value || next === savedRef.current) {
      setError(null);
      return;
    }
    let failure: string | null = null;
    await status.run(async () => {
      try {
        await onSave(next);
        savedRef.current = next;
      } catch (e) {
        failure = e instanceof Error && e.message ? e.message : "Couldn't save.";
        throw e;
      }
    });
    setError(failure);
  };

  const revert = (): void => {
    setDraft(value);
    setError(null);
    onCancel?.();
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>): void => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Escape") {
      if (status.state === "saving") return;
      e.preventDefault();
      revert();
      return;
    }
    if (e.key !== "Enter") return;
    // Multiline: Enter adds a line, Mod+Enter saves.
    if (multiline && !(e.metaKey || e.ctrlKey)) return;
    e.preventDefault();
    void commit();
  };

  return (
    <div className={styles.editor} onKeyDown={handleKeyDown}>
      <TextField
        size="small"
        label={label}
        value={draft}
        type={multiline ? undefined : inputType}
        multiline={multiline}
        autoFocus={autoFocus}
        fullWidth
        error={error !== null}
        helperText={error ?? undefined}
        onChange={(e) => {
          setDraft(e.target.value);
          setError(null);
        }}
        onBlur={() => {
          void commit();
        }}
      />
      {status.state !== "error" ? <SaveStatus state={status.state} /> : null}
    </div>
  );
};
