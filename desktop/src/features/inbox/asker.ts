import type { FeedItem } from "../../api";
import { useAppSelector } from "../../store";
import { plainText } from "./agentText";

/** The key of the listed agent of a workspace, if there is one. */
export const useAgentKey = (workspaceId: string): string | null =>
  useAppSelector((s) => s.agents.entries.find((entry) => entry.workspaceId === workspaceId)?.key ?? null);

/** Who an item is from: a loop by its own name, and a child by its parent's. */
export const askerName = (item: FeedItem): string => {
  if (item.type === "loop_blocked" && item.loop !== "") {
    return plainText(item.loop);
  }
  return plainText(item.via === "child" && item.parentName !== "" ? `${item.parentName}'s child` : item.workspaceName);
};
