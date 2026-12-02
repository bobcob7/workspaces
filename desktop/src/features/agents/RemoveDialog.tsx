import { Checkbox, FormControlLabel } from "@mui/material";
import { useMemo, useState, type JSX } from "react";
import type { Entry } from "../../api";
import { ArrowReturnIcon } from "../../ui/icons";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { repoLabel } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { removeEntry } from "./agentsSlice";
import { descendantsOf, statusLabels, sweptWithRemoval } from "./status";
import styles from "./RemoveDialog.module.css";

const removeWarning = (entry: Entry): string =>
  entry.workspaceId === null
    ? `This deletes the Claude Code session ${entry.sessionId ?? ""}. Its transcript stays available through claude --resume.`
    : `This stops the agent and deletes ${entry.path}, including uncommitted changes, unpushed commits, and stashes.`;

// Indent per tree level. No spacing token is 14px, so the step is named here rather than written inline.
const TREE_INDENT_PX = 14;

const plural = (n: number, word: string): string => `${n} ${word}${n === 1 ? "" : "s"}`;

/** The message of a rejected thunk's value, which is an app error rather than an Error. */
export const asError = (caught: unknown, fallback: string): Error => {
  if (caught instanceof Error) return caught;
  const message = typeof caught === "object" && caught !== null && "message" in caught ? caught.message : undefined;
  return new Error(typeof message === "string" && message !== "" ? message : fallback);
};

const describe = (entry: Entry): string => {
  const repos = entry.repos.map((r) => repoLabel(r.id, r.ref)).join(", ");
  const kind = entry.review !== null ? "review · its findings are kept" : statusLabels[entry.status].toLowerCase();
  return repos === "" ? kind : `${repos} · ${kind}`;
};

export interface RemoveDialogProps {
  readonly entry: Entry;
  readonly open: boolean;
  readonly onClose: () => void;
}

/**
 * Confirms removing an entry. A workspace that started others lists them,
 * since ws rm removes them first, and offers to keep them (ADR 0044).
 * The dialog stays open while the removal runs and shows a failure inline.
 */
export const RemoveDialog = ({ entry, open, onClose }: RemoveDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  // Select the stored array and derive the descendants: a selector that builds a new array returns a new reference on every call (T38, F8).
  const entries = useAppSelector((s) => s.agents.entries);
  const descendants = useMemo(() => descendantsOf(entries, entry), [entries, entry]);
  const [keepChildren, setKeepChildren] = useState(false);
  const swept = sweptWithRemoval(descendants, entry);
  const removing = keepChildren ? 1 + swept.size : descendants.length + 1;
  const otherEnvironments = [
    ...new Set(descendants.map((d) => d.entry.environment).filter((env) => env !== entry.environment)),
  ].sort();
  const title =
    descendants.length === 0
      ? `Remove agent ${entry.name}?`
      : `Remove ${entry.name} and ${plural(descendants.length, "agent")} it started?`;
  return (
    <ConfirmDialog
      open={open}
      title={title}
      tone="danger"
      confirmLabel={descendants.length === 0 ? "Remove" : `Remove ${plural(removing, "agent")}`}
      onClose={onClose}
      onConfirm={async () => {
        try {
          await dispatch(removeEntry({ ...entry, keepChildren })).unwrap();
        } catch (caught) {
          throw asError(caught, "Couldn't remove the agent.");
        }
      }}
      extra={
        descendants.length === 0 ? undefined : (
          <FormControlLabel
            control={<Checkbox checked={keepChildren} onChange={(e) => setKeepChildren(e.target.checked)} />}
            label="Keep the agents it started on this environment; they become top-level"
          />
        )
      }
    >
      {descendants.length === 0 ? (
        <p>{removeWarning(entry)}</p>
      ) : (
        <>
          <p>Their agents are stopped and deleted, and their workspaces removed with anything not pushed:</p>
          <ul className={styles.tree} aria-label="Removed with it">
            <li>
              <b>{entry.name}</b> <span className={styles.muted}>{describe(entry)}</span>
            </li>
            {descendants.map(({ entry: d, depth }) => (
              <li key={d.key} style={{ paddingLeft: `${depth * TREE_INDENT_PX}px` }} className={keepChildren && !swept.has(d.key) ? styles.kept : undefined}>
                <ArrowReturnIcon /> <b>{d.name}</b> <span className={styles.muted}>{describe(d)}</span>
              </li>
            ))}
          </ul>
          {otherEnvironments.length > 0 && (
            <p>
              {`Workspaces on other environments (${otherEnvironments.join(", ")}) are removed by the controller about a minute after this one, once their environment is online, even if you keep the others.`}
            </p>
          )}
        </>
      )}
    </ConfirmDialog>
  );
};
