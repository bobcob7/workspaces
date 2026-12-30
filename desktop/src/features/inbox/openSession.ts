import { useAppDispatch, useAppSelector } from "../../store";
import { isDaemonRunner } from "../agents/runner";
import { attachAction } from "../agents/undo";
import { agentFocused, agentViewChosen } from "../ui/uiSlice";

/** Whether an agent of a feed item's `runner` has a terminal. An older `ws` sends none, and had only Claude Code. */
export const hasTerminal = (runner: string): boolean => runner === "" || runner === "claude";

/**
 * Selects a workspace's agent and goes where the person can deal with it: its Terminal tab, attaching, so
 * that what Claude asks there can be answered, or for an agent without a terminal its conversation.
 * Null when the workspace has no listed agent.
 */
export const useOpenSession = (workspaceId: string, runner: string): { readonly label: string; readonly open: () => void } | null => {
  const dispatch = useAppDispatch();
  const entry = useAppSelector((s) => s.agents.entries.find((candidate) => candidate.workspaceId === workspaceId));
  if (entry === undefined) {
    return null;
  }
  const terminal = hasTerminal(runner);
  return {
    label: terminal ? "Open session" : "Open agent",
    open: () => {
      dispatch(agentFocused(entry.key));
      dispatch(agentViewChosen(terminal ? "terminal" : "conversation"));
      // A ws runner has no Claude session to attach to.
      const attach = !terminal || isDaemonRunner(entry) ? null : attachAction(entry);
      if (attach !== null) {
        dispatch(attach);
      }
    },
  };
};
