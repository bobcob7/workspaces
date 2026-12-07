import type { JSX } from "react";
import type { Entry } from "../../api";
import { useAppSelector } from "../../store";
import { isFailed, latestNote } from "./progress";
import { ProgressBar } from "../../ui/ProgressBar";
import { hasParent } from "./tree";
import styles from "./RootProgress.module.css";

/** The overall bar of a root workspace, which usually has children, with the latest step note (ADR 0077). */
export const RootProgress = ({ entry }: { readonly entry: Entry }): JSX.Element | null => {
  const note = useAppSelector((s) => latestNote(s.agents.entries, entry));
  const rollup = entry.rollup;
  if (hasParent(entry) || rollup === null) {
    return null;
  }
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
    </div>
  );
};
