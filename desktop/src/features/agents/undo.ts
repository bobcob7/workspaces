import type { Entry, TermSpec } from "../../api";
import type { AppThunk, UndoHandler } from "../../undo";
import { attachKey, openTerminal } from "../terminals/terminalsSlice";
import { setEntryHidden } from "./agentsSlice";

/** The action that attaches the pane's terminal to an agent's session; null for an entry with no session. Attaching restarts a stopped agent. */
export const attachAction = (entry: Entry): ReturnType<typeof openTerminal> | null => {
  if (entry.sessionId === null) {
    return null;
  }
  const spec: TermSpec =
    entry.environment === "local"
      ? { kind: "attach", sessionId: entry.sessionId, cwd: entry.path }
      : {
          kind: "attach",
          sessionId: entry.sessionId,
          cwd: entry.path,
          environment: entry.environment,
          ...(entry.workspaceId === null ? {} : { workspaceId: entry.workspaceId }),
        };
  return openTerminal({ key: attachKey(entry.sessionId), title: entry.name, spec });
};

const entryNamed = (key: string): AppThunk<void> => {
  return (dispatch, getState) => {
    const entry = getState().agents.entries.find((candidate) => candidate.key === key);
    if (entry !== undefined) {
      dispatch(setEntryHidden({ entry, hidden: false }));
    }
  };
};

// Toast actions for this area: Undo of Hide, and Resume after Stop.
export const undoUnhide: UndoHandler = ({ target }) => entryNamed(target);
export const undoResumeAgent: UndoHandler = ({ target }) => (dispatch, getState) => {
  const entry = getState().agents.entries.find((candidate) => candidate.key === target);
  const action = entry === undefined ? null : attachAction(entry);
  if (action !== null) {
    dispatch(action);
  }
};
