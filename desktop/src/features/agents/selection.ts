import type { Entry, RemoteEnvironment } from "../../api";
import { entryActions, type ActionState } from "./remote";
import { descendantsOf, isLive } from "./status";
import { ancestorKeys } from "./tree";

export type BulkAction = "resume" | "remove";

export interface EligibilityContext {
  /** The entry's environment record; undefined for local or an unknown one. */
  readonly environment: RemoteEnvironment | undefined;
  /** Date.now() at render, for offline reasons. */
  readonly now: number;
  /** The key is in agents.busy or in an unfinished bulk run. */
  readonly busy: boolean;
}

const enabled: ActionState = { enabled: true, reason: "" };

const disabled = (reason: string): ActionState => ({ enabled: false, reason });

/** Why a resume is refused, checked in order: shell, pending, not an agent, ws runner, no workspace, no session, remote, running, session gone, busy. */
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
  readonly now: number; // Date.now()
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
  readonly included: readonly Entry[];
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
  readonly items: readonly PlannedItem[];
  readonly skipped: readonly SkippedItem[];
  readonly covered: readonly CoveredItem[];
  /** Unique keys in items and their included descendants. */
  readonly total: number;
}

/**
 * Plans a bulk action over the selected keys, in screen order. Ineligible entries are skipped with their reason.
 * For remove, an eligible entry whose selected, eligible ancestor will remove it is covered by the top-most such ancestor.
 */
export const planBulk = (
  action: BulkAction,
  entries: readonly Entry[],
  orderedKeys: readonly string[],
  contextFor: (entry: Entry) => EligibilityContext,
): BulkPlan => {
  const byKey = new Map(entries.map((e) => [e.key, e] as const));
  const seen = new Set<string>();
  const selected: Entry[] = [];
  for (const key of orderedKeys) {
    const entry = byKey.get(key);
    if (entry === undefined || seen.has(key)) {
      continue;
    }
    seen.add(key);
    selected.push(entry);
  }

  const eligibleKeys = new Set<string>();
  const skipped: SkippedItem[] = [];
  for (const entry of selected) {
    const state = eligibility(action, entry, contextFor(entry));
    if (state.enabled) {
      eligibleKeys.add(entry.key);
    } else {
      skipped.push({ entry, reason: state.reason });
    }
  }

  const items: PlannedItem[] = [];
  const covered: CoveredItem[] = [];
  let total = 0;
  const counted = new Set<string>();
  const count = (e: Entry): void => {
    if (!counted.has(e.key)) {
      counted.add(e.key);
      total += 1;
    }
  };

  for (const entry of selected) {
    if (!eligibleKeys.has(entry.key)) {
      continue;
    }
    if (action === "remove") {
      // ancestorKeys is nearest first, so the last qualifying key is the top-most one.
      const by = ancestorKeys(entries, entry.key).filter((key) => eligibleKeys.has(key)).at(-1);
      const coverer = by === undefined ? undefined : byKey.get(by);
      if (coverer !== undefined) {
        covered.push({ entry, by: coverer });
        continue;
      }
    }
    const included = action === "remove" ? descendantsOf(entries, entry).map((d) => d.entry) : [];
    items.push({ entry, included });
    count(entry);
    for (const child of included) {
      count(child);
    }
  }

  return { action, items, skipped, covered, total };
};

/** "1 agent", "2 agents". */
export const plural = (n: number, word: string): string => `${n} ${n === 1 ? word : `${word}s`}`;
