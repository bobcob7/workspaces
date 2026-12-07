import { Button } from "@mui/material";
import { useState, type JSX } from "react";
import type { Entry } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { DisabledReason } from "../../ui/DisabledReason";
import { ProgressBar } from "../../ui/ProgressBar";
import { forgetRemovedSteps } from "./agentsSlice";
import { isFailed, latestNote } from "./progress";
import { hasParent } from "./tree";
import styles from "./RootProgress.module.css";

/** The overall bar of a root workspace, which usually has children, with the latest step note (ADR 0077), and Forget for the steps removed agents keep (ADR 0092). */
export const RootProgress = ({ entry }: { readonly entry: Entry }): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const [forgetting, setForgetting] = useState(false);
  const note = useAppSelector((s) => latestNote(s.agents.entries, entry));
  const rollup = entry.rollup;
  if (hasParent(entry) || rollup === null || rollup.total <= 0) {
    return null;
  }
  const local = entry.environment === "local";
  const forget = async (): Promise<void> => {
    setForgetting(true);
    try {
      await dispatch(forgetRemovedSteps({ entry }));
    } finally {
      setForgetting(false);
    }
  };
  return (
    <div className={styles.root}>
      <ProgressBar
        label={`${entry.name} progress`}
        value={rollup.done}
        max={rollup.total}
        size="md"
        tone={isFailed(entry) ? "danger" : "accent"}
      />
      {note !== null && <p className={styles.note}>{note}</p>}
      {rollup.retained > 0 && (
        <div className={styles.removed}>
          <p className={styles.removedText}>
            {`Includes ${rollup.retained} ${rollup.retained === 1 ? "step" : "steps"} from removed agents`}
          </p>
          <Button
            size="small"
            className={styles.forget}
            disabled={!local || forgetting}
            loading={forgetting}
            aria-describedby={local ? undefined : `forget-reason-${entry.key}`}
            onClick={() => void forget()}
          >
            Forget
          </Button>
          {!local && <DisabledReason id={`forget-reason-${entry.key}`}>Only for agents on this machine</DisabledReason>}
        </div>
      )}
    </div>
  );
};
