import { useCallback, useEffect, useRef, useState, type JSX } from "react";
import { Button } from "@mui/material";
import { CheckIcon } from "./icons";
import styles from "./SaveStatus.module.css";

export type SaveState = "idle" | "saving" | "saved" | "error";

/** How long "Saved" stays visible before the status disappears. */
const SAVED_MS = 2000;

export interface SaveStatusProps {
  readonly state: SaveState;
  readonly onRetry?: () => void;
}

// The state of one autosaved control: "Saving…", then "Saved" for 2 s, then nothing; a failure stays with Retry.
export const SaveStatus = ({ state, onRetry }: SaveStatusProps): JSX.Element | null => {
  const [savedVisible, setSavedVisible] = useState(false);

  useEffect(() => {
    if (state !== "saved") {
      setSavedVisible(false);
      return undefined;
    }
    setSavedVisible(true);
    const timer = window.setTimeout(() => setSavedVisible(false), SAVED_MS);
    return () => window.clearTimeout(timer);
  }, [state]);

  if (state === "saving") {
    return (
      <span role="status" className={styles.status}>
        Saving…
      </span>
    );
  }
  if (state === "saved" && savedVisible) {
    return (
      <span role="status" className={`${styles.status} ${styles.saved}`}>
        <span className={styles.check} aria-hidden="true">
          <CheckIcon size={16} />
        </span>
        Saved
      </span>
    );
  }
  if (state === "error") {
    return (
      <span role="alert" className={`${styles.status} ${styles.error}`}>
        Couldn&apos;t save.
        {onRetry ? (
          <Button variant="text" size="small" onClick={onRetry}>
            Retry
          </Button>
        ) : null}
      </span>
    );
  }
  return null;
};

export interface SaveStatusController {
  readonly state: SaveState;
  readonly run: (save: () => Promise<void>) => Promise<void>;
  readonly retry: () => void;
}

// Runs a save and tracks its state for a SaveStatus. A failed save does not throw out of `run`: it sets the error state,
// and `retry` runs the same save again.
export const useSaveStatus = (): SaveStatusController => {
  const [state, setState] = useState<SaveState>("idle");
  const lastSave = useRef<(() => Promise<void>) | null>(null);

  const run = useCallback(async (save: () => Promise<void>): Promise<void> => {
    lastSave.current = save;
    setState("saving");
    try {
      await save();
      setState("saved");
    } catch {
      setState("error");
    }
  }, []);

  const retry = useCallback((): void => {
    const save = lastSave.current;
    if (save) void run(save);
  }, [run]);

  return { state, run, retry };
};
