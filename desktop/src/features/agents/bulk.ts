import { toAppError, type AppError } from "../../api";
import { plural, type BulkAction } from "./selection";

/** How many tasks run at once: resume is serial (ws restore holds one respawn lock), remove runs three at a time. */
export const BULK_CONCURRENCY: Readonly<Record<BulkAction, number>> = { resume: 1, remove: 3 };

export interface BulkTask {
  readonly key: string;
  readonly run: () => Promise<unknown>;
  /** Keys of tasks in the list that must settle (done, failed or cancelled) before this one starts; unknown keys are ignored. */
  readonly dependsOn?: readonly string[];
}

export type BulkOutcome =
  | { readonly key: string; readonly status: "done" }
  | { readonly key: string; readonly status: "failed"; readonly error: AppError }
  | { readonly key: string; readonly status: "cancelled" };

export interface BulkRunOptions {
  /** At least 1; lower values count as 1. */
  readonly concurrency: number;
  /** Checked before each task starts; true settles the rest as cancelled. */
  readonly shouldStop?: () => boolean;
  readonly onStart?: (key: string) => void;
  readonly onSettle?: (outcome: BulkOutcome) => void;
  /** Receives whatever shouldStop, onStart or onSettle throws; the run goes on. Without it such errors are dropped. */
  readonly onCallbackError?: (error: unknown) => void;
}

/** Calls a caller-supplied callback so that a throw is recorded and cannot reject the run or leave tasks orphaned. */
const guarded = <T>(options: BulkRunOptions, call: () => T, fallback: T): T => {
  try {
    return call();
  } catch (err: unknown) {
    try {
      options.onCallbackError?.(err);
    } catch {
      // The recorder itself failed: nothing more can be done, and the run must still finish.
    }
    return fallback;
  }
};

const settle = async (task: BulkTask, options: BulkRunOptions): Promise<BulkOutcome> => {
  if (guarded(options, () => options.shouldStop?.() === true, false)) {
    const cancelled: BulkOutcome = { key: task.key, status: "cancelled" };
    guarded(options, () => options.onSettle?.(cancelled), undefined);
    return cancelled;
  }
  guarded(options, () => options.onStart?.(task.key), undefined);
  let outcome: BulkOutcome;
  try {
    await task.run();
    outcome = { key: task.key, status: "done" };
  } catch (err: unknown) {
    outcome = { key: task.key, status: "failed", error: toAppError(err) };
  }
  guarded(options, () => options.onSettle?.(outcome), undefined);
  return outcome;
};

/**
 * Runs at most `concurrency` tasks at once; a task starts only after every task it depends on has settled (among ready tasks, in list order);
 * never rejects, for a task's failure or a throwing callback (see onCallbackError); outcomes in task order. A dependency cycle doesn't deadlock: when nothing runs, the first waiting task starts.
 */
export const runBounded = (tasks: readonly BulkTask[], options: BulkRunOptions): Promise<readonly BulkOutcome[]> => {
  const limit = Number.isNaN(options.concurrency) ? 1 : Math.max(1, Math.floor(options.concurrency));
  const outcomes: BulkOutcome[] = new Array<BulkOutcome>(tasks.length);
  const keys = new Set(tasks.map((task) => task.key));
  const started = new Set<number>();
  const settledKeys = new Set<string>();
  return new Promise<readonly BulkOutcome[]>((resolve, reject) => {
    let running = 0;
    let finished = 0;
    if (tasks.length === 0) {
      resolve(outcomes);
      return;
    }
    const isReady = (task: BulkTask): boolean =>
      (task.dependsOn ?? []).every((dep) => dep === task.key || !keys.has(dep) || settledKeys.has(dep));
    const pump = (): void => {
      while (running < limit) {
        let index = tasks.findIndex((task, i) => !started.has(i) && isReady(task));
        if (index < 0 && running === 0) {
          index = tasks.findIndex((_, i) => !started.has(i));
        }
        const task = tasks[index];
        if (task === undefined) {
          return;
        }
        started.add(index);
        running += 1;
        settle(task, options)
          .then((outcome) => {
            outcomes[index] = outcome;
            settledKeys.add(task.key);
            running -= 1;
            finished += 1;
            if (finished === tasks.length) {
              resolve(outcomes);
            } else {
              pump();
            }
          })
          .catch(reject);
      }
    };
    pump();
  });
};

export interface BulkSummary {
  readonly severity: "success" | "warning" | "error";
  readonly message: string;
  readonly detail?: string;
  /** True when Retry applies (failed or cancelled items). */
  readonly retry: boolean;
}

const MESSAGE_LIMIT = 100;

/** Joins names with ", " and cuts the list so that prefix + list is at most 100 characters, ending " and {k} more". */
const listNames = (prefix: string, names: readonly string[]): string => {
  const whole = names.join(", ");
  if (prefix.length + whole.length <= MESSAGE_LIMIT) {
    return whole;
  }
  const budget = MESSAGE_LIMIT - prefix.length;
  let shown = 0;
  let text = "";
  for (const name of names) {
    const candidate = shown === 0 ? name : `${text}, ${name}`;
    const more = names.length - shown - 1;
    const tail = more > 0 ? ` and ${more} more` : "";
    if (candidate.length + tail.length > budget) {
      break;
    }
    text = candidate;
    shown += 1;
  }
  if (shown === 0) {
    // Even the first name does not fit whole: cut it, then say how many more there are.
    const first = names[0] ?? "";
    const tail = names.length > 1 ? ` and ${names.length - 1} more` : "";
    const room = Math.max(0, budget - tail.length - 1);
    return `${first.slice(0, room)}…${tail}`;
  }
  const remaining = names.length - shown;
  return remaining > 0 ? `${text} and ${remaining} more` : text;
};

/** The result toast: an error naming the failures, a warning when stopped, else "Resumed N agents; skipped S". names maps key → display name. */
export const summarize = (
  action: BulkAction,
  outcomes: readonly BulkOutcome[],
  names: Readonly<Record<string, string>>,
  extra: {
    readonly included: number;
    readonly skipped: number;
    /** Extra lines for the detail of a failure toast, after the failures (a child failed before its parent was handled). */
    readonly notes?: readonly string[];
  },
): BulkSummary => {
  const n = outcomes.length;
  const done = outcomes.filter((o) => o.status === "done").length;
  const failed = outcomes.filter((o): o is Extract<BulkOutcome, { status: "failed" }> => o.status === "failed");
  const cancelled = outcomes.filter((o) => o.status === "cancelled").length;
  const verb = action === "resume" ? "resuming" : "removing";

  if (failed.length > 0) {
    const failedNames = failed.map((o) => names[o.key] ?? o.key);
    const prefix = action === "resume" ? `Couldn't resume ${failed.length} of ${n} agents: ` : `Couldn't remove ${failed.length} of ${n} agents: `;
    return {
      severity: "error",
      message: `${prefix}${listNames(prefix, failedNames)}`,
      detail: [...failed.map((o) => `${names[o.key] ?? o.key}: ${o.error.message}`), ...(extra.notes ?? [])].join("\n"),
      retry: true,
    };
  }

  if (cancelled > 0) {
    return {
      severity: "warning",
      message: `Stopped after ${verb} ${done} of ${n} agents`,
      retry: true,
    };
  }

  let message = action === "resume" ? `Resumed ${plural(n, "agent")}` : `Removed ${plural(n, "agent")}`;
  if (action === "remove" && extra.included > 0) {
    message += ` and ${extra.included} ${n === 1 ? "it" : "they"} started`;
  }
  if (extra.skipped > 0) {
    message += `; skipped ${extra.skipped}`;
  }
  return { severity: "success", message, retry: false };
};
