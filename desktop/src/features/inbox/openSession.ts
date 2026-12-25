import { useAppDispatch, useAppSelector } from "../../store";
import { isDaemonRunner } from "../agents/runner";
import { attachAction } from "../agents/undo";
import { agentFocused, agentViewChosen } from "../ui/uiSlice";

/**
 * Selects a workspace's agent and its Terminal tab, and attaches, so that what Claude asks there can be
 * answered. Null when the workspace has no listed agent.
 */
export const useOpenSession = (workspaceId: string): (() => void) | null => {
  const dispatch = useAppDispatch();
  const entry = useAppSelector((s) => s.agents.entries.find((candidate) => candidate.workspaceId === workspaceId));
  if (entry === undefined) {
    return null;
  }
  return () => {
    dispatch(agentFocused(entry.key));
    dispatch(agentViewChosen("terminal"));
    // A ws runner has no Claude session to attach to.
    const attach = isDaemonRunner(entry) ? null : attachAction(entry);
    if (attach !== null) {
      dispatch(attach);
    }
  };
};
