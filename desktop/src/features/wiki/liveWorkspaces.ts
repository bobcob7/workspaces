import type { Entry } from "../../api";

/** A workspace whose checkouts the wiki can read: its id and the name the Agents list shows. */
export interface LiveWorkspace {
  readonly id: string;
  readonly name: string;
}

/**
 * The workspaces on this machine that have a repo checkout, in list order, once
 * each. `wiki_scopes` reads checkouts from the local disk, so entries of other
 * environments, and workspaces with no repo, are left out.
 */
export const liveWorkspaces = (entries: readonly Entry[]): readonly LiveWorkspace[] => {
  const seen = new Set<string>();
  const found: LiveWorkspace[] = [];
  for (const entry of entries) {
    const id = entry.workspaceId;
    if (id === null || seen.has(id) || entry.environment !== "local" || entry.repos.length === 0) {
      continue;
    }
    seen.add(id);
    found.push({ id, name: entry.name });
  }
  return found;
};
