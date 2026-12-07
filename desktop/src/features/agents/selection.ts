import type { Entry, RemoteEnvironment } from "../../api";
import { entryActions, type ActionState } from "./remote";
import { childrenOf, descendantsOf, isLive, sweptWithRemoval } from "./status";
import { ancestorKeys, buildForest, type TreeNode } from "./tree";

export type BulkAction = "resume" | "remove";

export interface EligibilityContext {
  /** The entry's environment record; undefined for local or an unknown one. */
  readonly environment: RemoteEnvironment | undefined;
  /** The clock offline reasons quote; the Sidebar refreshes it on a timer (useNow), not only on render. */
  readonly now: number;
  /** The key is in agents.busy or in an unfinished bulk run. */
  readonly busy: boolean;
}

const enabled: ActionState = { enabled: true, reason: "" };

const disabled = (reason: string): ActionState => ({ enabled: false, reason });

/** Why a resume is refused, checked in order: shell, pending, not an agent, daemon-held runner (ws or claude-headless), no workspace, no session, remote, running, session gone, busy. */
export const resumeEligibility = (entry: Entry, ctx: EligibilityContext): ActionState => {
  if (entry.kind === "shell") {
    return disabled("A shell can't be resumed");
  }
  if (entry.kind === "pending" || entry.status === "pending") {
    return disabled("ws is still handing this workspace to its session");
  }
  if (entry.kind !== "agent") {
    return disabled("Only agents can be resumed");
  }
  if (entry.runner === "ws") {
    return disabled("A ws runner can't be resumed");
  }
  if (entry.runner === "claude-headless") {
    return disabled("A headless Claude child is held by the ws daemon and can't be resumed from here");
  }
  if (entry.workspaceId === null) {
    return disabled("Not in a workspace; open it and use Resume");
  }
  if (entry.sessionId === null) {
    return disabled("Has no session to resume");
  }
  if (entry.environment !== "local") {
    return disabled(`Resuming several agents on ${entry.environment} isn't supported yet; open it and use Resume`);
  }
  if (isLive(entry.status) || entry.status === "running") {
    return disabled("Already running");
  }
  if (entry.status === "unknown") {
    return disabled("Its session is gone, so it can't be resumed");
  }
  if (ctx.busy) {
    return disabled("Working…");
  }
  return enabled;
};

/** Why a remove is refused, checked in order: shell, unknown, the entry's own remove rule, bare remote session, nothing to remove, busy. */
export const removeEligibility = (entry: Entry, ctx: EligibilityContext): ActionState => {
  if (entry.kind === "shell") {
    return disabled("A shell is closed from its pane, not removed");
  }
  if (entry.kind === "unknown") {
    return disabled("This entry can't be removed here");
  }
  const remove = entryActions(entry, ctx.environment, ctx.now).remove;
  if (!remove.enabled) {
    return disabled(remove.reason === "" ? "Not available right now" : remove.reason);
  }
  if (entry.workspaceId === null && entry.environment !== "local") {
    return disabled(`Deleting a bare session on ${entry.environment} isn't supported`);
  }
  if (entry.workspaceId === null && entry.sessionId === null) {
    return disabled("Nothing to remove");
  }
  if (ctx.busy) {
    return disabled("Working…");
  }
  return enabled;
};

/** The pieces eligibility needs, selected separately so components can memoise them. */
export interface EligibilityInputs {
  readonly busy: readonly string[]; // state.agents.busy
  readonly environments: readonly RemoteEnvironment[]; // state.environments.items
  /** state.bulk.run: only its finished flag and item statuses are read. */
  readonly run: {
    readonly finished: boolean;
    readonly items: readonly { readonly key: string; readonly status: string }[];
  } | null;
  readonly now: number;
}

/** environment = environments.find((e) => e.name === entry.environment) for a remote entry, undefined for local;
 *  busy = key in inputs.busy, or a queued/running item of an unfinished run. */
export const eligibilityContext = (inputs: EligibilityInputs): ((entry: Entry) => EligibilityContext) => {
  const unsettled = new Set(
    inputs.run !== null && !inputs.run.finished
      ? inputs.run.items.filter((item) => item.status === "queued" || item.status === "running").map((item) => item.key)
      : [],
  );
  return (entry: Entry): EligibilityContext => ({
    environment:
      entry.environment === "local" ? undefined : inputs.environments.find((e) => e.name === entry.environment),
    now: inputs.now,
    busy: inputs.busy.includes(entry.key) || unsettled.has(entry.key),
  });
};

export const eligibility = (action: BulkAction, entry: Entry, ctx: EligibilityContext): ActionState =>
  action === "resume" ? resumeEligibility(entry, ctx) : removeEligibility(entry, ctx);

export interface PlannedItem {
  readonly entry: Entry;
  /** Descendants removed with it (remove only): all of them when keepChildren is false, else only the ones the controller sweeps anyway. */
  readonly included: readonly Entry[];
  /** Remove only: false when every descendant is selected (they go with it), true when some are not. */
  readonly keepChildren: boolean;
  /** Remove with keepChildren: the direct children that are neither removed nor swept; they become top-level agents. */
  readonly kept: readonly Entry[];
  /** Keys of the plan items that must settle before this one starts (the plan items below it); [] for resume. */
  readonly dependsOn: readonly string[];
}
export interface SkippedItem {
  readonly entry: Entry;
  readonly reason: string;
}
export interface CoveredItem {
  readonly entry: Entry;
  readonly by: Entry;
}
export interface BulkPlan {
  readonly action: BulkAction;
  /** Children first (post-order of the tree order). */
  readonly items: readonly PlannedItem[];
  readonly skipped: readonly SkippedItem[];
  readonly covered: readonly CoveredItem[];
  /** Unique keys in items and their included descendants. */
  readonly total: number;
}

/** Every entry, hidden ones too, as the Agents tree orders them (siblings most recent first). */
const everything = { query: "", status: "all", showHidden: true } as const;

/** The entries in pre-order and in post-order of the tree over all entries. */
const forestOrder = (entries: readonly Entry[]): { readonly pre: readonly Entry[]; readonly post: readonly Entry[] } => {
  const pre: Entry[] = [];
  const post: Entry[] = [];
  const visit = (node: TreeNode): void => {
    pre.push(node.entry);
    node.children.forEach(visit);
    post.push(node.entry);
  };
  buildForest(entries, everything, null).forEach(visit);
  return { pre, post };
};

/** All entry keys in tree order (pre-order: a parent, then its children most recent first, each with their own). */
export const treeOrder = (entries: readonly Entry[]): string[] => forestOrder(entries).pre.map((e) => e.key);

/** The keys of every descendant of the entry with key (all levels), in tree order. */
export const subtreeKeys = (entries: readonly Entry[], key: string): string[] => {
  const entry = entries.find((e) => e.key === key);
  if (entry === undefined) {
    return [];
  }
  const below = new Set(descendantsOf(entries, entry).map((d) => d.entry.key));
  return treeOrder(entries).filter((k) => below.has(k));
};

/** The keys and all their descendants, no duplicates, in tree order; keys no entry has come last in the given order. */
export const withDescendants = (entries: readonly Entry[], keys: readonly string[]): string[] => {
  const wanted = new Set<string>();
  for (const key of keys) {
    wanted.add(key);
    for (const below of subtreeKeys(entries, key)) {
      wanted.add(below);
    }
  }
  const ordered = treeOrder(entries).filter((key) => wanted.has(key));
  const known = new Set(ordered);
  return [...ordered, ...[...wanted].filter((key) => !known.has(key))];
};

/**
 * The selected keys that stay selected after the rows on screen change: a key stays when its row is visible,
 * or when one of its ancestors is selected and itself kept (recursively). Keeps the order of keys.
 */
export const retainedKeys = (
  entries: readonly Entry[],
  keys: readonly string[],
  visibleKeys: readonly string[],
): string[] => {
  const selectedKeys = new Set(keys);
  const visible = new Set(visibleKeys);
  const memo = new Map<string, boolean>();
  const trail = new Set<string>();
  const kept = (key: string): boolean => {
    const known = memo.get(key);
    if (known !== undefined) {
      return known;
    }
    if (visible.has(key)) {
      memo.set(key, true);
      return true;
    }
    if (trail.has(key)) {
      return false;
    }
    trail.add(key);
    const result = ancestorKeys(entries, key).some((ancestor) => selectedKeys.has(ancestor) && kept(ancestor));
    trail.delete(key);
    memo.set(key, result);
    return result;
  };
  return keys.filter(kept);
};

/**
 * Plans a bulk action over the selected keys, in any order (it orders by the tree itself). Ineligible entries are skipped with their reason.
 * Resume: the eligible ones, every selected descendant before its ancestor (post-order of the tree order).
 * Remove: each top-most eligible agent is an item; it removes its whole subtree (keepChildren false) when every descendant is selected,
 * else only itself (keepChildren true) and its unselected direct children become top-level; selected descendants are covered by an item
 * that removes them, or are items of their own, listed children first, each depending on the items below it.
 */
export const planBulk = (
  action: BulkAction,
  entries: readonly Entry[],
  orderedKeys: readonly string[],
  contextFor: (entry: Entry) => EligibilityContext,
): BulkPlan => {
  const { pre, post } = forestOrder(entries);
  const wanted = new Set(orderedKeys);
  const selected = pre.filter((e) => wanted.has(e.key));

  const eligibleKeys = new Set<string>();
  const ineligible: SkippedItem[] = [];
  for (const entry of selected) {
    const state = eligibility(action, entry, contextFor(entry));
    if (state.enabled) {
      eligibleKeys.add(entry.key);
    } else {
      ineligible.push({ entry, reason: state.reason });
    }
  }

  if (action === "resume") {
    const items = post
      .filter((e) => eligibleKeys.has(e.key))
      .map((entry): PlannedItem => ({ entry, included: [], keepChildren: false, kept: [], dependsOn: [] }));
    return { action, items, skipped: ineligible, covered: [], total: items.length };
  }

  const byKey = new Map(entries.map((e) => [e.key, e] as const));
  const planned = new Map<string, PlannedItem>();
  const below = new Map<string, ReadonlySet<string>>();
  const covered: CoveredItem[] = [];
  for (const entry of selected) {
    if (!eligibleKeys.has(entry.key)) {
      continue;
    }
    // ancestorKeys is nearest first, so the last qualifying key is the top-most one.
    const by = ancestorKeys(entries, entry.key).filter((key) => planned.get(key)?.keepChildren === false).at(-1);
    const coverer = by === undefined ? undefined : byKey.get(by);
    if (coverer !== undefined) {
      covered.push({ entry, by: coverer });
      continue;
    }
    const descendants = descendantsOf(entries, entry);
    below.set(entry.key, new Set(descendants.map((d) => d.entry.key)));
    const keepChildren = !descendants.every((d) => wanted.has(d.entry.key));
    if (!keepChildren) {
      planned.set(entry.key, { entry, included: descendants.map((d) => d.entry), keepChildren, kept: [], dependsOn: [] });
      continue;
    }
    const swept = sweptWithRemoval(
      descendants.filter((d) => !wanted.has(d.entry.key)),
      entry,
    );
    planned.set(entry.key, {
      entry,
      included: descendants.filter((d) => swept.has(d.entry.key)).map((d) => d.entry),
      keepChildren,
      kept: childrenOf(entries, entry).filter((child) => !eligibleKeys.has(child.key) && !swept.has(child.key)),
      dependsOn: [],
    });
  }

  const items = post
    .filter((e) => planned.has(e.key))
    .map((e): PlannedItem => {
      const item = planned.get(e.key) as PlannedItem;
      const under = below.get(e.key) ?? new Set<string>();
      return { ...item, dependsOn: post.filter((o) => planned.has(o.key) && under.has(o.key)).map((o) => o.key) };
    });
  const removesAll = (key: string): boolean => items.some((item) => !item.keepChildren && below.get(item.entry.key)?.has(key) === true);
  // A selected agent under an item that removes its whole subtree goes with it, whatever its own eligibility.
  const skipped = ineligible.filter((s) => !removesAll(s.entry.key));

  const counted = new Set<string>();
  for (const item of items) {
    counted.add(item.entry.key);
    for (const child of item.included) {
      counted.add(child.key);
    }
  }
  return { action, items, skipped, covered, total: counted.size };
};

/** "1 agent", "2 agents". */
export const plural = (n: number, word: string): string => `${n} ${n === 1 ? word : `${word}s`}`;
